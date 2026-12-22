package config

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	ProtocolHTTP      = "http"
	ProtocolSSE       = "sse"
	ProtocolWebSocket = "websocket"
)

// Config 是 ProtoMock 的项目配置文件结构，同时用于 YAML 落盘与 JSON 管理 API。
type Config struct {
	Version int          `json:"version" yaml:"version"`
	Server  ServerConfig `json:"server" yaml:"server"`
	Routes  []Route      `json:"routes" yaml:"routes"`
}

type ServerConfig struct {
	Host      string    `json:"host" yaml:"host"`
	MockPort  int       `json:"mock_port" yaml:"mock_port"`
	AdminPort int       `json:"admin_port" yaml:"admin_port"`
	CORS      bool      `json:"cors" yaml:"cors"`
	TLS       TLSConfig `json:"tls" yaml:"tls"`
}

type TLSConfig struct {
	Enabled  bool   `json:"enabled" yaml:"enabled"`
	CertFile string `json:"cert_file,omitempty" yaml:"cert_file,omitempty"`
	KeyFile  string `json:"key_file,omitempty" yaml:"key_file,omitempty"`
}

type Route struct {
	ID        string         `json:"id" yaml:"id"`
	Name      string         `json:"name" yaml:"name"`
	Protocol  string         `json:"protocol" yaml:"protocol"`
	Method    string         `json:"method,omitempty" yaml:"method,omitempty"`
	Path      string         `json:"path" yaml:"path"`
	Match     MatchRule      `json:"match,omitempty" yaml:"match,omitempty"`
	Response  *HTTPResponse  `json:"response,omitempty" yaml:"response,omitempty"`
	SSE       *SSERule       `json:"sse,omitempty" yaml:"sse,omitempty"`
	WebSocket *WebSocketRule `json:"websocket,omitempty" yaml:"websocket,omitempty"`
}

type MatchRule struct {
	Query        map[string]string `json:"query,omitempty" yaml:"query,omitempty"`
	Headers      map[string]string `json:"headers,omitempty" yaml:"headers,omitempty"`
	BodyContains string            `json:"body_contains,omitempty" yaml:"body_contains,omitempty"`
}

type HTTPResponse struct {
	Status  int               `json:"status" yaml:"status"`
	Headers map[string]string `json:"headers,omitempty" yaml:"headers,omitempty"`
	DelayMs int               `json:"delay_ms,omitempty" yaml:"delay_ms,omitempty"`
	Body    string            `json:"body" yaml:"body"`
}

type SSERule struct {
	Events []SSEEvent `json:"events" yaml:"events"`
}

type SSEEvent struct {
	ID         string `json:"id,omitempty" yaml:"id,omitempty"`
	Event      string `json:"event,omitempty" yaml:"event,omitempty"`
	Data       string `json:"data" yaml:"data"`
	IntervalMs int    `json:"interval_ms,omitempty" yaml:"interval_ms,omitempty"`
	Count      int    `json:"count,omitempty" yaml:"count,omitempty"`
}

type WebSocketRule struct {
	OnConnect []WSOutbound `json:"on_connect,omitempty" yaml:"on_connect,omitempty"`
	OnMessage []WSMatcher  `json:"on_message,omitempty" yaml:"on_message,omitempty"`
}

type WSOutbound struct {
	DelayMs int    `json:"delay_ms,omitempty" yaml:"delay_ms,omitempty"`
	Send    string `json:"send" yaml:"send"`
}

type WSMatcher struct {
	Match   string `json:"match" yaml:"match"`
	DelayMs int    `json:"delay_ms,omitempty" yaml:"delay_ms,omitempty"`
	Send    string `json:"send,omitempty" yaml:"send,omitempty"`
	Echo    bool   `json:"echo,omitempty" yaml:"echo,omitempty"`
}

