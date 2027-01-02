package engine

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/515xmmxl/ProtoMock/internal/config"
	"github.com/515xmmxl/ProtoMock/internal/update"
)

type compiledProject struct {
	id     string
	name   string
	routes []*compiledRoute
	cors   bool
	mqtt   *config.MQTTConfig
}

type runtimeState struct {
	cfg      *config.Config
	projects map[string]*compiledProject
	order    []string
}

type projectBinding struct {
	host        string
	port        int
	tls         config.TLSConfig
	mqttEnabled bool
	mqttPort    int
	s7Enabled   bool
	s7Port      int
}

type projectServer struct {
	listener net.Listener
	server   *http.Server
	url      string
	mqtt     *mqttRuntime
	mqttURL  string
	s7       *s7Runtime
	s7URL    string
	binding  projectBinding
}

// Engine 承载管理台与多个项目的模拟服务监听，每个项目拥有独立的监听地址、端口与 TLS。
type Engine struct {
	state   atomic.Pointer[runtimeState]
	cfgPath string
	logs    *LogHub
	version string
	started time.Time
	updates *update.Checker

	serverMu sync.Mutex
	updateMu sync.Mutex
	ctx      context.Context
	cancel   context.CancelFunc

	adminServer    *http.Server
	adminListener  net.Listener
	adminURL       string
	projectServers map[string]*projectServer

	// configRevision 在每次配置成功应用（保存、导入、重载）后递增，供管理台检测外部配置变更
	configRevision atomic.Uint64

	// 配置文件监听状态：记录最近一次已知的修改时间与大小，避免自身保存后重复触发自动重载
	watchMu     sync.Mutex
	watchedAt   time.Time
	watchedSize int64
}

type projectStatus struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	MockURL string `json:"mock_url"`
	MQTTURL string `json:"mqtt_url,omitempty"`
	S7URL   string `json:"s7_url,omitempty"`
}

func New(cfgPath string, cfg *config.Config, version string) (*Engine, error) {
	if cfg == nil {
		return nil, errors.New("配置不能为空")
	}
	config.Normalize(cfg)
	if err := config.Validate(cfg); err != nil {
		return nil, err
	}
	st, err := compileRuntime(cfg)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	eng := &Engine{
		cfgPath:        cfgPath,
		logs:           NewLogHub(),
		version:        version,
		started:        time.Now(),
		updates:        update.NewChecker(version),
		ctx:            ctx,
		cancel:         cancel,
		projectServers: make(map[string]*projectServer),
	}
	eng.state.Store(st)
	eng.logs.SetLimit(cfg.LogLimit)
	eng.configRevision.Store(1)
	return eng, nil
}

func compileRuntime(cfg *config.Config) (*runtimeState, error) {
	projects := make(map[string]*compiledProject, len(cfg.Projects))
	order := make([]string, 0, len(cfg.Projects))
	for i := range cfg.Projects {
		project := &cfg.Projects[i]
		routes, err := compileRoutes(project.Routes)
		if err != nil {
			return nil, fmt.Errorf("项目 %q: %w", project.Name, err)
		}
		projects[project.ID] = &compiledProject{
			id:     project.ID,
			name:   project.Name,
			routes: routes,
			cors:   project.CORS,
			mqtt:   project.MQTT,
		}
		order = append(order, project.ID)
	}
	return &runtimeState{cfg: cfg, projects: projects, order: order}, nil
}

// Start 启动所有项目的模拟服务监听与管理台监听；任一监听失败时关闭已建监听并返回错误。
func (e *Engine) Start() error {
	st := e.state.Load()
	cfg := st.cfg

	servers := make(map[string]*projectServer, len(cfg.Projects))
	for i := range cfg.Projects {
		project := cfg.Projects[i]
		ps, err := e.newProjectServer(project)
		if err != nil {
			for _, created := range servers {
				created.closeNow()
			}
			return err
		}
		servers[project.ID] = ps
	}

	adminAddr := net.JoinHostPort(cfg.Admin.Host, strconv.Itoa(cfg.Admin.AdminPort))
	adminListener, err := net.Listen("tcp", adminAddr)
	if err != nil {
		for _, created := range servers {
			created.closeNow()
		}
		return fmt.Errorf("监听管理台端口失败（%s）: %w", adminAddr, err)
	}
	adminServer := &http.Server{Handler: e.adminHandler(), ReadHeaderTimeout: 10 * time.Second}
	adminURL := buildURL(false, cfg.Admin.Host, adminListener.Addr())

	e.serverMu.Lock()
	e.projectServers = servers
	e.adminListener = adminListener
	e.adminURL = adminURL
	e.adminServer = adminServer
	e.serverMu.Unlock()

	for _, ps := range servers {
		e.serveProject(ps)
	}
	go e.serveAdmin(adminServer, adminListener)
	e.startConfigWatcher()
	return nil
}

