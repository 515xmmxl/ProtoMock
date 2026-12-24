package config

import (
	"os"
	"path/filepath"
)

// 示例用户数据文件内容，随示例配置一起生成，供 lookup 模板函数查询。
const sampleUsersJSON = `[
  {"id":1,"name":"张三","role":"admin","email":"zhangsan@example.com"},
  {"id":2,"name":"李四","role":"member","email":"lisi@example.com"},
  {"id":3,"name":"王五","role":"guest","email":"wangwu@example.com"}
]
`

// WriteSampleFixtures 在配置文件所在目录生成示例数据文件 fixtures/users.json。
func WriteSampleFixtures(configPath string) error {
	if configPath == "" {
		return nil
	}
	fixturesDir := filepath.Join(filepath.Dir(configPath), "fixtures")
	if err := os.MkdirAll(fixturesDir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(fixturesDir, "users.json"), []byte(sampleUsersJSON), 0o644)
}

// Sample 返回一份可直接运行的示例配置：默认演示项目内含 HTTP、POST、SSE 与 WebSocket 五条示例路由。
func Sample() *Config {
	cfg := &Config{
		Version: CurrentVersion,
		Admin: AdminConfig{
			Host:      "127.0.0.1",
			AdminPort: 3100,
		},
		Projects: []Project{
			{
				ID:       "demo",
				Name:     "演示项目",
				Host:     "127.0.0.1",
				MockPort: 3000,
				CORS:     true,
				MQTT: &MQTTConfig{
					Enabled: false,
					Port:    1883,
					OnConnect: []MQTTPushRule{
						{
							Topic:      "device/demo/status",
							IntervalMs: 1000,
							Count:      0,
							Payload:    `{"seq":{{seq}},"time":"{{now "15:04:05"}}"}`,
						},
					},
					OnSubscribe: []MQTTSubscribeRule{
						{
							Match:      "device/+/telemetry",
							Topic:      "{{topic}}",
							IntervalMs: 1000,
							Count:      0,
							Payload:    `{"seq":{{seq}},"value":{{randomInt 1 100}}}`,
						},
					},
					OnPublish: []MQTTPublishRule{
						{
							Match:   "device/+/cmd",
							Topic:   "{{topic}}/ack",
							Payload: `{"ok":true,"cmd":"{{json "cmd"}}","time":"{{now "15:04:05"}}"}`,
						},
					},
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
						Response: &HTTPResponse{
							Status: 200,
							Headers: map[string]string{
								"Content-Type": "application/json; charset=utf-8",
							},
							Body: `{{with lookup "fixtures/users.json" "id" (path "id")}}{{.}}{{else}}{"id":"{{path "id"}}","error":"用户不存在"}{{end}}`,
						},
					},
					{
						ID:       "query-user",
						Name:     "示例：POST 按请求体参数查询",
						Protocol: ProtocolHTTP,
						Method:   "POST",
						Path:     "/api/users/query",
						Response: &HTTPResponse{
							Status: 200,
							Headers: map[string]string{
								"Content-Type": "application/json; charset=utf-8",
							},
							Body: `{{with lookup "fixtures/users.json" "id" (json "id")}}{{.}}{{else}}{"id":"{{json "id"}}","error":"用户不存在"}{{end}}`,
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
			},
		},
	}
	Normalize(cfg)
	return cfg
}
