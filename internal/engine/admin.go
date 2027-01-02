package engine

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/515xmmxl/ProtoMock/internal/config"
	"github.com/515xmmxl/ProtoMock/internal/webui"
)

func (e *Engine) adminHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", e.handleHealth)
	mux.HandleFunc("GET /api/config", e.handleGetConfig)
	mux.HandleFunc("PUT /api/config", e.handlePutConfig)
	mux.HandleFunc("POST /api/config/import", e.handleImportConfig)
	mux.HandleFunc("POST /api/config/export", e.handleExportConfig)
	mux.HandleFunc("POST /api/reload", e.handleReload)
	mux.HandleFunc("POST /api/import/routes", e.handleImportRoutes)
	mux.HandleFunc("POST /api/mqtt/publish", e.handleMQTTPublish)
	mux.HandleFunc("GET /api/s7/memory", e.handleS7Memory)
	mux.HandleFunc("POST /api/s7/write", e.handleS7Write)
	mux.HandleFunc("POST /api/s7/export", e.handleS7Export)
	mux.HandleFunc("POST /api/s7/parse-memory", e.handleS7ParseMemory)
	mux.HandleFunc("GET /api/logs", e.handleLogs)
	mux.HandleFunc("DELETE /api/logs", e.handleClearLogs)
	mux.HandleFunc("GET /api/logs/stream", e.handleLogStream)
	mux.HandleFunc("GET /api/update-check", e.handleUpdateCheck)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "接口不存在"})
	})
	mux.Handle("/", webui.Handler())

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
			// 管理接口可修改配置，拒绝非本机页面的跨站请求
			if !isLocalAdminOrigin(r) {
				writeJSON(w, http.StatusForbidden, map[string]string{"error": "仅允许本机管理台访问"})
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}

func isLocalAdminOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		// curl、CLI 等非浏览器客户端不带 Origin
		return true
	}
	parsed, err := url.Parse(origin)
	if err != nil {
		return false
	}
	host := parsed.Hostname()
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

func (e *Engine) handleHealth(w http.ResponseWriter, _ *http.Request) {
	projects := e.projectStatuses()
	firstURL := ""
	if len(projects) > 0 {
		firstURL = projects[0].MockURL
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":          "ok",
		"version":         e.version,
		"mock_url":        firstURL,
		"admin_url":       e.AdminURL(),
		"config_path":     e.cfgPath,
		"started_at":      e.started,
		"config_revision": e.ConfigRevision(),
		"projects":        projects,
	})
}

func (e *Engine) handleGetConfig(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, e.state.Load().cfg)
}

func (e *Engine) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	force := r.URL.Query().Get("force") == "1"
	writeJSON(w, http.StatusOK, e.updates.Check(r.Context(), force))
}

func (e *Engine) handlePutConfig(w http.ResponseWriter, r *http.Request) {
	var next config.Config
	decoder := json.NewDecoder(io.LimitReader(r.Body, 4<<20))
	if err := decoder.Decode(&next); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "解析配置 JSON 失败: " + err.Error()})
		return
	}
	result, err := e.UpdateConfig(&next, true)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"config":          next,
		"warnings":        result.Warnings,
		"admin_url":       result.AdminURL,
		"admin_changed":   result.AdminChanged,
		"config_revision": e.ConfigRevision(),
	})
	result.ActivateAdminSwitch()
}

func (e *Engine) handleReload(w http.ResponseWriter, _ *http.Request) {
	result, err := e.ReloadFromFile()
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"config":          e.state.Load().cfg,
		"warnings":        result.Warnings,
		"admin_url":       result.AdminURL,
		"admin_changed":   result.AdminChanged,
		"config_revision": e.ConfigRevision(),
	})
	result.ActivateAdminSwitch()
}

func (e *Engine) handleImportConfig(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "读取导入内容失败: " + err.Error()})
		return
	}
	cfg, err := config.Parse(data)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	result, err := e.UpdateConfig(cfg, true)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"config":          cfg,
		"warnings":        result.Warnings,
		"admin_url":       result.AdminURL,
		"admin_changed":   result.AdminChanged,
		"config_revision": e.ConfigRevision(),
	})
	result.ActivateAdminSwitch()
}

func (e *Engine) handleExportConfig(w http.ResponseWriter, r *http.Request) {
	var cfg config.Config
	decoder := json.NewDecoder(io.LimitReader(r.Body, 4<<20))
	if err := decoder.Decode(&cfg); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "解析配置 JSON 失败: " + err.Error()})
		return
	}
	config.Normalize(&cfg)
	data, err := config.Marshal(&cfg)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "导出配置失败: " + err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="protomock.yaml"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// handleImportRoutes 解析 OpenAPI / HAR 文件文本并返回生成的路由草稿，不直接修改当前配置。
func (e *Engine) handleImportRoutes(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "读取导入内容失败: " + err.Error()})
		return
	}
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	var (
		routes   []config.Route
		warnings []string
	)
	switch format {
	case "openapi":
		routes, warnings, err = config.ParseOpenAPI(data)
	case "har":
		routes, warnings, err = config.ParseHAR(data)
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "format 仅支持 openapi 或 har"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"routes": routes, "warnings": warnings})
}

type mqttPublishRequest struct {
	ProjectID string `json:"project_id"`
	Topic     string `json:"topic"`
	Payload   string `json:"payload"`
	QoS       int    `json:"qos"`
	Retain    bool   `json:"retain"`
}

// handleMQTTPublish 供管理台调试面板向指定项目的 MQTT Broker 发布消息。
func (e *Engine) handleMQTTPublish(w http.ResponseWriter, r *http.Request) {
	var req mqttPublishRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "解析请求 JSON 失败: " + err.Error()})
		return
	}
	err := e.PublishMQTT(strings.TrimSpace(req.ProjectID), strings.TrimSpace(req.Topic), req.Payload, req.QoS, req.Retain)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (e *Engine) handleLogs(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"items": e.logs.List()})
}

func (e *Engine) handleClearLogs(w http.ResponseWriter, _ *http.Request) {
	e.logs.Clear()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (e *Engine) handleLogStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "当前响应不支持流式推送", http.StatusInternalServerError)
		return
	}
	header := w.Header()
	header.Set("Content-Type", "text/event-stream; charset=utf-8")
	header.Set("Cache-Control", "no-cache")
	header.Set("Connection", "keep-alive")
	header.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	entries, cancel := e.logs.Subscribe()
	defer cancel()
	keepalive := time.NewTicker(15 * time.Second)
	defer keepalive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-e.ctx.Done():
			return
		case entry, open := <-entries:
			if !open {
				return
			}
			payload, err := json.Marshal(entry)
			if err != nil {
				continue
			}
			fmt.Fprintf(w, "data: %s\n\n", payload)
			flusher.Flush()
		case <-keepalive.C:
			fmt.Fprint(w, ": keepalive\n\n")
			flusher.Flush()
		}
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
