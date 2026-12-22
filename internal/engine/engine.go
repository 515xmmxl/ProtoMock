package engine

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/515xmmxl/ProtoMock/internal/config"
)

type runtimeState struct {
	cfg    *config.Config
	routes []*compiledRoute
	cors   bool
}

// Engine 承载模拟服务与管理台两个 HTTP 服务，{mock_port} 负责模拟，{admin_port} 负责配置与日志。
type Engine struct {
	state   atomic.Pointer[runtimeState]
	cfgPath string
	logs    *LogHub
	version string
	started time.Time

	serverMu sync.Mutex
	updateMu sync.Mutex
	ctx      context.Context
	cancel   context.CancelFunc

	mockServer    *http.Server
	adminServer   *http.Server
	mockListener  net.Listener
	adminListener net.Listener
	mockURL       string
	adminURL      string
}

func New(cfgPath string, cfg *config.Config, version string) (*Engine, error) {
	if cfg == nil {
		return nil, errors.New("配置不能为空")
	}
	config.Normalize(cfg)
	if err := config.Validate(cfg); err != nil {
		return nil, err
	}
	routes, err := compileRoutes(cfg.Routes)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	eng := &Engine{
		cfgPath: cfgPath,
		logs:    NewLogHub(),
		version: version,
		started: time.Now(),
		ctx:     ctx,
		cancel:  cancel,
	}
	eng.state.Store(&runtimeState{cfg: cfg, routes: routes, cors: cfg.Server.CORS})
	return eng, nil
}

// Start 启动模拟服务与管理台监听；管理台始终使用 HTTP，模拟服务可按配置启用 HTTPS/WSS。
func (e *Engine) Start() error {
	st := e.state.Load()
	cfg := st.cfg

	mockAddr := net.JoinHostPort(cfg.Server.Host, strconv.Itoa(cfg.Server.MockPort))
	mockListener, err := net.Listen("tcp", mockAddr)
	if err != nil {
		return fmt.Errorf("监听模拟服务端口失败（%s）: %w", mockAddr, err)
	}
	if cfg.Server.TLS.Enabled {
		tlsConfig, tlsErr := buildTLSConfig(cfg.Server.TLS)
		if tlsErr != nil {
			_ = mockListener.Close()
			return fmt.Errorf("初始化 TLS 失败: %w", tlsErr)
		}
		mockListener = tls.NewListener(mockListener, tlsConfig)
	}

	adminAddr := net.JoinHostPort(cfg.Server.Host, strconv.Itoa(cfg.Server.AdminPort))
	adminListener, err := net.Listen("tcp", adminAddr)
	if err != nil {
		_ = mockListener.Close()
		return fmt.Errorf("监听管理台端口失败（%s）: %w", adminAddr, err)
	}

	e.serverMu.Lock()
	e.mockListener = mockListener
	e.adminListener = adminListener
	e.mockURL = buildURL(cfg.Server.TLS.Enabled, cfg.Server.Host, mockListener.Addr())
	e.adminURL = buildURL(false, cfg.Server.Host, adminListener.Addr())
	e.mockServer = &http.Server{Handler: http.HandlerFunc(e.handleMock), ReadHeaderTimeout: 10 * time.Second}
	e.adminServer = &http.Server{Handler: e.adminHandler(), ReadHeaderTimeout: 10 * time.Second}
	mockServer := e.mockServer
	adminServer := e.adminServer
	e.serverMu.Unlock()

	go func() {
		if serveErr := mockServer.Serve(mockListener); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) && !errors.Is(serveErr, net.ErrClosed) {
			slog.Error("模拟服务异常退出", "err", serveErr)
		}
	}()
	go func() {
		if serveErr := adminServer.Serve(adminListener); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) && !errors.Is(serveErr, net.ErrClosed) {
			slog.Error("管理台服务异常退出", "err", serveErr)
		}
	}()
	return nil
}

