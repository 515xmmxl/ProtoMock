package config

// Sample 返回一份可直接运行的示例配置：默认演示项目内含 HTTP、SSE 与 WebSocket 四条示例路由。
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
			},
		},
	}
	Normalize(cfg)
	return cfg
}
