package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/515xmmxl/ProtoMock/internal/config"
)

// UpdateResult 描述一次配置应用的结果；管理台地址变更时由调用方在响应写完后触发切换。
type UpdateResult struct {
	Warnings     []string
	AdminURL     string
	AdminChanged bool
	swapAdmin    func()
}

// ActivateAdminSwitch 在管理台监听地址变更时异步切换到新监听。
func (r *UpdateResult) ActivateAdminSwitch() {
	if r != nil && r.swapAdmin != nil {
		go r.swapAdmin()
	}
}

// UpdateConfig 校验并应用新配置；路由、CORS、项目端口/TLS 均可热生效，
// 监听器绑定失败时回滚并保持原有运行状态。persist 为 true 时同时写回 YAML 文件。
func (e *Engine) UpdateConfig(next *config.Config, persist bool) (*UpdateResult, error) {
	if next == nil {
		return nil, errors.New("配置不能为空")
	}
	config.Normalize(next)
	if err := config.Validate(next); err != nil {
		return nil, err
	}
	if err := e.validateS7Projects(next.Projects); err != nil {
		return nil, err
	}
	nextState, err := compileRuntime(next)
	if err != nil {
		return nil, err
	}

	e.updateMu.Lock()
	defer e.updateMu.Unlock()

	old := e.state.Load()
	startList, err := e.applyProjectListeners(next.Projects)
	if err != nil {
		return nil, err
	}

	adminChange, err := e.prepareAdminRebind(old.cfg.Admin, next.Admin)
	if err != nil {
		e.rollbackProjectListeners(old.cfg.Projects)
		return nil, err
	}

	if persist && e.cfgPath != "" {
		if saveErr := config.Save(e.cfgPath, next); saveErr != nil {
			if adminChange != nil {
				adminChange.abort()
			}
			e.rollbackProjectListeners(old.cfg.Projects)
			return nil, fmt.Errorf("保存配置文件失败: %w", saveErr)
		}
		// 记录自身保存后的文件状态，避免配置文件监听把本次保存当作外部修改再次重载
		e.rememberConfigStat()
	}

	e.state.Store(nextState)
	e.configRevision.Add(1)
	e.logs.SetLimit(next.LogLimit)
	e.updateRunningS7(next.Projects)
	for _, ps := range startList {
		e.serveProject(ps)
	}

	result := &UpdateResult{
		Warnings: e.missingResponseFileWarnings(next),
		AdminURL: e.AdminURL(),
	}
	if adminChange != nil {
		result.AdminChanged = true
		result.AdminURL = adminChange.newURL
		result.swapAdmin = adminChange.run
	}
	return result, nil
}

// applyProjectListeners 按新配置重绑项目监听：绑定参数不变的项目保留原有监听，
// 其余先关闭旧监听再建立新监听；任一步失败时恢复原有监听并返回错误。
func (e *Engine) applyProjectListeners(desired []config.Project) ([]*projectServer, error) {
	desiredByID := make(map[string]*config.Project, len(desired))
	for i := range desired {
		desiredByID[desired[i].ID] = &desired[i]
	}

	e.serverMu.Lock()
	current := make(map[string]*projectServer, len(e.projectServers))
	for id, ps := range e.projectServers {
		current[id] = ps
	}
	e.serverMu.Unlock()

	oldProjects := make(map[string]config.Project, len(desired))
	if oldState := e.state.Load(); oldState != nil {
		for _, project := range oldState.cfg.Projects {
			oldProjects[project.ID] = project
		}
	}

	kept := make(map[string]*projectServer, len(desired))
	stopped := make(map[string]config.Project)
	var toClose []*projectServer
	for id, ps := range current {
		project, ok := desiredByID[id]
		if ok && projectBindingFor(project) == ps.binding {
			kept[id] = ps
			continue
		}
		oldProject, exists := oldProjects[id]
		if !exists {
			// 无法还原完整旧配置时至少按旧监听参数重建 HTTP 监听
			oldProject = config.Project{
				ID:       id,
				Name:     id,
				Host:     ps.binding.host,
				MockPort: ps.binding.port,
				TLS:      ps.binding.tls,
			}
			if ps.binding.mqttEnabled {
				oldProject.MQTT = &config.MQTTConfig{Enabled: true, Port: ps.binding.mqttPort}
			}
		}
		stopped[id] = oldProject
		toClose = append(toClose, ps)
	}
	for _, ps := range toClose {
		ps.closeNow()
	}

	created := make(map[string]*projectServer, len(desired))
	var startList []*projectServer
	for i := range desired {
		project := desired[i]
		if _, ok := kept[project.ID]; ok {
			continue
		}
		ps, err := e.newProjectServer(project)
		if err != nil {
			for _, unstarted := range created {
				unstarted.closeNow()
			}
			e.restoreProjectServers(kept, stopped)
			return nil, err
		}
		created[project.ID] = ps
		startList = append(startList, ps)
	}

	e.serverMu.Lock()
	next := make(map[string]*projectServer, len(kept)+len(created))
	for id, ps := range kept {
		next[id] = ps
	}
	for id, ps := range created {
		next[id] = ps
	}
	e.projectServers = next
	e.serverMu.Unlock()

	return startList, nil
}

