package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSampleValid(t *testing.T) {
	cfg := Sample()
	if err := Validate(cfg); err != nil {
		t.Fatalf("示例配置应通过校验: %v", err)
	}
	if len(cfg.Projects) != 1 {
		t.Fatalf("示例项目数量 = %d，期望 1", len(cfg.Projects))
	}
	project := cfg.Projects[0]
	if len(project.Routes) != 5 {
		t.Fatalf("示例路由数量 = %d，期望 5", len(project.Routes))
	}
	for _, protocol := range []string{ProtocolHTTP, ProtocolSSE, ProtocolWebSocket} {
		found := false
		for _, route := range project.Routes {
			if route.Protocol == protocol {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("示例配置缺少协议 %s", protocol)
		}
	}
}

func TestNormalizeDefaults(t *testing.T) {
	cfg := &Config{
		Projects: []Project{
			{
				Routes: []Route{
					{Path: "/api/ping"},
					{Protocol: "websocket", Path: "/ws"},
				},
			},
		},
	}
	Normalize(cfg)
	if cfg.Version != CurrentVersion {
		t.Fatalf("版本 = %d，期望 %d", cfg.Version, CurrentVersion)
	}
	if cfg.Admin.Host != "127.0.0.1" || cfg.Admin.AdminPort != 3100 {
		t.Fatalf("管理台默认值不正确: %+v", cfg.Admin)
	}
	project := cfg.Projects[0]
	if project.ID == "" || project.Name == "" {
		t.Fatalf("项目应生成默认 ID 与名称: %+v", project)
	}
	if project.Host != "127.0.0.1" || project.MockPort != 3000 {
		t.Fatalf("项目默认监听值不正确: %+v", project)
	}
	if project.Routes[0].Protocol != ProtocolHTTP || project.Routes[0].Method != "GET" {
		t.Fatalf("HTTP 路由默认值不正确: %+v", project.Routes[0])
	}
	if project.Routes[0].Response == nil || project.Routes[0].Response.Status != 200 {
		t.Fatalf("HTTP 响应默认值不正确: %+v", project.Routes[0].Response)
	}
	if project.Routes[0].ID == "" || project.Routes[0].Name == "" {
		t.Fatalf("路由应生成默认 ID 与名称: %+v", project.Routes[0])
	}
	ws := project.Routes[1]
	if ws.WebSocket == nil || len(ws.WebSocket.OnMessage) != 1 || !ws.WebSocket.OnMessage[0].Echo {
		t.Fatalf("WebSocket 路由默认应配置回显规则: %+v", ws.WebSocket)
	}
	if err := Validate(cfg); err != nil {
		t.Fatalf("规范化后的配置应通过校验: %v", err)
	}
}

func TestValidateErrors(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(cfg *Config)
		want   string
	}{
		{
			name:   "协议不支持",
			mutate: func(cfg *Config) { cfg.Projects[0].Routes[0].Protocol = "grpc" },
			want:   "不支持的协议",
		},
		{
			name:   "路径缺少斜杠",
			mutate: func(cfg *Config) { cfg.Projects[0].Routes[0].Path = "api/hello" },
			want:   "必须以 / 开头",
		},
		{
			name:   "路径参数格式错误",
			mutate: func(cfg *Config) { cfg.Projects[0].Routes[0].Path = "/api/{id" },
			want:   "路径参数格式",
		},
		{
			name:   "路径参数重复",
			mutate: func(cfg *Config) { cfg.Projects[0].Routes[0].Path = "/api/{id}/items/{id}" },
			want:   "路径参数重复",
		},
		{
			name:   "路由 ID 重复",
			mutate: func(cfg *Config) { cfg.Projects[0].Routes[1].ID = cfg.Projects[0].Routes[0].ID },
			want:   "路由 id 重复",
		},
		{
			name:   "管理台与项目端口冲突",
			mutate: func(cfg *Config) { cfg.Admin.AdminPort = cfg.Projects[0].MockPort },
			want:   "冲突",
		},
		{
			name: "项目之间端口冲突",
			mutate: func(cfg *Config) {
				cfg.Projects = append(cfg.Projects, Project{
					ID:       "second",
					Name:     "项目二",
					Host:     cfg.Projects[0].Host,
					MockPort: cfg.Projects[0].MockPort,
				})
			},
			want: "冲突",
		},
		{
			name:   "端口越界",
			mutate: func(cfg *Config) { cfg.Projects[0].MockPort = 70000 },
			want:   "1-65535",
		},
		{
			name:   "状态码非法",
			mutate: func(cfg *Config) { cfg.Projects[0].Routes[0].Response.Status = 99 },
			want:   "响应状态码非法",
		},
		{
			name:   "SSE 非 GET",
			mutate: func(cfg *Config) { cfg.Projects[0].Routes[3].Method = "POST" },
			want:   "SSE 协议仅支持 GET",
		},
		{
			name:   "SSE 缺少事件",
			mutate: func(cfg *Config) { cfg.Projects[0].Routes[3].SSE = &SSERule{} },
			want:   "至少配置一个 sse.events",
		},
		{
			name: "WebSocket 匹配规则缺少行为",
			mutate: func(cfg *Config) {
				cfg.Projects[0].Routes[4].WebSocket.OnMessage = []WSMatcher{{Match: "ping"}}
			},
			want: "需要设置 send 或 echo",
		},
		{
			name:   "TLS 证书配置不完整",
			mutate: func(cfg *Config) { cfg.Projects[0].TLS.CertFile = "cert.pem" },
			want:   "必须同时配置",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Sample()
			tc.mutate(cfg)
			err := Validate(cfg)
			if err == nil {
				t.Fatalf("期望校验失败")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("错误信息 = %q，期望包含 %q", err.Error(), tc.want)
			}
		})
	}
}

func TestSaveAndLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "protomock.yaml")
	cfg := Sample()
	cfg.Projects[0].Routes[0].Disabled = true
	if err := Save(path, cfg); err != nil {
		t.Fatalf("保存配置失败: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取配置失败: %v", err)
	}
	if !strings.Contains(string(data), "mock_port: 3000") {
		t.Fatalf("YAML 应使用 snake_case 字段: %s", string(data))
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("加载配置失败: %v", err)
	}
	if len(loaded.Projects) != 1 || len(loaded.Projects[0].Routes) != len(cfg.Projects[0].Routes) {
		t.Fatalf("项目或路由数量不一致: %+v", loaded.Projects)
	}
	if loaded.Projects[0].Routes[1].Response.Body != cfg.Projects[0].Routes[1].Response.Body {
		t.Fatalf("响应体模板未保持一致")
	}
	if !loaded.Projects[0].Routes[0].Disabled {
		t.Fatalf("路由停用标记未保持一致")
	}
	if loaded.Projects[0].TLS != cfg.Projects[0].TLS {
		t.Fatalf("TLS 配置不一致")
	}
}

func TestLoadLegacyConfigMigrates(t *testing.T) {
	legacy := `version: 1
server:
  host: 127.0.0.1
  mock_port: 4100
  admin_port: 4200
  cors: true
routes:
  - id: hello
    name: hello
    protocol: http
    method: GET
    path: /api/hello
    response:
      status: 200
      body: ok
`
	path := filepath.Join(t.TempDir(), "legacy.yaml")
	if err := os.WriteFile(path, []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("旧版配置应自动迁移并通过校验: %v", err)
	}
	if cfg.Version != CurrentVersion {
		t.Fatalf("迁移后版本 = %d，期望 %d", cfg.Version, CurrentVersion)
	}
	if cfg.Admin.Host != "127.0.0.1" || cfg.Admin.AdminPort != 4200 {
		t.Fatalf("迁移后管理台配置不正确: %+v", cfg.Admin)
	}
	if len(cfg.Projects) != 1 {
		t.Fatalf("迁移后项目数量 = %d，期望 1", len(cfg.Projects))
	}
	project := cfg.Projects[0]
	if project.ID != "default" || project.MockPort != 4100 || !project.CORS || len(project.Routes) != 1 {
		t.Fatalf("迁移后项目配置不正确: %+v", project)
	}
}

func TestExampleFileValid(t *testing.T) {
	cfg, err := Load(filepath.Join("..", "..", "examples", "protomock.yaml"))
	if err != nil {
		t.Fatalf("示例配置文件应能正常加载: %v", err)
	}
	if len(cfg.Projects) == 0 || len(cfg.Projects[0].Routes) < 5 {
		t.Fatalf("示例配置文件项目与路由数量不正确: %+v", cfg.Projects)
	}
}

func TestLoadInvalidYAML(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.yaml")
	if err := os.WriteFile(path, []byte("routes: [unterminated"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatalf("非法 YAML 应返回错误")
	}
}