func (e *Engine) newProjectServer(project config.Project) (*projectServer, error) {
	projectID, projectName := project.ID, project.Name
	binding := projectBindingFor(&project)
	addr := net.JoinHostPort(binding.host, strconv.Itoa(binding.port))
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("监听项目 %q 端口失败（%s）: %w", projectName, addr, err)
	}
	var tlsConfig *tls.Config
	if binding.tls.Enabled {
		// 证书相对路径按配置文件所在目录解析，与响应文件路径规则一致
		tlsCfg := binding.tls
		if tlsCfg.CertFile != "" && !filepath.IsAbs(tlsCfg.CertFile) {
			tlsCfg.CertFile = filepath.Join(e.configDir(), tlsCfg.CertFile)
		}
		if tlsCfg.KeyFile != "" && !filepath.IsAbs(tlsCfg.KeyFile) {
			tlsCfg.KeyFile = filepath.Join(e.configDir(), tlsCfg.KeyFile)
		}
		tlsConfig, err = buildTLSConfig(tlsCfg)
		if err != nil {
			_ = listener.Close()
			return nil, fmt.Errorf("项目 %q 初始化 TLS 失败: %w", projectName, err)
		}
		listener = tls.NewListener(listener, tlsConfig)
	}
	server := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			e.handleMock(w, r, projectID)
		}),
		ReadHeaderTimeout: 10 * time.Second,
	}
	ps := &projectServer{
		listener: listener,
		server:   server,
		url:      buildURL(binding.tls.Enabled, binding.host, listener.Addr()),
		binding:  binding,
	}
	if binding.mqttEnabled {
		runtime, mqttErr := newMQTTRuntime(e, projectID, binding.host, binding.mqttPort, tlsConfig)
		if mqttErr != nil {
			_ = listener.Close()
			return nil, fmt.Errorf("项目 %q 的 MQTT 服务初始化失败（%s）: %w", projectName, net.JoinHostPort(binding.host, strconv.Itoa(binding.mqttPort)), mqttErr)
		}
		ps.mqtt = runtime
		ps.mqttURL = buildMQTTURL(binding.tls.Enabled, binding.host, binding.mqttPort)
	}
	if binding.s7Enabled {
		blocks, resolveErr := config.ResolveS7Blocks(e.configDir(), project.S7)
		if resolveErr == nil {
			runtime, s7Err := newS7Runtime(e, &project, blocks)
			if s7Err == nil {
				ps.s7 = runtime
				ps.s7URL = runtime.url
			}
			resolveErr = s7Err
		}
		if resolveErr != nil {
			if ps.mqtt != nil {
				_ = ps.mqtt.close()
			}
			_ = listener.Close()
			return nil, fmt.Errorf("项目 %q 的 S7 服务初始化失败: %w", projectName, resolveErr)
		}
	}
	return ps, nil
}

func projectBindingFor(project *config.Project) projectBinding {
	binding := projectBinding{host: project.Host, port: project.MockPort, tls: project.TLS}
	if project.MQTT != nil && project.MQTT.Enabled {
		binding.mqttEnabled = true
		binding.mqttPort = project.MQTT.Port
	}
	if project.S7 != nil && project.S7.Enabled {
		binding.s7Enabled = true
		binding.s7Port = project.S7.Port
	}
	return binding
}

func (e *Engine) serveProject(ps *projectServer) {
	go func() {
		if err := ps.server.Serve(ps.listener); err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
			slog.Error("模拟服务异常退出", "url", ps.url, "err", err)
		}
	}()
	if ps.mqtt != nil {
		if err := ps.mqtt.start(); err != nil {
			slog.Error("MQTT 模拟服务异常退出", "url", ps.mqttURL, "err", err)
			_ = ps.mqtt.close()
		}
	}
	if ps.s7 != nil {
		url := ps.s7URL
		go func() {
			if err := ps.s7.serve(); err != nil && !errors.Is(err, net.ErrClosed) {
				slog.Error("S7 模拟服务异常退出", "url", url, "err", err)
				_ = ps.s7.close()
			}
		}()
	}
}

// shutdown 优雅关闭项目的 HTTP 模拟服务、MQTT Broker 与 S7 服务端。
func (ps *projectServer) shutdown(ctx context.Context) error {
	var errs []error
	if ps.mqtt != nil {
		if err := ps.mqtt.close(); err != nil {
			errs = append(errs, fmt.Errorf("关闭 MQTT 服务失败: %w", err))
		}
	}
	if ps.s7 != nil {
		if err := ps.s7.close(); err != nil {
			errs = append(errs, fmt.Errorf("关闭 S7 服务失败: %w", err))
		}
	}
	if err := ps.server.Shutdown(ctx); err != nil {
		errs = append(errs, fmt.Errorf("关闭模拟服务失败: %w", err))
	}
	return errors.Join(errs...)
}