// restoreProjectServers 在监听器切换失败时恢复原有项目监听；状态此时仍为旧配置。
func (e *Engine) restoreProjectServers(kept map[string]*projectServer, stopped map[string]config.Project) {
	restored := make(map[string]*projectServer, len(kept)+len(stopped))
	for id, ps := range kept {
		restored[id] = ps
	}
	for id, project := range stopped {
		ps, err := e.newProjectServer(project)
		if err != nil {
			slog.Error("恢复项目监听失败", "project", id, "err", err)
			continue
		}
		restored[id] = ps
		e.serveProject(ps)
	}
	e.serverMu.Lock()
	e.projectServers = restored
	e.serverMu.Unlock()
}

func (e *Engine) rollbackProjectListeners(oldProjects []config.Project) {
	startList, err := e.applyProjectListeners(oldProjects)
	if err != nil {
		slog.Error("回滚项目监听失败", "err", err)
		return
	}
	for _, ps := range startList {
		e.serveProject(ps)
	}
}

// missingResponseFileWarnings 返回引用文件缺失或不可读的启用路由警告，不阻止配置保存。
func (e *Engine) missingResponseFileWarnings(cfg *config.Config) []string {
	warnings := make([]string, 0)
	for i := range cfg.Projects {
		project := &cfg.Projects[i]
		for j := range project.Routes {
			route := &project.Routes[j]
			if route.Disabled || route.Protocol != config.ProtocolHTTP {
				continue
			}
			name := route.Name
			if name == "" {
				name = route.Path
			}
			// 代理转发路由忽略本地响应，不检查其响应文件
			if route.Proxy == "" && route.Response != nil && route.Response.BodyFile != "" && !e.responseFileExists(route.Response.BodyFile) {
				warnings = append(warnings, fmt.Sprintf("项目 %q 路由 %q 的响应文件不存在或不可读: %s", project.Name, name, route.Response.BodyFile))
			}
			for k := range route.Responses {
				bodyFile := route.Responses[k].BodyFile
				if bodyFile == "" || e.responseFileExists(bodyFile) {
					continue
				}
				warnings = append(warnings, fmt.Sprintf("项目 %q 路由 %q 的响应 #%d 文件不存在或不可读: %s", project.Name, name, k+1, bodyFile))
			}
		}
	}
	return warnings
}

func (e *Engine) responseFileExists(bodyFile string) bool {
	info, err := os.Stat(e.responseFilePath(bodyFile))
	return err == nil && !info.IsDir()
}

type adminRebind struct {
	engine       *Engine
	newAddr      string
	newURL       string
	newListener  net.Listener
	newServer    *http.Server
	oldHost      string
	oldAddr      string
	samePortBind bool
}

