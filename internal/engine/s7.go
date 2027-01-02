package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/515xmmxl/ProtoMock/internal/config"
	"github.com/515xmmxl/ProtoMock/internal/s7"
)

const s7ReadLogInterval = 500 * time.Millisecond

type s7ReadLogState struct {
	last    time.Time
	skipped int
}

// s7Runtime 是单个项目的 S7 服务端运行时，持有 TCP 监听、协议服务与实时内存。
type s7Runtime struct {
	engine      *Engine
	projectID   string
	projectName string
	url         string
	listener    net.Listener
	server      *s7.Server

	mu     sync.Mutex
	cfg    *config.S7Config
	readMu sync.Mutex
	readCh map[string]*s7ReadLogState
}

func newS7Runtime(e *Engine, project *config.Project, blocks []config.S7Block) (*s7Runtime, error) {
	addr := net.JoinHostPort(project.Host, strconv.Itoa(project.S7.Port))
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("监听地址 %s 失败: %w", addr, err)
	}
	runtime := &s7Runtime{
		engine:      e,
		projectID:   project.ID,
		projectName: project.Name,
		url:         buildS7URL(project.Host, project.S7.Port),
		listener:    listener,
		cfg:         project.S7,
		readCh:      make(map[string]*s7ReadLogState),
	}
	opts, err := s7Options(project.S7, blocks, runtime.onEvent)
	if err != nil {
		_ = listener.Close()
		return nil, err
	}
	runtime.server = s7.NewServer(opts)
	return runtime, nil
}

func s7Options(cfg *config.S7Config, blocks []config.S7Block, onEvent func(s7.Event)) (s7.Options, error) {
	store, err := s7.NewStore(toS7Blocks(blocks))
	if err != nil {
		return s7.Options{}, err
	}
	opts := s7.Options{
		PDUSize: cfg.PDUSize,
		Rack:    cfg.Rack,
		Slot:    cfg.Slot,
		Identity: s7.Identity{
			OrderNumber:  cfg.Identity.OrderNumber,
			ModuleType:   cfg.Identity.ModuleType,
			SerialNumber: cfg.Identity.SerialNumber,
		},
		Store:   store,
		OnEvent: onEvent,
	}
	return opts, nil
}

func toS7Blocks(blocks []config.S7Block) []s7.Block {
	out := make([]s7.Block, 0, len(blocks))
	for i := range blocks {
		b := &blocks[i]
		sb := s7.Block{
			Area:     b.Area,
			DB:       b.DB,
			Start:    b.Start,
			Size:     b.Size,
			ReadOnly: b.Access == "readonly",
		}
		if len(b.Values) > 0 {
			sb.Fields = make([]s7.Field, 0, len(b.Values))
			for j := range b.Values {
				v := &b.Values[j]
				sb.Fields = append(sb.Fields, s7.Field{
					Offset: v.Offset,
					Bit:    v.Bit,
					Type:   v.Type,
					Length: v.Length,
					Value:  v.Value,
				})
			}
		}
		out = append(out, sb)
	}
	return out
}

func (r *s7Runtime) serve() error {
	return r.server.Serve(r.listener)
}

func (r *s7Runtime) close() error {
	err := r.server.Close()
	if closeErr := r.listener.Close(); closeErr != nil && !errors.Is(closeErr, net.ErrClosed) && err == nil {
		// Server.Close 已关闭监听时再次关闭会返回 ErrClosed，属于正常幂等场景
		err = closeErr
	}
	return err
}

func (r *s7Runtime) update(cfg *config.S7Config, blocks []config.S7Block) error {
	opts, err := s7Options(cfg, blocks, r.onEvent)
	if err != nil {
		return err
	}
	r.mu.Lock()
	r.cfg = cfg
	r.server.Update(opts)
	r.mu.Unlock()
	return nil
}

func (r *s7Runtime) snapshot() []s7.BlockSnapshot {
	return r.server.Snapshot()
}

