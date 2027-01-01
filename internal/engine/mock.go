package engine

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/515xmmxl/ProtoMock/internal/config"
	"github.com/515xmmxl/ProtoMock/internal/tmpl"
)

const (
	maxBodyBytes    = 1 << 20
	maxLogBodyBytes = 8 << 10
)

type logResult struct {
	Protocol        string
	Method          string
	Status          int
	Matched         bool
	RouteID         string
	RouteName       string
	ResponseHeaders map[string]string
	ResponseBody    string
	Event           string
	Message         string
}

func (e *Engine) handleMock(w http.ResponseWriter, r *http.Request, projectID string) {
	start := time.Now()
	st := e.state.Load()
	project := st.projects[projectID]
	if project == nil {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"项目不存在或尚未就绪"}`))
		return
	}

	bodyBytes, _ := io.ReadAll(io.LimitReader(r.Body, maxBodyBytes+1))
	if len(bodyBytes) > maxBodyBytes {
		bodyBytes = bodyBytes[:maxBodyBytes]
	}
	body := string(bodyBytes)

	if project.cors {
		addCORSHeaders(w, r)
		if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
			w.WriteHeader(http.StatusNoContent)
			e.recordLog(project, r, body, logResult{
				Protocol:  config.ProtocolHTTP,
				Method:    r.Method,
				Status:    http.StatusNoContent,
				Matched:   true,
				RouteName: "CORS 预检",
				ResponseHeaders: map[string]string{
					"Access-Control-Allow-Origin":  "*",
					"Access-Control-Allow-Methods": corsAllowMethods,
				},
			}, start)
			return
		}
	}

	// 浏览器访问模拟接口时会自动请求 favicon.ico：未显式配置对应路由时静默返回 204，不写入请求日志
	if isFaviconRequest(r) && !hasFaviconRoute(project) {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	if isWebSocketUpgrade(r) {
		for _, cr := range project.routes {
			if cr.route.Protocol != config.ProtocolWebSocket {
				continue
			}
			params, ok := cr.match(r, body)
			if !ok {
				continue
			}
			e.handleWebSocket(w, r, project, cr, params, body, start)
			return
		}
		e.writeNotFound(w, r, project, body, start)
		return
	}

	for _, cr := range project.routes {
		if cr.route.Protocol == config.ProtocolWebSocket {
			continue
		}
		params, ok := cr.match(r, body)
		if !ok {
			continue
		}
		if cr.route.Protocol == config.ProtocolSSE {
			e.handleSSE(w, r, project, cr, params, body, start)
			return
		}
		e.handleHTTP(w, r, project, cr, params, body, start)
		return
	}
	e.writeNotFound(w, r, project, body, start)
}

func (e *Engine) handleHTTP(w http.ResponseWriter, r *http.Request, project *compiledProject, cr *compiledRoute, params map[string]string, body string, start time.Time) {
	resp := cr.selectResponse()
	if resp == nil {
		resp = cr.route.Response
	}
	if resp == nil {
		e.writeNotFound(w, r, project, body, start)
		return
	}
	if resp.DelayMs > 0 && !sleepWithContext(r.Context(), e.ctx, time.Duration(resp.DelayMs)*time.Millisecond) {
		return
	}
	if cr.proxy != nil {
		e.handleHTTPProxy(w, r, project, cr, body, start)
		return
	}
	if resp.Drop {
		e.handleHTTPDrop(w, r, project, cr, body, start)
		return
	}

	data := e.buildTemplateData(r, params, body, "", 0)
	headers, err := renderResponseHeaders(resp.Headers, data)
	if err != nil {
		e.writeRenderError(w, r, project, cr, body, start, err)
		return
	}
	if resp.BodyFile != "" {
		e.handleHTTPFile(w, r, project, cr, resp, headers, body, start)
		return
	}

	renderedBody, err := tmpl.Render(resp.Body, data)
	if err != nil {
		e.writeRenderError(w, r, project, cr, body, start, err)
		return
	}
	for key, value := range headers {
		w.Header().Set(key, value)
	}
	if renderedBody != "" && w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
	}
	w.WriteHeader(resp.Status)
	_, _ = w.Write([]byte(renderedBody))

	e.recordLog(project, r, body, logResult{
		Protocol:        config.ProtocolHTTP,
		Method:          r.Method,
		Status:          resp.Status,
		Matched:         true,
		RouteID:         cr.route.ID,
		RouteName:       cr.route.Name,
		ResponseHeaders: headers,
		ResponseBody:    renderedBody,
	}, start)
}

func renderResponseHeaders(configured map[string]string, data tmpl.Data) (map[string]string, error) {
	headers := make(map[string]string, len(configured))
	for key, value := range configured {
		renderedValue, err := tmpl.Render(value, data)
		if err != nil {
			return nil, err
		}
		headers[key] = renderedValue
	}
	return headers, nil
}

func (e *Engine) writeNotFound(w http.ResponseWriter, r *http.Request, project *compiledProject, body string, start time.Time) {
	payload, _ := json.Marshal(map[string]string{
		"error":  "未匹配到模拟路由",
		"method": r.Method,
		"path":   r.URL.Path,
	})
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write(payload)
	e.recordLog(project, r, body, logResult{
		Protocol:        config.ProtocolHTTP,
		Method:          r.Method,
		Status:          http.StatusNotFound,
		Matched:         false,
		ResponseHeaders: map[string]string{"Content-Type": "application/json; charset=utf-8"},
		ResponseBody:    string(payload),
	}, start)
}

func (e *Engine) writeRenderError(w http.ResponseWriter, r *http.Request, project *compiledProject, cr *compiledRoute, body string, start time.Time, err error) {
	payload, _ := json.Marshal(map[string]string{"error": "模板渲染失败: " + err.Error()})
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusInternalServerError)
	_, _ = w.Write(payload)
	slog.Warn("模板渲染失败", "route", cr.route.Name, "path", r.URL.Path, "err", err)
	e.recordLog(project, r, body, logResult{
		Protocol:        config.ProtocolHTTP,
		Method:          r.Method,
		Status:          http.StatusInternalServerError,
		Matched:         true,
		RouteID:         cr.route.ID,
		RouteName:       cr.route.Name,
		ResponseHeaders: map[string]string{"Content-Type": "application/json; charset=utf-8"},
		ResponseBody:    string(payload),
	}, start)
}

func (e *Engine) recordLog(project *compiledProject, r *http.Request, requestBody string, result logResult, start time.Time) {
	protocol := result.Protocol
	if protocol == "" {
		protocol = config.ProtocolHTTP
	}
	method := result.Method
	if method == "" {
		method = r.Method
	}
	var durationMs int64
	if !start.IsZero() {
		durationMs = time.Since(start).Milliseconds()
	}
	entry := LogEntry{
		Protocol:        protocol,
		Method:          method,
		Path:            r.URL.Path,
		Query:           r.URL.RawQuery,
		RequestHeaders:  flattenHeaders(r.Header),
		RequestBody:     truncateText(requestBody, maxLogBodyBytes),
		Status:          result.Status,
		DurationMs:      durationMs,
		Matched:         result.Matched,
		RouteID:         result.RouteID,
		RouteName:       result.RouteName,
		ResponseHeaders: result.ResponseHeaders,
		ResponseBody:    truncateText(result.ResponseBody, maxLogBodyBytes),
		Event:           result.Event,
		Message:         truncateText(result.Message, maxLogBodyBytes),
	}
	if project != nil {
		entry.ProjectID = project.id
		entry.ProjectName = project.name
	}
	e.logs.Add(entry)
}

func (e *Engine) recordWSLog(project *compiledProject, cr *compiledRoute, r *http.Request, event, message string, status int) {
	entry := LogEntry{
		Protocol:    config.ProtocolWebSocket,
		Method:      "WS",
		Path:        r.URL.Path,
		Query:       r.URL.RawQuery,
		Status:      status,
		Matched:     true,
		RouteID:     cr.route.ID,
		RouteName:   cr.route.Name,
		Event:       event,
		Message:     truncateText(message, maxLogBodyBytes),
		RequestBody: "",
	}
	if project != nil {
		entry.ProjectID = project.id
		entry.ProjectName = project.name
	}
	if event == "connect" {
		entry.RequestHeaders = flattenHeaders(r.Header)
	}
	e.logs.Add(entry)
}

func (e *Engine) buildTemplateData(r *http.Request, params map[string]string, body, message string, seq int) tmpl.Data {
	queryValues := r.URL.Query()
	query := make(map[string]string, len(queryValues))
	for key, values := range queryValues {
		if len(values) > 0 {
			query[key] = values[0]
		}
	}
	headers := make(map[string]string, len(r.Header))
	for key, values := range r.Header {
		headers[key] = strings.Join(values, ", ")
	}
	if params == nil {
		params = map[string]string{}
	}
	return tmpl.Data{
		Method:     r.Method,
		Path:       r.URL.Path,
		Query:      query,
		Headers:    headers,
		Body:       body,
		PathParams: params,
		Message:    message,
		Seq:        seq,
		Now:        time.Now(),
		BaseDir:    e.configDir(),
	}
}

func flattenHeaders(header http.Header) map[string]string {
	if len(header) == 0 {
		return nil
	}
	out := make(map[string]string, len(header))
	for key, values := range header {
		out[key] = strings.Join(values, ", ")
	}
	return out
}

const corsAllowMethods = "GET, POST, PUT, PATCH, DELETE, OPTIONS, HEAD"

func addCORSHeaders(w http.ResponseWriter, r *http.Request) {
	header := w.Header()
	header.Set("Access-Control-Allow-Origin", "*")
	header.Set("Access-Control-Allow-Methods", corsAllowMethods)
	if requested := r.Header.Get("Access-Control-Request-Headers"); requested != "" {
		header.Set("Access-Control-Allow-Headers", requested)
	} else {
		header.Set("Access-Control-Allow-Headers", "*")
	}
	header.Set("Access-Control-Max-Age", "86400")
}

// isFaviconRequest 判断是否为浏览器自动发起的 favicon.ico 请求。
func isFaviconRequest(r *http.Request) bool {
	return r.URL.Path == "/favicon.ico" && (r.Method == http.MethodGet || r.Method == http.MethodHead)
}

// hasFaviconRoute 判断项目是否显式配置了 /favicon.ico 路由；显式配置时仍按正常路由匹配并记录日志。
func hasFaviconRoute(project *compiledProject) bool {
	for _, cr := range project.routes {
		if cr.route.Protocol == config.ProtocolWebSocket {
			continue
		}
		if cr.route.Path == "/favicon.ico" {
			return true
		}
	}
	return false
}

func isWebSocketUpgrade(r *http.Request) bool {
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		return false
	}
	return strings.Contains(strings.ToLower(r.Header.Get("Connection")), "upgrade")
}
