package engine

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"strings"
	"sync/atomic"

	"github.com/515xmmxl/ProtoMock/internal/config"
	"github.com/515xmmxl/ProtoMock/internal/tmpl"
)

type compiledRoute struct {
	route      config.Route
	method     string
	pathRegexp *regexp.Regexp
	paramNames []string
	proxy      *httputil.ReverseProxy
	wsRules    []compiledWSRule
	// responseSeq 记录多响应路由已处理的请求数，热更新配置后会随路由重新编译重置
	responseSeq atomic.Uint64
}

type compiledWSRule struct {
	rule  config.WSMatcher
	regex *regexp.Regexp
}

func compileRoutes(routes []config.Route) ([]*compiledRoute, error) {
	out := make([]*compiledRoute, 0, len(routes))
	for i := range routes {
		if routes[i].Disabled {
			// 停用路由保留配置但不参与匹配
			continue
		}
		compiled, err := compileRoute(routes[i])
		if err != nil {
			return nil, fmt.Errorf("路由 %q 编译失败: %w", routes[i].Name, err)
		}
		out = append(out, compiled)
	}
	return out, nil
}

func compileRoute(route config.Route) (*compiledRoute, error) {
	compiled := &compiledRoute{route: route}
	if route.Protocol == config.ProtocolHTTP || route.Protocol == config.ProtocolSSE {
		compiled.method = strings.ToUpper(route.Method)
	}
	re, names, err := compilePath(route.Path)
	if err != nil {
		return nil, err
	}
	// 配置了 match.path_regex 时以正则匹配完整路径，忽略路径模板中的参数捕获
	if route.Match.PathRegex != "" {
		regex, regexErr := regexp.Compile(route.Match.PathRegex)
		if regexErr != nil {
			return nil, fmt.Errorf("match.path_regex 正则非法: %w", regexErr)
		}
		compiled.pathRegexp = regex
	} else {
		compiled.pathRegexp = re
		compiled.paramNames = names
	}
	if route.Protocol == config.ProtocolHTTP && route.Proxy != "" {
		proxy, proxyErr := newRouteProxy(route.Proxy)
		if proxyErr != nil {
			return nil, proxyErr
		}
		compiled.proxy = proxy
	}
	if route.Protocol == config.ProtocolWebSocket && route.WebSocket != nil {
		rules := make([]compiledWSRule, 0, len(route.WebSocket.OnMessage))
		for _, rule := range route.WebSocket.OnMessage {
			item := compiledWSRule{rule: rule}
			if rule.MatchRegex != "" {
				regex, regexErr := regexp.Compile(rule.MatchRegex)
				if regexErr != nil {
					return nil, fmt.Errorf("websocket.match_regex 正则非法: %w", regexErr)
				}
				item.regex = regex
			}
			rules = append(rules, item)
		}
		compiled.wsRules = rules
	}
	return compiled, nil
}

// newRouteProxy 为代理转发路由创建反向代理，目标地址的 scheme 与 host 替换为配置值。
func newRouteProxy(rawURL string) (*httputil.ReverseProxy, error) {
	target, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("解析 proxy 地址失败: %w", err)
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		payload, _ := json.Marshal(map[string]string{"error": "代理转发失败: " + err.Error()})
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write(payload)
	}
	return proxy, nil
}

var pathParamSegment = regexp.MustCompile(`^\{([A-Za-z0-9_]+)\}$`)

// compilePath 将 /api/users/{id} 这类路径模板编译为精确匹配的正则并提取参数名；
// 路径段 * 匹配任意单个路径段，** 位于末尾时匹配其后的任意路径。
func compilePath(pattern string) (*regexp.Regexp, []string, error) {
	if pattern == "/" {
		return regexp.MustCompile("^/$"), nil, nil
	}
	segments := strings.Split(strings.TrimPrefix(pattern, "/"), "/")
	var b strings.Builder
	b.WriteString("^")
	var names []string
	for _, segment := range segments {
		b.WriteString("/")
		if segment == "" {
			continue
		}
		if segment == "*" {
			b.WriteString(`[^/]+`)
			continue
		}
		if segment == "**" {
			b.WriteString(`.*`)
			continue
		}
		if strings.HasPrefix(segment, "{") && strings.HasSuffix(segment, "}") {
			match := pathParamSegment.FindStringSubmatch(segment)
			if match == nil {
				return nil, nil, fmt.Errorf("路径参数格式非法: %s（应为 {name}）", segment)
			}
			names = append(names, match[1])
			b.WriteString(`([^/]+)`)
			continue
		}
		if strings.ContainsAny(segment, "{}") {
			return nil, nil, fmt.Errorf("路径段包含非法花括号: %s", segment)
		}
		b.WriteString(regexp.QuoteMeta(segment))
	}
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	if err != nil {
		return nil, nil, err
	}
	return re, names, nil
}

// match 按方式、路径、查询参数、请求头、JSON 字段与请求体包含关系判断请求是否命中该路由。
func (cr *compiledRoute) match(r *http.Request, body string) (map[string]string, bool) {
	if cr.method != "" && cr.method != "*" && cr.method != strings.ToUpper(r.Method) {
		return nil, false
	}
	matches := cr.pathRegexp.FindStringSubmatch(r.URL.Path)
	if matches == nil {
		return nil, false
	}
	query := r.URL.Query()
	for key, want := range cr.route.Match.Query {
		if query.Get(key) != want {
			return nil, false
		}
	}
	for key, want := range cr.route.Match.Headers {
		if r.Header.Get(key) != want {
			return nil, false
		}
	}
	for key, want := range cr.route.Match.JSON {
		if tmpl.JSONField(body, key) != want {
			return nil, false
		}
	}
	if cr.route.Match.BodyContains != "" && !strings.Contains(body, cr.route.Match.BodyContains) {
		return nil, false
	}
	params := make(map[string]string, len(cr.paramNames))
	for i, name := range cr.paramNames {
		params[name] = matches[i+1]
	}
	return params, true
}

// selectResponse 按请求次数从 responses 列表中选择响应；未配置多响应时返回默认 response。
// 列表项按顺序消费，Count 为返回次数（默认 1），全部用完后重复最后一项。
func (cr *compiledRoute) selectResponse() *config.HTTPResponse {
	if len(cr.route.Responses) == 0 {
		return cr.route.Response
	}
	seq := cr.responseSeq.Add(1)
	remaining := seq
	for i := range cr.route.Responses {
		item := &cr.route.Responses[i]
		count := item.Count
		if count <= 0 {
			count = 1
		}
		if remaining <= uint64(count) {
			return item
		}
		remaining -= uint64(count)
	}
	return &cr.route.Responses[len(cr.route.Responses)-1]
}

// matchWSMessage 按配置顺序查找第一条命中的 WebSocket 消息规则：正则优先于精确匹配，JSON 字段条件需全部满足。
func (cr *compiledRoute) matchWSMessage(text string) (config.WSMatcher, bool) {
	for i := range cr.wsRules {
		item := &cr.wsRules[i]
		matched := false
		if item.regex != nil {
			matched = item.regex.MatchString(text)
		} else if item.rule.Match == "" || item.rule.Match == "*" {
			// 仅配置 match_json 时匹配条件按通配处理，由下方 JSON 字段判断是否命中
			matched = true
		} else {
			matched = item.rule.Match == text
		}
		if !matched {
			continue
		}
		jsonOK := true
		for key, want := range item.rule.MatchJSON {
			if tmpl.JSONField(text, key) != want {
				jsonOK = false
				break
			}
		}
		if jsonOK {
			return item.rule, true
		}
	}
	return config.WSMatcher{}, false
}
