package config

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	ProtocolHTTP      = "http"
	ProtocolSSE       = "sse"
	ProtocolWebSocket = "websocket"
	ProtocolMQTT      = "mqtt"
	ProtocolS7        = "s7"

	CurrentVersion = 2

	defaultHost      = "127.0.0.1"
	defaultMockPort  = 3000
	defaultAdminPort = 3100

	// DefaultLogLimit 是请求日志默认保留条数，可在配置 log_limit 中调整。
	DefaultLogLimit = 500
	maxLogLimit     = 10000
)

// Config 是 ProtoMock 的项目制配置文件结构（version 2），同时用于 YAML 落盘与 JSON 管理 API。
// 管理台全局只有一套监听配置，每个项目拥有独立的模拟监听地址、端口、TLS 与路由集合。
type Config struct {
	Version  int         `json:"version" yaml:"version"`
	Admin    AdminConfig `json:"admin" yaml:"admin"`
	LogLimit int         `json:"log_limit,omitempty" yaml:"log_limit,omitempty"`
	Projects []Project   `json:"projects" yaml:"projects"`
}

type AdminConfig struct {
	Host      string `json:"host" yaml:"host"`
	AdminPort int    `json:"admin_port" yaml:"admin_port"`
}

type Project struct {
	ID       string      `json:"id" yaml:"id"`
	Name     string      `json:"name" yaml:"name"`
	Host     string      `json:"host" yaml:"host"`
	MockPort int         `json:"mock_port" yaml:"mock_port"`
	CORS     bool        `json:"cors" yaml:"cors"`
	TLS      TLSConfig   `json:"tls" yaml:"tls"`
	MQTT     *MQTTConfig `json:"mqtt,omitempty" yaml:"mqtt,omitempty"`
	S7       *S7Config   `json:"s7,omitempty" yaml:"s7,omitempty"`
	Routes   []Route     `json:"routes" yaml:"routes"`
}

type TLSConfig struct {
	Enabled  bool   `json:"enabled" yaml:"enabled"`
	CertFile string `json:"cert_file,omitempty" yaml:"cert_file,omitempty"`
	KeyFile  string `json:"key_file,omitempty" yaml:"key_file,omitempty"`
}

type Route struct {
	ID       string        `json:"id" yaml:"id"`
	Name     string        `json:"name" yaml:"name"`
	Protocol string        `json:"protocol" yaml:"protocol"`
	Method   string        `json:"method,omitempty" yaml:"method,omitempty"`
	Path     string        `json:"path" yaml:"path"`
	Disabled bool          `json:"disabled,omitempty" yaml:"disabled,omitempty"`
	Match    MatchRule     `json:"match,omitempty" yaml:"match,omitempty"`
	Proxy    string        `json:"proxy,omitempty" yaml:"proxy,omitempty"`
	Response *HTTPResponse `json:"response,omitempty" yaml:"response,omitempty"`
	// Responses 非空时按请求次数依次返回不同响应，Count 为每项返回次数（默认 1，全部用完后重复最后一项）。
	Responses []HTTPResponse `json:"responses,omitempty" yaml:"responses,omitempty"`
	SSE       *SSERule       `json:"sse,omitempty" yaml:"sse,omitempty"`
	WebSocket *WebSocketRule `json:"websocket,omitempty" yaml:"websocket,omitempty"`
}

type MatchRule struct {
	Query        map[string]string `json:"query,omitempty" yaml:"query,omitempty"`
	Headers      map[string]string `json:"headers,omitempty" yaml:"headers,omitempty"`
	JSON         map[string]string `json:"json,omitempty" yaml:"json,omitempty"`
	BodyContains string            `json:"body_contains,omitempty" yaml:"body_contains,omitempty"`
	PathRegex    string            `json:"path_regex,omitempty" yaml:"path_regex,omitempty"`
}

