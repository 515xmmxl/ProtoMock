package engine

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/515xmmxl/ProtoMock/internal/config"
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

	// connCtx 在客户端断开或处理器退出时取消，用于及时停止所有后台周期推送
	connCtx, cancelConn := context.WithCancel(ctx)
	var pushWG sync.WaitGroup
	var pushMu sync.Mutex
	var pushSeq atomic.Int64
	var stopOnce sync.Once
	stopPush := func() {
		stopOnce.Do(func() {
			cancelConn()
			pushWG.Wait()
		})
	}
	defer stopPush()

	// sendPush 串行执行序号分配、模板渲染与写入，保证主动推送的 {{seq}} 按到达顺序递增
	sendPush := func(outbound config.WSOutbound) error {
		pushMu.Lock()
		defer pushMu.Unlock()
		text, renderErr := tmpl.Render(outbound.Send, e.buildTemplateData(r, params, body, "", int(pushSeq.Add(1))))
		if renderErr != nil {
			slog.Warn("WebSocket 主动推送模板渲染失败", "route", cr.route.Name, "err", renderErr)
			return nil
		}
		if writeErr := writeWS(connCtx, conn, websocket.MessageText, text); writeErr != nil {
			return writeErr
		}
		e.recordWSLog(project, cr, r, "send", text, 0)
		return nil
	}

	e.recordWSLog(project, cr, r, "connect", "WebSocket 连接已建立", http.StatusSwitchingProtocols)

	// 周期推送放到独立 goroutine，避免阻塞 on_connect 顺序执行和 conn.Read 消息处理
	for _, outbound := range cr.route.WebSocket.OnConnect {
		if outbound.IntervalMs <= 0 {
			continue
		}
		pushWG.Add(1)
		go func(item config.WSOutbound) {
			defer pushWG.Done()
			if item.DelayMs > 0 && !sleepWithContext(connCtx, e.ctx, time.Duration(item.DelayMs)*time.Millisecond) {
				return
			}
			// Count <= 0 表示持续推送；IntervalMs 已确保大于 0，不会出现空转死循环
			for sent := 0; item.Count <= 0 || sent < item.Count; sent++ {
				if sent > 0 && !sleepWithContext(connCtx, e.ctx, time.Duration(item.IntervalMs)*time.Millisecond) {
					return
				}
				if err := sendPush(item); err != nil {
					return
				}
			}
		}(outbound)
	}

	for _, outbound := range cr.route.WebSocket.OnConnect {
		if outbound.IntervalMs > 0 {
			continue
		}
		if outbound.DelayMs > 0 && !sleepWithContext(r.Context(), e.ctx, time.Duration(outbound.DelayMs)*time.Millisecond) {
			return
		}
		if err := sendPush(outbound); err != nil {
			return
		}
	}

	replySeq := 0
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
				replySeq++
				rendered, renderErr := tmpl.Render(rule.Send, e.buildTemplateData(r, params, body, text, replySeq))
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

	stopPush()
	e.recordWSLog(project, cr, r, "close", "WebSocket 连接已关闭", 0)
	_ = conn.Close(websocket.StatusNormalClosure, "")
}

func writeWS(ctx context.Context, conn *websocket.Conn, msgType websocket.MessageType, text string) error {
	writeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return conn.Write(writeCtx, msgType, []byte(text))
}