// Sample 返回一份可直接运行的示例配置，覆盖 HTTP、SSE 与 WebSocket。
func Sample() *Config {
	cfg := &Config{
		Version: 1,
		Server: ServerConfig{
			Host:      "127.0.0.1",
			MockPort:  3000,
			AdminPort: 3100,
			CORS:      true,
		},
		Routes: []Route{
			{
				ID:       "hello",
				Name:     "示例：Hello",
				Protocol: ProtocolHTTP,
				Method:   "GET",
				Path:     "/api/hello",
				Response: &HTTPResponse{
					Status: 200,
					Headers: map[string]string{
						"Content-Type": "application/json; charset=utf-8",
					},
					Body: `{"code":0,"message":"hello ProtoMock","time":"{{now "2006-01-02 15:04:05"}}","requestId":"{{uuid}}"}` + "\n",
				},
			},
			{
				ID:       "user-detail",
				Name:     "示例：用户详情（路径参数）",
				Protocol: ProtocolHTTP,
				Method:   "GET",
				Path:     "/api/users/{id}",
				Match: MatchRule{
					Query: map[string]string{"verbose": "1"},
				},
				Response: &HTTPResponse{
					Status: 200,
					Headers: map[string]string{
						"Content-Type": "application/json; charset=utf-8",
					},
					Body: `{"id":"{{path "id"}}","name":"{{randomString 6}}","role":"admin"}` + "\n",
				},
			},
			{
				ID:       "sse-events",
				Name:     "示例：SSE 事件流",
				Protocol: ProtocolSSE,
				Method:   "GET",
				Path:     "/api/events",
				SSE: &SSERule{
					Events: []SSEEvent{
						{
							Event:      "message",
							Data:       `{"seq": {{seq}}, "time": "{{now "15:04:05"}}"}`,
							IntervalMs: 1000,
							Count:      5,
						},
					},
				},
			},
			{
				ID:       "ws-echo",
				Name:     "示例：WebSocket 回显与 ping/pong",
				Protocol: ProtocolWebSocket,
				Path:     "/ws",
				WebSocket: &WebSocketRule{
					OnConnect: []WSOutbound{
						{Send: `{"type":"welcome","message":"connected to ProtoMock"}` + "\n"},
					},
					OnMessage: []WSMatcher{
						{Match: "ping", Send: `{"type":"pong","time":"{{now "15:04:05"}}"}` + "\n"},
						{Match: "*", Echo: true},
					},
				},
			},
		},
	}
	Normalize(cfg)
	return cfg
}

// Normalize 补齐默认值并统一字段格式，保证后续 Validate 与引擎编译面对规范化输入。
func Normalize(cfg *Config) {
	if cfg == nil {
		return
	}
	if cfg.Version == 0 {
		cfg.Version = 1
	}
	if strings.TrimSpace(cfg.Server.Host) == "" {
		cfg.Server.Host = "127.0.0.1"
	}
	cfg.Server.Host = strings.TrimSpace(cfg.Server.Host)
	if cfg.Server.MockPort == 0 {
		cfg.Server.MockPort = 3000
	}
	if cfg.Server.AdminPort == 0 {
		cfg.Server.AdminPort = 3100
	}

	for i := range cfg.Routes {
		route := &cfg.Routes[i]
		route.ID = strings.TrimSpace(route.ID)
		route.Name = strings.TrimSpace(route.Name)
		route.Protocol = strings.ToLower(strings.TrimSpace(route.Protocol))
		if route.Protocol == "" {
			route.Protocol = ProtocolHTTP
		}
		route.Method = strings.ToUpper(strings.TrimSpace(route.Method))
		route.Path = strings.TrimSpace(route.Path)
		if route.ID == "" {
			route.ID = newRouteID()
		}

		switch route.Protocol {
		case ProtocolHTTP:
			if route.Method == "" {
				route.Method = "GET"
			}
			if route.Response == nil {
				route.Response = &HTTPResponse{Status: 200}
			}
			if route.Response.Status == 0 {
				route.Response.Status = 200
			}
		case ProtocolSSE:
			if route.Method == "" {
				route.Method = "GET"
			}
			if route.SSE != nil {
				for j := range route.SSE.Events {
					event := &route.SSE.Events[j]
					if event.Count <= 0 {
						event.Count = 1
					}
					if event.IntervalMs < 0 {
						event.IntervalMs = 0
					}
				}
			}
		case ProtocolWebSocket:
			route.Method = ""
			if route.WebSocket == nil {
				route.WebSocket = &WebSocketRule{}
			}
			if len(route.WebSocket.OnMessage) == 0 {
				// 未配置消息规则时默认原样回显，便于快速验证连通性
				route.WebSocket.OnMessage = []WSMatcher{{Match: "*", Echo: true}}
			}
		}

		if route.Name == "" {
			route.Name = strings.TrimSpace(route.Method + " " + route.Path)
		}
	}
}

var pathParamPattern = regexp.MustCompile(`\{([A-Za-z0-9_]+)\}`)