type HTTPResponse struct {
	Status   int               `json:"status" yaml:"status"`
	Headers  map[string]string `json:"headers,omitempty" yaml:"headers,omitempty"`
	DelayMs  int               `json:"delay_ms,omitempty" yaml:"delay_ms,omitempty"`
	Body     string            `json:"body" yaml:"body"`
	BodyFile string            `json:"body_file,omitempty" yaml:"body_file,omitempty"`
	// Drop 为 true 时在延迟后直接断开连接，用于模拟超时或网络异常；Count 仅用于 responses 列表。
	Drop  bool `json:"drop,omitempty" yaml:"drop,omitempty"`
	Count int  `json:"count,omitempty" yaml:"count,omitempty"`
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
	// OnMessage 为 nil 时默认回显；显式空数组表示不回复客户端消息，因此不加 omitempty 以保证保存后语义不变。
	OnMessage []WSMatcher `json:"on_message" yaml:"on_message"`
}

// WSOutbound 描述服务端主动推送：IntervalMs 为 0 时按 DelayMs 延迟发送一次；
// IntervalMs 大于 0 时按周期推送，Count 为 0 表示不限次数直到连接断开。
type WSOutbound struct {
	DelayMs    int    `json:"delay_ms,omitempty" yaml:"delay_ms,omitempty"`
	IntervalMs int    `json:"interval_ms,omitempty" yaml:"interval_ms,omitempty"`
	Count      int    `json:"count,omitempty" yaml:"count,omitempty"`
	Send       string `json:"send" yaml:"send"`
}

type WSMatcher struct {
	Match      string            `json:"match" yaml:"match"`
	MatchRegex string            `json:"match_regex,omitempty" yaml:"match_regex,omitempty"`
	MatchJSON  map[string]string `json:"match_json,omitempty" yaml:"match_json,omitempty"`
	DelayMs    int               `json:"delay_ms,omitempty" yaml:"delay_ms,omitempty"`
	Send       string            `json:"send,omitempty" yaml:"send,omitempty"`
	Echo       bool              `json:"echo,omitempty" yaml:"echo,omitempty"`
}

// Normalize 补齐默认值并统一字段格式，保证后续 Validate 与引擎编译面对规范化输入。
func Normalize(cfg *Config) {
	if cfg == nil {
		return
	}
	if cfg.Version == 0 {
		cfg.Version = CurrentVersion
	}
	cfg.Admin.Host = strings.TrimSpace(cfg.Admin.Host)
	if cfg.Admin.Host == "" {
		cfg.Admin.Host = defaultHost
	}
	if cfg.Admin.AdminPort == 0 {
		cfg.Admin.AdminPort = defaultAdminPort
	}
	if cfg.LogLimit <= 0 {
		cfg.LogLimit = DefaultLogLimit
	}

	for i := range cfg.Projects {
		project := &cfg.Projects[i]
		project.ID = strings.TrimSpace(project.ID)
		project.Name = strings.TrimSpace(project.Name)
		project.Host = strings.TrimSpace(project.Host)
		if project.Host == "" {
			project.Host = defaultHost
		}
		if project.MockPort == 0 {
			project.MockPort = defaultMockPort
		}
		if project.ID == "" {
			project.ID = newID("project")
		}
		if project.Name == "" {
			project.Name = "未命名项目"
		}
		normalizeMQTT(project)
		normalizeS7(project)
		for j := range project.Routes {
			normalizeRoute(&project.Routes[j])
		}
	}
}

