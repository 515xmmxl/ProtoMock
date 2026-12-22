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
	mux.HandleFunc("POST /api/reload", e.handleReload)
	mux.HandleFunc("GET /api/logs", e.handleLogs)
	mux.HandleFunc("DELETE /api/logs", e.handleClearLogs)
	mux.HandleFunc("GET /api/logs/stream", e.handleLogStream)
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
	writeJSON(w, http.StatusOK, map[string]any{
		"status":      "ok",
		"version":     e.version,
		"mock_url":    e.mockURL,
		"admin_url":   e.adminURL,
		"config_path": e.cfgPath,
		"started_at":  e.started,
	})
}

func (e *Engine) handleGetConfig(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, e.state.Load().cfg)
}

func (e *Engine) handlePutConfig(w http.ResponseWriter, r *http.Request) {
	var next config.Config
	decoder := json.NewDecoder(io.LimitReader(r.Body, 4<<20))
	if err := decoder.Decode(&next); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "解析配置 JSON 失败: " + err.Error()})
		return
	}
	warnings, err := e.UpdateConfig(&next, true)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"config":   next,
		"warnings": warnings,
	})
}

func (e *Engine) handleReload(w http.ResponseWriter, _ *http.Request) {
	warnings, err := e.ReloadFromFile()
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"config":   e.state.Load().cfg,
		"warnings": warnings,
	})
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