// Validate 校验规范化后的配置，返回面向用户的中文错误信息。
func Validate(cfg *Config) error {
	if cfg == nil {
		return errors.New("配置不能为空")
	}
	if cfg.Version != 1 {
		return fmt.Errorf("不支持的配置版本: %d（当前仅支持 1）", cfg.Version)
	}
	if cfg.Server.MockPort < 1 || cfg.Server.MockPort > 65535 {
		return fmt.Errorf("server.mock_port 必须在 1-65535 之间: %d", cfg.Server.MockPort)
	}
	if cfg.Server.AdminPort < 1 || cfg.Server.AdminPort > 65535 {
		return fmt.Errorf("server.admin_port 必须在 1-65535 之间: %d", cfg.Server.AdminPort)
	}
	if cfg.Server.MockPort == cfg.Server.AdminPort {
		return errors.New("server.mock_port 与 server.admin_port 不能相同")
	}
	if (cfg.Server.TLS.CertFile == "") != (cfg.Server.TLS.KeyFile == "") {
		return errors.New("server.tls.cert_file 与 server.tls.key_file 必须同时配置")
	}

	seenIDs := make(map[string]struct{}, len(cfg.Routes))
	for i := range cfg.Routes {
		route := &cfg.Routes[i]
		label := fmt.Sprintf("路由 #%d", i+1)
		if route.Name != "" {
			label = fmt.Sprintf("路由 %q", route.Name)
		}
		if route.ID == "" {
			return fmt.Errorf("%s 缺少 id", label)
		}
		if _, ok := seenIDs[route.ID]; ok {
			return fmt.Errorf("路由 id 重复: %s", route.ID)
		}
		seenIDs[route.ID] = struct{}{}
		if route.Path == "" {
			return fmt.Errorf("%s 缺少 path", label)
		}
		if !strings.HasPrefix(route.Path, "/") {
			return fmt.Errorf("%s 的 path 必须以 / 开头: %s", label, route.Path)
		}
		if err := validatePathPattern(route.Path); err != nil {
			return fmt.Errorf("%s: %w", label, err)
		}
		if route.Match.BodyContains != "" && route.Protocol == ProtocolWebSocket {
			return fmt.Errorf("%s: websocket 路由不支持 match.body_contains", label)
		}

		switch route.Protocol {
		case ProtocolHTTP:
			if route.Method == "" {
				return fmt.Errorf("%s 缺少 method", label)
			}
			if route.Response == nil {
				return fmt.Errorf("%s 缺少 response", label)
			}
			if route.Response.Status < 100 || route.Response.Status > 599 {
				return fmt.Errorf("%s 的响应状态码非法: %d", label, route.Response.Status)
			}
			if route.Response.DelayMs < 0 {
				return fmt.Errorf("%s 的 delay_ms 不能为负数", label)
			}
		case ProtocolSSE:
			if route.Method != "GET" {
				return fmt.Errorf("%s 的 SSE 协议仅支持 GET 方法", label)
			}
			if route.SSE == nil || len(route.SSE.Events) == 0 {
				return fmt.Errorf("%s 需要至少配置一个 sse.events 事件", label)
			}
			for j := range route.SSE.Events {
				event := &route.SSE.Events[j]
				if event.Count < 1 {
					return fmt.Errorf("%s 的 sse.events[%d].count 必须大于 0", label, j)
				}
				if event.IntervalMs < 0 {
					return fmt.Errorf("%s 的 sse.events[%d].interval_ms 不能为负数", label, j)
				}
			}
		case ProtocolWebSocket:
			if route.WebSocket == nil {
				return fmt.Errorf("%s 缺少 websocket 配置", label)
			}
			for j := range route.WebSocket.OnConnect {
				if route.WebSocket.OnConnect[j].Send == "" {
					return fmt.Errorf("%s 的 websocket.on_connect[%d].send 不能为空", label, j)
				}
				if route.WebSocket.OnConnect[j].DelayMs < 0 {
					return fmt.Errorf("%s 的 websocket.on_connect[%d].delay_ms 不能为负数", label, j)
				}
			}
			for j := range route.WebSocket.OnMessage {
				rule := &route.WebSocket.OnMessage[j]
				if strings.TrimSpace(rule.Match) == "" {
					return fmt.Errorf("%s 的 websocket.on_message[%d].match 不能为空（使用 * 表示匹配任意消息）", label, j)
				}
				if !rule.Echo && rule.Send == "" {
					return fmt.Errorf("%s 的 websocket.on_message[%d] 需要设置 send 或 echo", label, j)
				}
				if rule.DelayMs < 0 {
					return fmt.Errorf("%s 的 websocket.on_message[%d].delay_ms 不能为负数", label, j)
				}
			}
		default:
			return fmt.Errorf("%s 不支持的协议: %s（可选 http、sse、websocket）", label, route.Protocol)
		}
	}
	return nil
}

func validatePathPattern(path string) error {
	if strings.ContainsAny(pathParamPattern.ReplaceAllString(path, ""), "{}") {
		return errors.New("路径参数格式应为 {name}（仅支持字母、数字、下划线）")
	}
	seen := make(map[string]struct{})
	for _, match := range pathParamPattern.FindAllStringSubmatch(path, -1) {
		name := match[1]
		if _, ok := seen[name]; ok {
			return fmt.Errorf("路径参数重复: {%s}", name)
		}
		seen[name] = struct{}{}
	}
	return nil
}

// Load 从 YAML 文件读取配置，自动补齐默认值并校验。
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	cfg := &Config{}
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("解析 YAML 失败: %w", err)
	}
	Normalize(cfg)
	if err := Validate(cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

// Save 将配置写为 2 空格缩进的 YAML 文件，自动创建父目录。
func Save(path string, cfg *Config) error {
	if cfg == nil {
		return errors.New("配置不能为空")
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(cfg); err != nil {
		return err
	}
	if err := enc.Close(); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

func newRouteID() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "route-new"
	}
	return "route-" + hex.EncodeToString(b[:])
}
