package engine

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/515xmmxl/ProtoMock/internal/config"
)

type compiledRoute struct {
	route      config.Route
	method     string
	pathRegexp *regexp.Regexp
	paramNames []string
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
	compiled.pathRegexp = re
	compiled.paramNames = names
	return compiled, nil
}

var pathParamSegment = regexp.MustCompile(`^\{([A-Za-z0-9_]+)\}$`)

// compilePath 将 /api/users/{id} 这类路径模板编译为精确匹配的正则并提取参数名。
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

// match 按方式、路径、查询参数、请求头和请求体包含关系判断请求是否命中该路由。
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
	if cr.route.Match.BodyContains != "" && !strings.Contains(body, cr.route.Match.BodyContains) {
		return nil, false
	}
	params := make(map[string]string, len(cr.paramNames))
	for i, name := range cr.paramNames {
		params[name] = matches[i+1]
	}
	return params, true
}