func (r *s7Runtime) setField(blockIndex, fieldIndex int, value any) (any, error) {
	normalized, err := r.server.SetField(blockIndex, fieldIndex, value)
	if err != nil {
		return nil, err
	}
	r.engine.logs.Add(LogEntry{
		Protocol:     "s7",
		ProjectID:    r.projectID,
		ProjectName:  r.projectName,
		Method:       "WRITE",
		Path:         fmt.Sprintf("区块 #%d 字段 #%d", blockIndex+1, fieldIndex+1),
		Status:       200,
		Matched:      true,
		Message:      "管理台写入实时内存（未保存为初始值）",
		RequestBody:  fmt.Sprintf("%v", value),
		ResponseBody: fmt.Sprintf("%v", normalized),
		Event:        "write",
	})
	return normalized, nil
}

func (r *s7Runtime) onEvent(ev s7.Event) {
	status := ev.Status
	if status == 0 {
		status = 200
	}
	entry := LogEntry{
		Protocol:     "s7",
		ProjectID:    r.projectID,
		ProjectName:  r.projectName,
		Method:       ev.Method,
		Path:         ev.Path,
		Status:       status,
		Matched:      ev.Matched,
		Message:      ev.Message,
		RequestBody:  ev.Request,
		ResponseBody: ev.Response,
		Event:        ev.Type,
	}
	if ev.Type == "read" {
		now := time.Now()
		r.readMu.Lock()
		if r.readCh == nil {
			r.readCh = make(map[string]*s7ReadLogState)
		}
		state := r.readCh[ev.Remote]
		if state == nil {
			state = &s7ReadLogState{last: now}
			r.readCh[ev.Remote] = state
		}
		if now.Sub(state.last) < s7ReadLogInterval {
			state.skipped++
			r.readMu.Unlock()
			return
		}
		if state.skipped > 0 {
			entry.Message += fmt.Sprintf("（期间省略 %d 次读取日志）", state.skipped)
			state.skipped = 0
		}
		state.last = now
		r.readMu.Unlock()
	} else if ev.Type == "disconnect" {
		r.readMu.Lock()
		delete(r.readCh, ev.Remote)
		r.readMu.Unlock()
	}
	r.engine.logs.Add(entry)
}

func buildS7URL(configuredHost string, port int) string {
	host := configuredHost
	if host == "" || host == "0.0.0.0" || host == "::" || host == "[::]" {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

func (e *Engine) validateS7Projects(projects []config.Project) error {
	for i := range projects {
		project := &projects[i]
		if project.S7 == nil || (!project.S7.Enabled && project.S7.MemoryFile == "") {
			continue
		}
		if _, err := config.ResolveS7Blocks(e.configDir(), project.S7); err != nil {
			return fmt.Errorf("项目 %q 的 S7 配置无效: %w", project.Name, err)
		}
	}
	return nil
}

// updateRunningS7 在配置热更新后刷新未重建监听的项目的 S7 内存与身份配置。
func (e *Engine) updateRunningS7(projects []config.Project) {
	e.serverMu.Lock()
	servers := make(map[string]*projectServer, len(e.projectServers))
	for id, ps := range e.projectServers {
		servers[id] = ps
	}
	e.serverMu.Unlock()
	for i := range projects {
		project := &projects[i]
		if project.S7 == nil || !project.S7.Enabled {
			continue
		}
		ps := servers[project.ID]
		if ps == nil || ps.s7 == nil {
			continue
		}
		blocks, err := config.ResolveS7Blocks(e.configDir(), project.S7)
		if err != nil {
			slog.Error("热更新 S7 内存配置失败", "project", project.Name, "err", err)
			continue
		}
		if err := ps.s7.update(project.S7, blocks); err != nil {
			slog.Error("热更新 S7 内存配置失败", "project", project.Name, "err", err)
		}
	}
}

func (e *Engine) findProjectForS7(projectID string) *config.Project {
	st := e.state.Load()
	if st == nil {
		return nil
	}
	projectID = strings.TrimSpace(projectID)
	for i := range st.cfg.Projects {
		project := &st.cfg.Projects[i]
		if projectID == "" || project.ID == projectID {
			return project
		}
	}
	return nil
}

func (e *Engine) s7RuntimeFor(projectID string) (*config.Project, *s7Runtime) {
	project := e.findProjectForS7(projectID)
	if project == nil {
		return nil, nil
	}
	e.serverMu.Lock()
	ps := e.projectServers[project.ID]
	e.serverMu.Unlock()
	if ps == nil || ps.s7 == nil {
		return project, nil
	}
	return project, ps.s7
}

func (e *Engine) handleS7Memory(w http.ResponseWriter, r *http.Request) {
	projectID := strings.TrimSpace(r.URL.Query().Get("project_id"))
	project, runtime := e.s7RuntimeFor(projectID)
	if project == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "项目不存在"})
		return
	}
	payload := map[string]any{
		"project_id": project.ID,
		"enabled":    false,
		"blocks":     []s7.BlockSnapshot{},
	}
	if project.S7 != nil {
		payload["memory_file"] = project.S7.MemoryFile
	}
	if runtime == nil {
		writeJSON(w, http.StatusOK, payload)
		return
	}
	payload["enabled"] = true
	payload["blocks"] = runtime.snapshot()
	writeJSON(w, http.StatusOK, payload)
}

