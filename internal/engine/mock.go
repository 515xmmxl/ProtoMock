package engine

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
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
			})
			return
		}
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
	resp := cr.route.Response
	if resp.DelayMs > 0 && !sleepWithContext(r.Context(), e.ctx, time.Duration(resp.DelayMs)*time.Millisecond) {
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
	})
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

// handleHTTPFile 以流式方式返回本地响应文件，不把文件内容读入内存或日志。
func (e *Engine) handleHTTPFile(w http.ResponseWriter, r *http.Request, project *compiledProject, cr *compiledRoute, resp *config.HTTPResponse, headers map[string]string, body string, start time.Time) {
	filePath := e.responseFilePath(resp.BodyFile)
	file, err := os.Open(filePath)
	if err != nil {
		reason := err.Error()
		if os.IsNotExist(err) {
			reason = "响应文件不存在"
		}
		e.writeFileError(w, r, project, cr, resp.BodyFile, reason, body, start)
		return
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		e.writeFileError(w, r, project, cr, resp.BodyFile, err.Error(), body, start)
		return
	}
	if info.IsDir() {
		e.writeFileError(w, r, project, cr, resp.BodyFile, "路径是目录，不是文件", body, start)
		return
	}

	hasContentType := false
	for key, value := range headers {
		w.Header().Set(key, value)
		if strings.EqualFold(key, "Content-Type") {
			hasContentType = true
		}
	}
	if !hasContentType {
		contentType := mime.TypeByExtension(filepath.Ext(filePath))
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		if (strings.HasPrefix(contentType, "text/") || contentType == "application/json") && !strings.Contains(contentType, "charset") {
			contentType += "; charset=utf-8"
		}
		w.Header().Set("Content-Type", contentType)
		headers["Content-Type"] = contentType
	}
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	w.WriteHeader(resp.Status)
	_, _ = io.Copy(w, file)

	e.recordLog(project, r, body, logResult{
		Protocol:        config.ProtocolHTTP,
		Method:          r.Method,
		Status:          resp.Status,
		Matched:         true,
		RouteID:         cr.route.ID,
		RouteName:       cr.route.Name,
		ResponseHeaders: headers,
		ResponseBody:    fmt.Sprintf("[文件响应] %s（%s）", resp.BodyFile, formatFileSize(info.Size())),
	})
}

func (e *Engine) writeFileError(w http.ResponseWriter, r *http.Request, project *compiledProject, cr *compiledRoute, bodyFile, reason, body string, start time.Time) {
	payload, _ := json.Marshal(map[string]string{
		"error": "读取响应文件失败: " + reason,
		"file":  bodyFile,
	})
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusInternalServerError)
	_, _ = w.Write(payload)
	slog.Warn("读取响应文件失败", "route", cr.route.Name, "file", bodyFile, "reason", reason)
	e.recordLog(project, r, body, logResult{
		Protocol:        config.ProtocolHTTP,
		Method:          r.Method,
		Status:          http.StatusInternalServerError,
		Matched:         true,
		RouteID:         cr.route.ID,
		RouteName:       cr.route.Name,
		ResponseHeaders: map[string]string{"Content-Type": "application/json; charset=utf-8"},
		ResponseBody:    string(payload),
	})
}

func formatFileSize(size int64) string {
	switch {
	case size >= 1<<20:
		return fmt.Sprintf("%.2f MB", float64(size)/(1<<20))
	case size >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(size)/(1<<10))
	default:
		return fmt.Sprintf("%d B", size)
	}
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
	})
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
	})
}

func (e *Engine) recordLog(project *compiledProject, r *http.Request, requestBody string, result logResult) {
	protocol := result.Protocol
	if protocol == "" {
		protocol = config.ProtocolHTTP
	}
	method := result.Method
	if method == "" {
		method = r.Method
	}
	entry := LogEntry{
		Protocol:        protocol,
		Method:          method,
		Path:            r.URL.Path,
		Query:           r.URL.RawQuery,
		RequestHeaders:  flattenHeaders(r.Header),
		RequestBody:     truncateText(requestBody, maxLogBodyBytes),
		Status:          result.Status,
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

func (e *Engine) handleSSE(w http.ResponseWriter, r *http.Request, project *compiledProject, cr *compiledRoute, params map[string]string, body string, start time.Time) {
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

	plan := make([]config.SSEEvent, 0)
	for _, event := range cr.route.SSE.Events {
		count := event.Count
		if count <= 0 {
			count = 1
		}
		for i := 0; i < count; i++ {
			plan = append(plan, event)
		}
	}

	sent := 0
	summary := ""
	for idx, event := range plan {
		if e.isStopped(r) {
			break
		}
		seq := idx + 1
		data := e.buildTemplateData(r, params, body, "", seq)
		idText, errID := tmpl.Render(event.ID, data)
		eventText, errEvent := tmpl.Render(event.Event, data)
		payload, errData := tmpl.Render(event.Data, data)
		if err := firstError(errID, errEvent, errData); err != nil {
			fmt.Fprintf(w, "event: error\ndata: %s\n\n", strings.ReplaceAll(err.Error(), "\n", " "))
			flusher.Flush()
			summary = "SSE 模板渲染失败: " + err.Error()
			break
		}
		writeSSEEvent(w, idText, eventText, payload)
		flusher.Flush()
		sent++
		summary = fmt.Sprintf("已发送 %d 条 SSE 事件，最后一条: %s", sent, payload)

		if idx < len(plan)-1 && event.IntervalMs > 0 {
			if !sleepWithContext(r.Context(), e.ctx, time.Duration(event.IntervalMs)*time.Millisecond) {
				break
			}
		}
	}

	e.recordLog(project, r, body, logResult{
		Protocol:        config.ProtocolSSE,
		Method:          r.Method,
		Status:          http.StatusOK,
		Matched:         true,
		RouteID:         cr.route.ID,
		RouteName:       cr.route.Name,
		ResponseHeaders: map[string]string{"Content-Type": "text/event-stream; charset=utf-8"},
		ResponseBody:    summary,
	})
}

func firstError(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func writeSSEEvent(w io.Writer, id, event, data string) {
	if event != "" {
		fmt.Fprintf(w, "event: %s\n", sanitizeSSELine(event))
	}
	if id != "" {
		fmt.Fprintf(w, "id: %s\n", sanitizeSSELine(id))
	}
	for _, line := range strings.Split(data, "\n") {
		line = strings.TrimSuffix(line, "\r")
		fmt.Fprintf(w, "data: %s\n", line)
	}
	fmt.Fprint(w, "\n")
}

func sanitizeSSELine(value string) string {
	value = strings.ReplaceAll(value, "\r", "")
	return strings.ReplaceAll(value, "\n", " ")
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

func isWebSocketUpgrade(r *http.Request) bool {
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		return false
	}
	return strings.Contains(strings.ToLower(r.Header.Get("Connection")), "upgrade")
}
