package engine

import (
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/515xmmxl/ProtoMock/internal/config"
)

// handleHTTPDrop 在延迟后直接关闭连接，模拟服务端超时或网络异常。
func (e *Engine) handleHTTPDrop(w http.ResponseWriter, r *http.Request, project *compiledProject, cr *compiledRoute, body string, start time.Time) {
	hijacked := false
	if hijacker, ok := w.(http.Hijacker); ok {
		if conn, _, err := hijacker.Hijack(); err == nil {
			_ = conn.Close()
			hijacked = true
		}
	}
	e.recordLog(project, r, body, logResult{
		Protocol:     config.ProtocolHTTP,
		Method:       r.Method,
		Status:       0,
		Matched:      true,
		RouteID:      cr.route.ID,
		RouteName:    cr.route.Name,
		ResponseBody: "已按配置主动断开连接",
	}, start)
	if !hijacked {
		// HTTP/2 等不支持 Hijack 的场景直接中断响应，避免客户端收到空 200
		panic(http.ErrAbortHandler)
	}
}

// handleHTTPProxy 将命中路由的请求转发到上游并记录上游响应；请求体在匹配阶段已被读取，转发前恢复。
func (e *Engine) handleHTTPProxy(w http.ResponseWriter, r *http.Request, project *compiledProject, cr *compiledRoute, body string, start time.Time) {
	r.Body = io.NopCloser(strings.NewReader(body))
	// 匹配阶段读取请求体时按上限截断，转发前同步长度避免上游按旧长度等待
	r.ContentLength = int64(len(body))
	recorder := &proxyResponseRecorder{ResponseWriter: w}
	cr.proxy.ServeHTTP(recorder, r)
	status := recorder.status
	if status == 0 {
		status = http.StatusOK
	}
	e.recordLog(project, r, body, logResult{
		Protocol:        config.ProtocolHTTP,
		Method:          r.Method,
		Status:          status,
		Matched:         true,
		RouteID:         cr.route.ID,
		RouteName:       cr.route.Name,
		ResponseHeaders: flattenHeaders(w.Header()),
		ResponseBody:    recorder.body.String(),
	}, start)
}

// proxyResponseRecorder 捕获上游响应的状态码与响应体（限制日志大小），并透传 Flush 支持流式响应。
type proxyResponseRecorder struct {
	http.ResponseWriter
	status int
	body   strings.Builder
}

func (r *proxyResponseRecorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *proxyResponseRecorder) Write(p []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	if r.body.Len() < maxLogBodyBytes {
		chunk := p
		if remaining := maxLogBodyBytes - r.body.Len(); len(chunk) > remaining {
			chunk = chunk[:remaining]
		}
		r.body.Write(chunk)
	}
	return r.ResponseWriter.Write(p)
}

func (r *proxyResponseRecorder) Flush() {
	if flusher, ok := r.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}