type s7WriteRequest struct {
	ProjectID string `json:"project_id"`
	Block     int    `json:"block"`
	Field     int    `json:"field"`
	Value     any    `json:"value"`
}

func (e *Engine) handleS7Write(w http.ResponseWriter, r *http.Request) {
	var req s7WriteRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "解析请求 JSON 失败: " + err.Error()})
		return
	}
	project, runtime := e.s7RuntimeFor(req.ProjectID)
	if project == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "项目不存在"})
		return
	}
	if runtime == nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "该项目的 S7 服务未启用"})
		return
	}
	value, err := runtime.setField(req.Block, req.Field, req.Value)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "value": value})
}

type s7ExportRequest struct {
	ProjectID  string            `json:"project_id"`
	Format     string            `json:"format"`
	Blocks     *[]config.S7Block `json:"blocks"`
	MemoryFile string            `json:"memory_file"`
}

// handleS7Export 将 S7 区块定义导出为 memory_file 标准 YAML/JSON。
// 传入 blocks 时导出页面当前（可含未保存修改）配置；未传 blocks 时按项目配置或 memory_file 解析后导出。
func (e *Engine) handleS7Export(w http.ResponseWriter, r *http.Request) {
	var req s7ExportRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "解析请求 JSON 失败: " + err.Error()})
		return
	}
	project := e.findProjectForS7(req.ProjectID)
	if project == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "项目不存在"})
		return
	}
	format := strings.ToLower(strings.TrimSpace(req.Format))
	if format != "yaml" && format != "json" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "format 仅支持 yaml 或 json"})
		return
	}

	var blocks []config.S7Block
	if req.Blocks != nil {
		blocks = *req.Blocks
		if blocks == nil {
			blocks = []config.S7Block{}
		}
		config.NormalizeS7Blocks(blocks)
		if err := config.ValidateS7Blocks(blocks); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "S7 区块配置校验未通过: " + err.Error()})
			return
		}
	} else {
		s7cfg := project.S7
		if memFile := strings.TrimSpace(req.MemoryFile); memFile != "" {
			s7cfg = &config.S7Config{MemoryFile: memFile}
		}
		if s7cfg != nil {
			resolved, err := config.ResolveS7Blocks(e.configDir(), s7cfg)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			blocks = resolved
		}
		if blocks == nil {
			blocks = []config.S7Block{}
		}
		// 内联区块可能来自旧配置，导出前同样规范化并校验，保证导出文件可再次导入
		config.NormalizeS7Blocks(blocks)
		if err := config.ValidateS7Blocks(blocks); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "S7 区块配置校验未通过: " + err.Error()})
			return
		}
	}

	var (
		data        []byte
		contentType string
		filename    string
		err         error
	)
	if format == "json" {
		data, err = config.MarshalS7MemoryJSON(blocks)
		contentType = "application/json; charset=utf-8"
		filename = "s7-memory.json"
	} else {
		data, err = config.MarshalS7MemoryYAML(blocks)
		contentType = "application/yaml; charset=utf-8"
		filename = "s7-memory.yaml"
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "导出 S7 配置失败: " + err.Error()})
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// handleS7ParseMemory 解析上传的 memory_file YAML/JSON，返回校验并规范化后的区块定义。
func (e *Engine) handleS7ParseMemory(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "读取导入内容失败: " + err.Error()})
		return
	}
	blocks, err := config.ParseS7MemoryFile(data)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"blocks": blocks})
}
