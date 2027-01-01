package engine

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/515xmmxl/ProtoMock/internal/config"
	"github.com/515xmmxl/ProtoMock/internal/tmpl"
)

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
	}, start)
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
