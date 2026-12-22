package engine

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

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
		Version: 1,
		Server: config.ServerConfig{
			Host:      "127.0.0.1",
			MockPort:  mockPort,
			AdminPort: adminPort,
			CORS:      true,
		},
		Routes: routes,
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

func TestHTTPRouteAndTemplate(t *testing.T) {
	eng := startTestEngine(t, testRoutes(), nil)
	req, _ := http.NewRequest(http.MethodGet, eng.MockURL()+"/api/hello", nil)
	req.Header.Set("X-Token", "secret")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		t.Fatalf("状态码 = %d，期望 200", resp.StatusCode)
	}
	if got := resp.Header.Get("X-Token"); got != "secret" {
		t.Fatalf("响应头 X-Token = %q", got)
	}
	if !strings.Contains(string(body), `"token":"secret"`) {
		t.Fatalf("响应体未渲染请求头模板: %s", body)
	}
}

func TestHTTPPathMatchAndNotFound(t *testing.T) {
	eng := startTestEngine(t, testRoutes(), nil)

	resp, err := http.Get(eng.MockURL() + "/api/users/42?verbose=1")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 201 {
		t.Fatalf("状态码 = %d，期望 201", resp.StatusCode)
	}
	if !strings.Contains(string(body), `"id":"42"`) || !strings.Contains(string(body), `"v":"1"`) {
		t.Fatalf("路径/查询参数未正确渲染: %s", body)
	}

	// 缺少匹配的查询参数时不应命中，且不会误中其他路由
	resp, err = http.Get(eng.MockURL() + "/api/users/42")
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 404 || !strings.Contains(string(body), "未匹配到模拟路由") {
		t.Fatalf("期望 404，实际 %d: %s", resp.StatusCode, body)
	}

	// 请求头与请求体包含匹配
	req, _ := http.NewRequest(http.MethodPost, eng.MockURL()+"/api/users", strings.NewReader(`{"name":"demo"}`))
	req.Header.Set("X-Mode", "admin")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), `"created":true`) {
		t.Fatalf("POST 匹配失败: %d %s", resp.StatusCode, body)
	}

	req, _ = http.NewRequest(http.MethodPost, eng.MockURL()+"/api/users", strings.NewReader(`{"name":"demo"}`))
	req.Header.Set("X-Mode", "guest")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 404 {
		t.Fatalf("请求头不匹配时应返回 404，实际 %d", resp.StatusCode)
	}
}

func TestCORSPreflight(t *testing.T) {
	eng := startTestEngine(t, testRoutes(), nil)
	req, _ := http.NewRequest(http.MethodOptions, eng.MockURL()+"/api/hello", nil)
	req.Header.Set("Origin", "http://localhost:5173")
	req.Header.Set("Access-Control-Request-Method", "POST")
	req.Header.Set("Access-Control-Request-Headers", "Content-Type, Authorization")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("预检状态码 = %d，期望 204", resp.StatusCode)
	}
	if resp.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("缺少 CORS 允许来源头")
	}
	if !strings.Contains(resp.Header.Get("Access-Control-Allow-Headers"), "Authorization") {
		t.Fatalf("应回显请求头列表: %q", resp.Header.Get("Access-Control-Allow-Headers"))
	}
}

func TestSSEStreamAndLogs(t *testing.T) {
	eng := startTestEngine(t, testRoutes(), nil)
	resp, err := http.Get(eng.MockURL() + "/api/events")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("SSE 响应头或状态码异常: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	text := string(body)
	for _, want := range []string{
		"event: tick",
		`data: {"seq":1}`,
		`data: {"seq":2}`,
		`data: {"seq":3}`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("SSE 响应缺少 %q:\n%s", want, text)
		}
	}
	entry := waitForLog(t, eng, func(e LogEntry) bool {
		return e.Protocol == config.ProtocolSSE && e.Path == "/api/events" && e.Matched
	})
	if entry.Status != 200 || !strings.Contains(entry.ResponseBody, "3 条") {
		t.Fatalf("SSE 日志内容异常: %+v", entry)
	}
}

func TestWebSocketInteractionAndLogs(t *testing.T) {
	eng := startTestEngine(t, testRoutes(), nil)
	wsURL := strings.Replace(eng.MockURL(), "http://", "ws://", 1) + "/ws"
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("WebSocket 连接失败: %v", err)
	}
	defer conn.CloseNow()

	_, welcome, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("读取欢迎消息失败: %v", err)
	}
	if !strings.Contains(string(welcome), `"type":"welcome"`) {
		t.Fatalf("欢迎消息内容异常: %s", welcome)
	}

	if err := conn.Write(ctx, websocket.MessageText, []byte("ping")); err != nil {
		t.Fatal(err)
	}
	_, pong, err := conn.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(pong), `"type":"pong"`) || !strings.Contains(string(pong), `"echo":"ping"`) {
		t.Fatalf("pong 消息内容异常: %s", pong)
	}

	if err := conn.Write(ctx, websocket.MessageText, []byte("hello")); err != nil {
		t.Fatal(err)
	}
	_, echo, err := conn.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if string(echo) != "hello" {
		t.Fatalf("回显消息 = %q，期望 hello", echo)
	}
	_ = conn.Close(websocket.StatusNormalClosure, "")

	waitForLog(t, eng, func(e LogEntry) bool {
		return e.Protocol == config.ProtocolWebSocket && e.Event == "send" && strings.Contains(e.Message, `"type":"pong"`)
	})
	waitForLog(t, eng, func(e LogEntry) bool {
		return e.Protocol == config.ProtocolWebSocket && e.Event == "receive" && e.Message == "ping"
	})
}

