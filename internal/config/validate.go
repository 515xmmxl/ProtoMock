package config

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

var pathParamPattern = regexp.MustCompile(`\{([A-Za-z0-9_]+)\}`)

type listenEndpoint struct {
	label string
	host  string
	port  int
}

// Validate 校验规范化后的配置，返回面向用户的中文错误信息。
func Validate(cfg *Config) error {
	if cfg == nil {
		return errors.New("配置不能为空")
	}
	if cfg.Version != CurrentVersion {
		return fmt.Errorf("不支持的配置版本: %d（当前仅支持 %d）", cfg.Version, CurrentVersion)
	}
	if cfg.Admin.Host == "" {
		return errors.New("admin.host 不能为空")
	}
	if cfg.Admin.AdminPort < 1 || cfg.Admin.AdminPort > 65535 {
		return fmt.Errorf("admin.admin_port 必须在 1-65535 之间: %d", cfg.Admin.AdminPort)
	}
	if cfg.LogLimit < 0 || cfg.LogLimit > maxLogLimit {
		return fmt.Errorf("log_limit 必须在 1-%d 之间: %d", maxLogLimit, cfg.LogLimit)
	}
	if len(cfg.Projects) == 0 {
		return errors.New("至少需要配置一个项目")
	}

	seenProjectIDs := make(map[string]struct{}, len(cfg.Projects))
	endpoints := []listenEndpoint{{
		label: "管理台",
		host:  cfg.Admin.Host,
		port:  cfg.Admin.AdminPort,
	}}
	for i := range cfg.Projects {
		project := &cfg.Projects[i]
		label := project.Name
		if label == "" {
			label = fmt.Sprintf("项目 #%d", i+1)
		}
		if project.ID == "" {
			return fmt.Errorf("%s 缺少 id", label)
		}
		if _, ok := seenProjectIDs[project.ID]; ok {
			return fmt.Errorf("项目 id 重复: %s", project.ID)
		}
		seenProjectIDs[project.ID] = struct{}{}
		if project.Host == "" {
			return fmt.Errorf("项目 %q 的 host 不能为空", label)
		}
		if project.MockPort < 1 || project.MockPort > 65535 {
			return fmt.Errorf("项目 %q 的 mock_port 必须在 1-65535 之间: %d", label, project.MockPort)
		}
		if (project.TLS.CertFile == "") != (project.TLS.KeyFile == "") {
			return fmt.Errorf("项目 %q 的 tls.cert_file 与 tls.key_file 必须同时配置", label)
		}
		for _, earlier := range endpoints {
			if listenConflict(earlier.host, earlier.port, project.Host, project.MockPort) {
				return fmt.Errorf("项目 %q 的监听地址 %s:%d 与%s冲突", label, project.Host, project.MockPort, earlier.label)
			}
		}
		endpoints = append(endpoints, listenEndpoint{
			label: fmt.Sprintf("项目 %q", label),
			host:  project.Host,
			port:  project.MockPort,
		})
		if err := validateMQTT(project.MQTT, label); err != nil {
			return err
		}
		if project.MQTT != nil && project.MQTT.Enabled {
			for _, earlier := range endpoints {
				if listenConflict(earlier.host, earlier.port, project.Host, project.MQTT.Port) {
					return fmt.Errorf("项目 %q 的 MQTT 服务监听地址 %s:%d 与%s冲突", label, project.Host, project.MQTT.Port, earlier.label)
				}
			}
			endpoints = append(endpoints, listenEndpoint{
				label: fmt.Sprintf("项目 %q 的 MQTT 服务", label),
				host:  project.Host,
				port:  project.MQTT.Port,
			})
		}
		if err := validateS7(project.S7, label); err != nil {
			return err
		}
		if project.S7 != nil && project.S7.Enabled {
			for _, earlier := range endpoints {
				if listenConflict(earlier.host, earlier.port, project.Host, project.S7.Port) {
					return fmt.Errorf("项目 %q 的 S7 服务监听地址 %s:%d 与%s冲突", label, project.Host, project.S7.Port, earlier.label)
				}
			}
			endpoints = append(endpoints, listenEndpoint{
				label: fmt.Sprintf("项目 %q 的 S7 服务", label),
				host:  project.Host,
				port:  project.S7.Port,
			})
		}
		if err := validateProjectRoutes(project, label); err != nil {
			return err
		}
	}
	return nil
}

// listenConflict 判断两个监听地址是否会互相抢占：端口相同且主机相同，或任意一方绑定通配地址。
func listenConflict(hostA string, portA int, hostB string, portB int) bool {
	if portA != portB {
		return false
	}
	return hostA == hostB || isWildcardHost(hostA) || isWildcardHost(hostB)
}

func isWildcardHost(host string) bool {
	return host == "0.0.0.0" || host == "::" || host == "[::]"
}