// Stop 取消长连接上下文并优雅关闭两个服务。
func (e *Engine) Stop(ctx context.Context) error {
	e.cancel()
	e.serverMu.Lock()
	defer e.serverMu.Unlock()
	var errs []error
	if e.mockServer != nil {
		if err := e.mockServer.Shutdown(ctx); err != nil {
			errs = append(errs, fmt.Errorf("关闭模拟服务失败: %w", err))
		}
	}
	if e.adminServer != nil {
		if err := e.adminServer.Shutdown(ctx); err != nil {
			errs = append(errs, fmt.Errorf("关闭管理台失败: %w", err))
		}
	}
	return errors.Join(errs...)
}

// UpdateConfig 校验并应用新配置；persist 为 true 时同时写回 YAML 文件。
// 监听地址、端口与 TLS 属于启动期参数，变更只会保存并在重启后生效。
func (e *Engine) UpdateConfig(next *config.Config, persist bool) ([]string, error) {
	if next == nil {
		return nil, errors.New("配置不能为空")
	}
	config.Normalize(next)
	if err := config.Validate(next); err != nil {
		return nil, err
	}
	routes, err := compileRoutes(next.Routes)
	if err != nil {
		return nil, err
	}

	e.updateMu.Lock()
	defer e.updateMu.Unlock()
	old := e.state.Load()
	warnings := bindWarnings(old.cfg.Server, next.Server)
	if persist && e.cfgPath != "" {
		if err := config.Save(e.cfgPath, next); err != nil {
			return nil, fmt.Errorf("保存配置文件失败: %w", err)
		}
	}
	e.state.Store(&runtimeState{cfg: next, routes: routes, cors: next.Server.CORS})
	return warnings, nil
}

// ReloadFromFile 从配置文件重新加载并热更新路由与 CORS 规则。
func (e *Engine) ReloadFromFile() ([]string, error) {
	if e.cfgPath == "" {
		return nil, errors.New("当前未关联配置文件")
	}
	cfg, err := config.Load(e.cfgPath)
	if err != nil {
		return nil, err
	}
	return e.UpdateConfig(cfg, false)
}

func bindWarnings(oldServer, newServer config.ServerConfig) []string {
	var warnings []string
	if oldServer.Host != newServer.Host || oldServer.MockPort != newServer.MockPort {
		warnings = append(warnings, "模拟服务监听地址已保存，重启后生效")
	}
	if oldServer.Host != newServer.Host || oldServer.AdminPort != newServer.AdminPort {
		warnings = append(warnings, "管理台监听地址已保存，重启后生效")
	}
	if oldServer.TLS != newServer.TLS {
		warnings = append(warnings, "TLS 配置已保存，重启后生效")
	}
	return warnings
}

func (e *Engine) StateConfig() *config.Config { return e.state.Load().cfg }
func (e *Engine) Logs() *LogHub               { return e.logs }
func (e *Engine) ConfigPath() string          { return e.cfgPath }
func (e *Engine) Version() string             { return e.version }
func (e *Engine) StartedAt() time.Time        { return e.started }
func (e *Engine) MockURL() string             { return e.mockURL }
func (e *Engine) AdminURL() string            { return e.adminURL }

func buildURL(useTLS bool, configuredHost string, addr net.Addr) string {
	scheme := "http"
	if useTLS {
		scheme = "https"
	}
	host, port, err := net.SplitHostPort(addr.String())
	if err != nil {
		host = configuredHost
		port = ""
	}
	if configuredHost != "" && configuredHost != "0.0.0.0" && configuredHost != "::" && configuredHost != "[::]" {
		host = configuredHost
	}
	if host == "" || host == "0.0.0.0" || host == "::" || host == "[::]" {
		host = "127.0.0.1"
	}
	if port == "" || port == "0" {
		return scheme + "://" + host
	}
	return scheme + "://" + net.JoinHostPort(host, port)
}

func (e *Engine) isStopped(r *http.Request) bool {
	select {
	case <-r.Context().Done():
		return true
	case <-e.ctx.Done():
		return true
	default:
		return false
	}
}

func sleepWithContext(reqCtx, engineCtx context.Context, duration time.Duration) bool {
	if duration <= 0 {
		return true
	}
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-reqCtx.Done():
		return false
	case <-engineCtx.Done():
		return false
	}
}

func truncateText(text string, limit int) string {
	if limit <= 0 || len(text) <= limit {
		return text
	}
	return text[:limit] + "...(已截断)"
}
