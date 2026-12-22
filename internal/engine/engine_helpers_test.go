package engine

import (
	"context"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/515xmmxl/ProtoMock/internal/config"
)

func freePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("获取空闲端口失败: %v", err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}

func testRoutes() []config.Route {
	return []config.Route{
		{
			ID:       "hello",
			Name:     "hello",
			Protocol: config.ProtocolHTTP,
			Method:   "GET",
			Path:     "/api/hello",
			Response: &config.HTTPResponse{
				Status: 200,
				Headers: map[string]string{
					"Content-Type": "application/json; charset=utf-8",
					"X-Token":      `{{header "X-Token"}}`,
				},
				Body: `{"msg":"hi","token":"{{header "X-Token"}}"}`,
			},
		},
		{
			ID:       "user",
			Name:     "user",
			Protocol: config.ProtocolHTTP,
			Method:   "GET",
			Path:     "/api/users/{id}",
			Match: config.MatchRule{
				Query: map[string]string{"verbose": "1"},
			},
			Response: &config.HTTPResponse{
				Status:  201,
				DelayMs: 1,
				Body:    `{"id":"{{path "id"}}","v":"{{query "verbose"}}"}`,
			},
		},
		{
			ID:       "create",
			Name:     "create",
			Protocol: config.ProtocolHTTP,
			Method:   "POST",
			Path:     "/api/users",
			Match: config.MatchRule{
				Headers:      map[string]string{"X-Mode": "admin"},
				BodyContains: `"name"`,
			},
			Response: &config.HTTPResponse{Status: 200, Body: `{"created":true}`},
		},
		{
			ID:       "sse",
			Name:     "sse",
			Protocol: config.ProtocolSSE,
			Method:   "GET",
			Path:     "/api/events",
			SSE: &config.SSERule{
				Events: []config.SSEEvent{
					{Event: "tick", Data: `{"seq":{{seq}}}`, IntervalMs: 10, Count: 3},
				},
			},
		},
		{
			ID:       "ws",
			Name:     "ws",
			Protocol: config.ProtocolWebSocket,
			Path:     "/ws",
			WebSocket: &config.WebSocketRule{
				OnConnect: []config.WSOutbound{{Send: `{"type":"welcome"}`}},
				OnMessage: []config.WSMatcher{
					{Match: "ping", Send: `{"type":"pong","echo":"{{message}}"}`},
					{Match: "*", Echo: true},
				},
			},
		},
	}
}

func startTestEngine(t *testing.T, routes []config.Route, mutate func(cfg *config.Config)) *Engine {
	t.Helper()
	mockPort := freePort(t)
	adminPort := freePort(t)
	for adminPort == mockPort {
		adminPort = freePort(t)
	}
	cfg := &config.Config{
		Version: config.CurrentVersion,
		Admin: config.AdminConfig{
			Host:      "127.0.0.1",
			AdminPort: adminPort,
		},
		Projects: []config.Project{
			{
				ID:       "test",
				Name:     "测试项目",
				Host:     "127.0.0.1",
				MockPort: mockPort,
				CORS:     true,
				Routes:   routes,
			},
		},
	}
	if mutate != nil {
		mutate(cfg)
	}
	eng, err := New(filepath.Join(t.TempDir(), "protomock.yaml"), cfg, "test")
	if err != nil {
		t.Fatalf("创建引擎失败: %v", err)
	}
	if err := eng.Start(); err != nil {
		t.Fatalf("启动引擎失败: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := eng.Stop(ctx); err != nil {
			t.Logf("停止引擎: %v", err)
		}
	})
	return eng
}

func waitForLog(t *testing.T, eng *Engine, predicate func(LogEntry) bool) LogEntry {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		for _, entry := range eng.Logs().List() {
			if predicate(entry) {
				return entry
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("等待日志超时，当前日志数量: %d", len(eng.Logs().List()))
		}
		time.Sleep(10 * time.Millisecond)
	}
}