func TestAdminConfigUpdatePersistsAndHotReloads(t *testing.T) {
	eng := startTestEngine(t, testRoutes(), nil)

	resp, err := http.Get(eng.AdminURL() + "/api/config")
	if err != nil {
		t.Fatal(err)
	}
	var cfg config.Config
	if err := json.NewDecoder(resp.Body).Decode(&cfg); err != nil {
		t.Fatalf("解析配置失败: %v", err)
	}
	resp.Body.Close()

	cfg.Routes = append(cfg.Routes, config.Route{
		ID:       "new-route",
		Name:     "new",
		Protocol: config.ProtocolHTTP,
		Method:   "GET",
		Path:     "/api/new",
		Response: &config.HTTPResponse{Status: 200, Body: "ok-new"},
	})
	payload, _ := json.Marshal(cfg)
	req, _ := http.NewRequest(http.MethodPut, eng.AdminURL()+"/api/config", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var putResult struct {
		Config   config.Config `json:"config"`
		Warnings []string      `json:"warnings"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&putResult); err != nil {
		t.Fatalf("解析保存结果失败: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || len(putResult.Warnings) != 0 {
		t.Fatalf("保存配置失败: %d warnings=%v", resp.StatusCode, putResult.Warnings)
	}

	// 热生效：无需重启即可访问新路由
	mockResp, err := http.Get(eng.MockURL() + "/api/new")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(mockResp.Body)
	mockResp.Body.Close()
	if mockResp.StatusCode != 200 || string(body) != "ok-new" {
		t.Fatalf("新路由未生效: %d %s", mockResp.StatusCode, body)
	}

	// 持久化：配置文件应写入新路由
	saved, err := config.Load(eng.ConfigPath())
	if err != nil {
		t.Fatalf("重新加载配置文件失败: %v", err)
	}
	found := false
	for _, route := range saved.Routes {
		if route.ID == "new-route" {
			found = true
		}
	}
	if !found {
		t.Fatalf("配置文件未保存新路由")
	}

	// 非法配置被拒绝，且不影响现有运行状态
	cfg.Routes[0].Protocol = "bad"
	payload, _ = json.Marshal(cfg)
	req, _ = http.NewRequest(http.MethodPut, eng.AdminURL()+"/api/config", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("非法配置应返回 400，实际 %d", resp.StatusCode)
	}
	mockResp, err = http.Get(eng.MockURL() + "/api/new")
	if err != nil {
		t.Fatal(err)
	}
	mockResp.Body.Close()
	if mockResp.StatusCode != 200 {
		t.Fatalf("非法配置保存失败后不应破坏现有路由")
	}
}

func TestAdminRejectsCrossOriginRequests(t *testing.T) {
	eng := startTestEngine(t, testRoutes(), nil)
	req, _ := http.NewRequest(http.MethodGet, eng.AdminURL()+"/api/config", nil)
	req.Header.Set("Origin", "https://evil.example.com")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("跨站来源应被拒绝，实际 %d", resp.StatusCode)
	}
}

func TestAdminLogStream(t *testing.T) {
	eng := startTestEngine(t, testRoutes(), nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, eng.AdminURL()+"/api/logs/stream", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("日志流响应异常: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}

	go func() {
		resp, err := http.Get(eng.MockURL() + "/api/hello")
		if err == nil {
			resp.Body.Close()
		}
	}()

	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "data: ") && strings.Contains(line, "/api/hello") {
			return
		}
	}
	t.Fatalf("未收到实时日志流: %v", scanner.Err())
}

func TestSelfSignedHTTPS(t *testing.T) {
	eng := startTestEngine(t, testRoutes(), func(cfg *config.Config) {
		cfg.Server.TLS.Enabled = true
	})
	if !strings.HasPrefix(eng.MockURL(), "https://") {
		t.Fatalf("启用 TLS 后模拟地址应为 https: %s", eng.MockURL())
	}
	client := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
	}
	resp, err := client.Get(eng.MockURL() + "/api/hello")
	if err != nil {
		t.Fatalf("HTTPS 请求失败: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("HTTPS 状态码 = %d", resp.StatusCode)
	}
}

func TestBindWarnings(t *testing.T) {
	oldServer := config.ServerConfig{Host: "127.0.0.1", MockPort: 3000, AdminPort: 3100}
	same := oldServer
	if warnings := bindWarnings(oldServer, same); len(warnings) != 0 {
		t.Fatalf("未变更不应产生警告: %v", warnings)
	}
	changed := oldServer
	changed.MockPort = 4000
	warnings := bindWarnings(oldServer, changed)
	if len(warnings) != 1 || !strings.Contains(warnings[0], "模拟服务") {
		t.Fatalf("端口变更警告异常: %v", warnings)
	}
	changedTLS := oldServer
	changedTLS.TLS.Enabled = true
	if warnings := bindWarnings(oldServer, changedTLS); len(warnings) != 1 || !strings.Contains(warnings[0], "TLS") {
		t.Fatalf("TLS 变更警告异常: %v", warnings)
	}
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