func (e *Engine) prepareAdminRebind(oldAdmin, newAdmin config.AdminConfig) (*adminRebind, error) {
	if oldAdmin.Host == newAdmin.Host && oldAdmin.AdminPort == newAdmin.AdminPort {
		return nil, nil
	}
	newAddr := net.JoinHostPort(newAdmin.Host, strconv.Itoa(newAdmin.AdminPort))
	if _, err := net.ResolveTCPAddr("tcp", newAddr); err != nil {
		return nil, fmt.Errorf("管理台监听地址无效（%s）: %w", newAddr, err)
	}

	change := &adminRebind{
		engine:  e,
		newAddr: newAddr,
		oldHost: oldAdmin.Host,
		oldAddr: net.JoinHostPort(oldAdmin.Host, strconv.Itoa(oldAdmin.AdminPort)),
	}

	listener, err := net.Listen("tcp", newAddr)
	if err != nil {
		if newAdmin.AdminPort == oldAdmin.AdminPort {
			// 同端口仅更换 host（如 127.0.0.1 -> 0.0.0.0），需先关闭旧监听才能绑定
			change.samePortBind = true
			change.newURL = buildURLForAddr(false, newAdmin.Host, newAdmin.Host, strconv.Itoa(newAdmin.AdminPort))
			return change, nil
		}
		return nil, fmt.Errorf("监听管理台端口失败（%s）: %w", newAddr, err)
	}
	change.newListener = listener
	change.newServer = &http.Server{Handler: e.adminHandler(), ReadHeaderTimeout: 10 * time.Second}
	change.newURL = buildURL(false, newAdmin.Host, listener.Addr())
	return change, nil
}

func (c *adminRebind) abort() {
	if c.newListener != nil {
		_ = c.newListener.Close()
		c.newListener = nil
	}
}

// run 在保存响应写完后执行管理台监听切换：优先让新监听开始服务，再优雅关闭旧管理台。
func (c *adminRebind) run() {
	e := c.engine
	e.serverMu.Lock()
	oldServer := e.adminServer
	e.serverMu.Unlock()

	if c.samePortBind {
		if oldServer != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			_ = oldServer.Shutdown(ctx)
			cancel()
		}
		listener, err := net.Listen("tcp", c.newAddr)
		if err != nil {
			slog.Error("切换管理台监听失败，尝试恢复原地址", "addr", c.newAddr, "err", err)
			restoreListener, restoreErr := net.Listen("tcp", c.oldAddr)
			if restoreErr != nil {
				slog.Error("恢复管理台监听失败", "addr", c.oldAddr, "err", restoreErr)
				return
			}
			server := &http.Server{Handler: e.adminHandler(), ReadHeaderTimeout: 10 * time.Second}
			restoreURL := buildURL(false, c.oldHost, restoreListener.Addr())
			e.serverMu.Lock()
			e.adminServer = server
			e.adminListener = restoreListener
			e.adminURL = restoreURL
			e.serverMu.Unlock()
			go e.serveAdmin(server, restoreListener)
			return
		}
		server := &http.Server{Handler: e.adminHandler(), ReadHeaderTimeout: 10 * time.Second}
		e.serverMu.Lock()
		e.adminServer = server
		e.adminListener = listener
		e.adminURL = c.newURL
		e.serverMu.Unlock()
		go e.serveAdmin(server, listener)
		return
	}

	e.serverMu.Lock()
	e.adminServer = c.newServer
	e.adminListener = c.newListener
	e.adminURL = c.newURL
	e.serverMu.Unlock()
	go e.serveAdmin(c.newServer, c.newListener)
	if oldServer != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = oldServer.Shutdown(ctx)
		cancel()
	}
}

// ReloadFromFile 从配置文件重新加载并应用配置（含旧版 v1 自动迁移）。
func (e *Engine) ReloadFromFile() (*UpdateResult, error) {
	if e.cfgPath == "" {
		return nil, errors.New("当前未关联配置文件")
	}
	cfg, err := config.Load(e.cfgPath)
	if err != nil {
		return nil, err
	}
	result, err := e.UpdateConfig(cfg, false)
	if err == nil {
		e.rememberConfigStat()
	}
	return result, err
}