// closeNow 用于启动失败或热重绑回滚场景，立即关闭已创建的监听与 Broker。
func (ps *projectServer) closeNow() {
	if ps.mqtt != nil {
		_ = ps.mqtt.close()
	}
	if ps.s7 != nil {
		_ = ps.s7.close()
	}
	_ = ps.server.Close()
}

func (e *Engine) serveAdmin(server *http.Server, listener net.Listener) {
	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
		slog.Error("管理台服务异常退出", "err", err)
	}
}

// Stop 取消长连接上下文并优雅关闭所有项目服务与管理台。
func (e *Engine) Stop(ctx context.Context) error {
	e.cancel()
	e.serverMu.Lock()
	servers := e.projectServers
	e.projectServers = make(map[string]*projectServer)
	admin := e.adminServer
	e.adminServer = nil
	e.adminListener = nil
	e.serverMu.Unlock()

	var errs []error
	for _, ps := range servers {
		if err := ps.shutdown(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	if admin != nil {
		if err := admin.Shutdown(ctx); err != nil {
			errs = append(errs, fmt.Errorf("关闭管理台失败: %w", err))
		}
	}
	return errors.Join(errs...)
}

func (e *Engine) StateConfig() *config.Config { return e.state.Load().cfg }
func (e *Engine) Logs() *LogHub               { return e.logs }
func (e *Engine) ConfigPath() string          { return e.cfgPath }
func (e *Engine) Version() string             { return e.version }
func (e *Engine) StartedAt() time.Time        { return e.started }

// ConfigRevision 返回当前配置版本号，每次配置成功应用后递增。
func (e *Engine) ConfigRevision() uint64 { return e.configRevision.Load() }

func (e *Engine) AdminURL() string {
	e.serverMu.Lock()
	defer e.serverMu.Unlock()
	return e.adminURL
}

// MockURL 返回配置顺序中首个项目的模拟地址，便于单项目场景与旧调用方使用。
func (e *Engine) MockURL() string {
	st := e.state.Load()
	e.serverMu.Lock()
	defer e.serverMu.Unlock()
	for _, id := range st.order {
		if ps, ok := e.projectServers[id]; ok {
			return ps.url
		}
	}
	return ""
}

func (e *Engine) ProjectURL(projectID string) string {
	e.serverMu.Lock()
	defer e.serverMu.Unlock()
	if ps, ok := e.projectServers[projectID]; ok {
		return ps.url
	}
	return ""
}

func (e *Engine) projectStatuses() []projectStatus {
	st := e.state.Load()
	e.serverMu.Lock()
	defer e.serverMu.Unlock()
	list := make([]projectStatus, 0, len(st.order))
	for _, id := range st.order {
		item := projectStatus{ID: id}
		if project := st.projects[id]; project != nil {
			item.Name = project.name
		}
		if ps, ok := e.projectServers[id]; ok {
			item.MockURL = ps.url
			item.MQTTURL = ps.mqttURL
			item.S7URL = ps.s7URL
		}
		list = append(list, item)
	}
	return list
}

// configDir 返回配置文件所在目录；未关联配置文件时以当前工作目录为基准。
func (e *Engine) configDir() string {
	if e.cfgPath == "" {
		return "."
	}
	return filepath.Dir(e.cfgPath)
}

// responseFilePath 将响应文件路径解析为本地路径；相对路径以配置文件所在目录为基准。
func (e *Engine) responseFilePath(bodyFile string) string {
	if filepath.IsAbs(bodyFile) {
		return filepath.Clean(bodyFile)
	}
	return filepath.Clean(filepath.Join(e.configDir(), bodyFile))
}

func buildURL(useTLS bool, configuredHost string, addr net.Addr) string {
	host, port, err := net.SplitHostPort(addr.String())
	if err != nil {
		host = configuredHost
		port = ""
	}
	return buildURLForAddr(useTLS, configuredHost, host, port)
}

func buildURLForAddr(useTLS bool, configuredHost, addrHost, addrPort string) string {
	scheme := "http"
	if useTLS {
		scheme = "https"
	}
	host := addrHost
	if configuredHost != "" && configuredHost != "0.0.0.0" && configuredHost != "::" && configuredHost != "[::]" {
		host = configuredHost
	}
	if host == "" || host == "0.0.0.0" || host == "::" || host == "[::]" {
		host = "127.0.0.1"
	}
	if addrPort == "" || addrPort == "0" {
		return scheme + "://" + host
	}
	return scheme + "://" + net.JoinHostPort(host, addrPort)
}

func buildMQTTURL(useTLS bool, configuredHost string, port int) string {
	scheme := "mqtt"
	if useTLS {
		scheme = "mqtts"
	}
	host := configuredHost
	if host == "" || host == "0.0.0.0" || host == "::" || host == "[::]" {
		host = "127.0.0.1"
	}
	return scheme + "://" + net.JoinHostPort(host, strconv.Itoa(port))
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
	// 截断点回退到 UTF-8 字符起始字节，避免把中文等多字节字符切成半个
	cut := limit
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut] + "...(已截断)"
}