func validateProjectRoutes(project *Project, projectLabel string) error {
	seenIDs := make(map[string]struct{}, len(project.Routes))
	for i := range project.Routes {
		route := &project.Routes[i]
		label := fmt.Sprintf("项目 %q 的路由 #%d", projectLabel, i+1)
		if route.Name != "" {
			label = fmt.Sprintf("项目 %q 的路由 %q", projectLabel, route.Name)
		}
		if route.ID == "" {
			return fmt.Errorf("%s 缺少 id", label)
		}
		if _, ok := seenIDs[route.ID]; ok {
			return fmt.Errorf("%s 的路由 id 重复: %s", label, route.ID)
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
		if len(route.Match.JSON) > 0 && route.Protocol == ProtocolWebSocket {
			return fmt.Errorf("%s: websocket 路由不支持 match.json", label)
		}
		for key := range route.Match.JSON {
			if strings.TrimSpace(key) == "" {
				return fmt.Errorf("%s 的 match.json 字段名不能为空", label)
			}
		}
		if route.Match.PathRegex != "" {
			if _, err := regexp.Compile(route.Match.PathRegex); err != nil {
				return fmt.Errorf("%s 的 match.path_regex 正则非法: %v", label, err)
			}
		}
		if route.Protocol != ProtocolHTTP && (route.Proxy != "" || len(route.Responses) > 0) {
			return fmt.Errorf("%s: 仅 HTTP 路由支持 proxy 与 responses", label)
		}

		switch route.Protocol {
		case ProtocolHTTP:
			if route.Method == "" {
				return fmt.Errorf("%s 缺少 method", label)
			}
			if route.Proxy != "" {
				if err := validateProxyURL(route.Proxy); err != nil {
					return fmt.Errorf("%s 的 proxy 配置非法: %w", label, err)
				}
				if len(route.Responses) > 0 {
					return fmt.Errorf("%s 的 proxy 与 responses 不能同时配置", label)
				}
			} else if route.Response == nil {
				return fmt.Errorf("%s 缺少 response", label)
			}
			if route.Response != nil {
				if err := validateHTTPResponse(label, route.Response, false); err != nil {
					return err
				}
			}
			for j := range route.Responses {
				itemLabel := fmt.Sprintf("%s 的 responses[%d]", label, j)
				if err := validateHTTPResponse(itemLabel, &route.Responses[j], true); err != nil {
					return err
				}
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
				if route.WebSocket.OnConnect[j].IntervalMs < 0 {
					return fmt.Errorf("%s 的 websocket.on_connect[%d].interval_ms 不能为负数", label, j)
				}
				if route.WebSocket.OnConnect[j].Count < 0 {
					return fmt.Errorf("%s 的 websocket.on_connect[%d].count 不能为负数", label, j)
				}
			}
			for j := range route.WebSocket.OnMessage {
				rule := &route.WebSocket.OnMessage[j]
				if strings.TrimSpace(rule.Match) == "" && rule.MatchRegex == "" && len(rule.MatchJSON) == 0 {
					return fmt.Errorf("%s 的 websocket.on_message[%d].match 不能为空（使用 * 表示匹配任意消息，或配置 match_regex / match_json）", label, j)
				}
				if rule.MatchRegex != "" {
					if _, err := regexp.Compile(rule.MatchRegex); err != nil {
						return fmt.Errorf("%s 的 websocket.on_message[%d].match_regex 正则非法: %v", label, j, err)
					}
				}
				for key := range rule.MatchJSON {
					if strings.TrimSpace(key) == "" {
						return fmt.Errorf("%s 的 websocket.on_message[%d].match_json 字段名不能为空", label, j)
					}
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
	segments := strings.Split(path, "/")
	for i, segment := range segments {
		if !strings.Contains(segment, "*") {
			continue
		}
		if segment == "**" {
			if i != len(segments)-1 {
				return errors.New("通配符 ** 只能位于路径末尾")
			}
			continue
		}
		if segment != "*" {
			return fmt.Errorf("路径通配符 * 必须独占一个路径段: %s", segment)
		}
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

// validateHTTPResponse 校验单个 HTTP 响应配置；withCount 为 true 时额外校验多响应列表的 count。
func validateHTTPResponse(label string, resp *HTTPResponse, withCount bool) error {
	if resp == nil {
		return fmt.Errorf("%s 缺少 response", label)
	}
	if resp.Status < 100 || resp.Status > 599 {
		return fmt.Errorf("%s 的响应状态码非法: %d", label, resp.Status)
	}
	if resp.DelayMs < 0 {
		return fmt.Errorf("%s 的 delay_ms 不能为负数", label)
	}
	if resp.BodyFile != "" && strings.TrimSpace(resp.Body) != "" {
		return fmt.Errorf("%s 的 response.body 与 response.body_file 不能同时配置", label)
	}
	if withCount && resp.Count <= 0 {
		return fmt.Errorf("%s 的 count 必须大于 0", label)
	}
	return nil
}

// validateProxyURL 校验代理转发目标地址，仅允许 http/https 且必须包含主机名。
func validateProxyURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("解析失败: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return errors.New("仅支持 http:// 或 https:// 开头的上游地址")
	}
	if parsed.Host == "" {
		return errors.New("缺少上游主机名")
	}
	return nil
}