func normalizeRoute(route *Route) {
	route.ID = strings.TrimSpace(route.ID)
	route.Name = strings.TrimSpace(route.Name)
	route.Protocol = strings.ToLower(strings.TrimSpace(route.Protocol))
	if route.Protocol == "" {
		route.Protocol = ProtocolHTTP
	}
	route.Method = strings.ToUpper(strings.TrimSpace(route.Method))
	route.Path = strings.TrimSpace(route.Path)
	route.Proxy = strings.TrimSpace(route.Proxy)
	route.Match.PathRegex = strings.TrimSpace(route.Match.PathRegex)
	if route.ID == "" {
		route.ID = newID("route")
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
		route.Response.BodyFile = strings.TrimSpace(route.Response.BodyFile)
		for i := range route.Responses {
			item := &route.Responses[i]
			if item.Status == 0 {
				item.Status = 200
			}
			if item.Count <= 0 {
				item.Count = 1
			}
			item.BodyFile = strings.TrimSpace(item.BodyFile)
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
		if route.WebSocket.OnMessage == nil {
			// 未配置消息规则（nil）时默认原样回显；显式空数组 [] 表示不回复客户端消息
			route.WebSocket.OnMessage = []WSMatcher{{Match: "*", Echo: true}}
		}
		for i := range route.WebSocket.OnMessage {
			route.WebSocket.OnMessage[i].MatchRegex = strings.TrimSpace(route.WebSocket.OnMessage[i].MatchRegex)
		}
	}

	if route.Name == "" {
		route.Name = strings.TrimSpace(route.Method + " " + route.Path)
	}
}

// legacyConfig 是 version 1 的扁平配置结构，用于自动迁移旧配置文件。
type legacyConfig struct {
	Version int          `yaml:"version"`
	Server  legacyServer `yaml:"server"`
	Routes  []Route      `yaml:"routes"`
}

type legacyServer struct {
	Host      string    `yaml:"host"`
	MockPort  int       `yaml:"mock_port"`
	AdminPort int       `yaml:"admin_port"`
	CORS      bool      `yaml:"cors"`
	TLS       TLSConfig `yaml:"tls"`
}

// Parse 解析 YAML 配置字节，并将旧版 version 1 配置自动迁移为项目制 version 2。
func Parse(data []byte) (*Config, error) {
	var probe struct {
		Version  int           `yaml:"version"`
		Admin    *AdminConfig  `yaml:"admin"`
		Projects []Project     `yaml:"projects"`
		Server   *legacyServer `yaml:"server"`
		Routes   []Route       `yaml:"routes"`
	}
	if err := yaml.Unmarshal(data, &probe); err != nil {
		return nil, fmt.Errorf("解析 YAML 失败: %w", err)
	}

	// 旧版配置没有 projects，使用顶层 server/routes
	if probe.Version <= 1 && len(probe.Projects) == 0 && (probe.Server != nil || len(probe.Routes) > 0) {
		legacy := legacyConfig{
			Version: probe.Version,
			Routes:  probe.Routes,
		}
		if probe.Server != nil {
			legacy.Server = *probe.Server
		}
		return migrateLegacy(&legacy), nil
	}

	cfg := &Config{
		Version:  probe.Version,
		Projects: probe.Projects,
	}
	if probe.Admin != nil {
		cfg.Admin = *probe.Admin
	}
	return cfg, nil
}

func migrateLegacy(legacy *legacyConfig) *Config {
	return &Config{
		Version: CurrentVersion,
		Admin: AdminConfig{
			Host:      legacy.Server.Host,
			AdminPort: legacy.Server.AdminPort,
		},
		Projects: []Project{
			{
				ID:       "default",
				Name:     "默认项目",
				Host:     legacy.Server.Host,
				MockPort: legacy.Server.MockPort,
				CORS:     legacy.Server.CORS,
				TLS:      legacy.Server.TLS,
				Routes:   legacy.Routes,
			},
		},
	}
}

// Load 从 YAML 文件读取配置，自动迁移旧版格式、补齐默认值并校验。
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	cfg, err := Parse(data)
	if err != nil {
		return nil, err
	}
	Normalize(cfg)
	if err := Validate(cfg); err != nil {
		return nil, err
	}
	if err := validateS7MemoryFiles(cfg, filepath.Dir(path)); err != nil {
		return nil, err
	}
	return cfg, nil
}

// Marshal 将配置编码为 2 空格缩进的 YAML 文本。
func Marshal(cfg *Config) ([]byte, error) {
	if cfg == nil {
		return nil, errors.New("配置不能为空")
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(cfg); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Save 将配置写为 YAML 文件，自动创建父目录。
func Save(path string, cfg *Config) error {
	data, err := Marshal(cfg)
	if err != nil {
		return err
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return os.WriteFile(path, data, 0o644)
}

func newID(prefix string) string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return prefix + "-new"
	}
	return prefix + "-" + hex.EncodeToString(b[:])
}
