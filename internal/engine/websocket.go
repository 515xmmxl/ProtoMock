package engine

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/coder/websocket"

	"github.com/515xmmxl/ProtoMock/internal/tmpl"
)

func (e *Engine) handleWebSocket(w http.ResponseWriter, r *http.Request, project *compiledProject, cr *compiledRoute, params map[string]string, body string, start time.Time) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		// 本地模拟器允许任意来源的客户端连接（Postman、浏览器页面等）
		InsecureSkipVerify: true,
	})
	if err != nil {
		slog.Warn("WebSocket 握手失败", "path", r.URL.Path, "err", err)
		return
	}

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	go func() {
		select {
		case <-e.ctx.Done():
			cancel()
		case <-ctx.Done():
		}
	}()
	defer conn.CloseNow()

	e.recordWSLog(project, cr, r, "connect", "WebSocket 连接已建立", http.StatusSwitchingProtocols)

	for _, outbound := range cr.route.WebSocket.OnConnect {
		if outbound.DelayMs > 0 && !sleepWithContext(r.Context(), e.ctx, time.Duration(outbound.DelayMs)*time.Millisecond) {
			return
		}
		text, renderErr := tmpl.Render(outbound.Send, e.buildTemplateData(r, params, body, "", 0))
		if renderErr != nil {
			slog.Warn("WebSocket 连接消息模板渲染失败", "route", cr.route.Name, "err", renderErr)
			continue
		}
		if writeErr := writeWS(ctx, conn, websocket.MessageText, text); writeErr != nil {
			return
		}
		e.recordWSLog(project, cr, r, "send", text, 0)
	}

	for {
		msgType, payload, readErr := conn.Read(ctx)
		if readErr != nil {
			break
		}
		text := string(payload)
		e.recordWSLog(project, cr, r, "receive", text, 0)

		for _, rule := range cr.route.WebSocket.OnMessage {
			if rule.Match != "*" && rule.Match != text {
				continue
			}
			if rule.DelayMs > 0 && !sleepWithContext(r.Context(), e.ctx, time.Duration(rule.DelayMs)*time.Millisecond) {
				return
			}
			if rule.Echo {
				if writeErr := writeWS(ctx, conn, msgType, text); writeErr != nil {
					return
				}
				e.recordWSLog(project, cr, r, "send", text, 0)
			}
			if rule.Send != "" {
				rendered, renderErr := tmpl.Render(rule.Send, e.buildTemplateData(r, params, body, text, 0))
				if renderErr != nil {
					slog.Warn("WebSocket 消息模板渲染失败", "route", cr.route.Name, "err", renderErr)
					break
				}
				if writeErr := writeWS(ctx, conn, websocket.MessageText, rendered); writeErr != nil {
					return
				}
				e.recordWSLog(project, cr, r, "send", rendered, 0)
			}
			// 按配置顺序只应用第一条命中的规则
			break
		}
	}

	e.recordWSLog(project, cr, r, "close", "WebSocket 连接已关闭", 0)
	_ = conn.Close(websocket.StatusNormalClosure, "")
}

func writeWS(ctx context.Context, conn *websocket.Conn, msgType websocket.MessageType, text string) error {
	writeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return conn.Write(writeCtx, msgType, []byte(text))
}
