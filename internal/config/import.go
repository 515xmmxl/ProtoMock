package config

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/textproto"
	"net/url"
	"sort"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// ParseOpenAPI 从 OpenAPI 3.x（JSON 或 YAML）文档中提取接口并生成 HTTP 模拟路由。
// 路径按文档原样保留，响应示例取 2xx 响应 application/json 的 example / examples / schema.example。
func ParseOpenAPI(data []byte) ([]Route, []string, error) {
	var doc map[string]any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, nil, fmt.Errorf("解析 OpenAPI 文档失败: %w", err)
	}
	paths, ok := toStringMap(doc["paths"])
	if !ok || len(paths) == 0 {
		return nil, nil, fmt.Errorf("未在文档中找到 paths 定义")
	}

	warnings := make([]string, 0)
	if _, hasServers := doc["servers"]; hasServers {
		warnings = append(warnings, "已忽略 servers 中的服务器前缀，路径按 paths 原样导入")
	}
	methods := []string{"get", "post", "put", "patch", "delete", "head", "options"}
	pathKeys := make([]string, 0, len(paths))
	for key := range paths {
		pathKeys = append(pathKeys, key)
	}
	sort.Strings(pathKeys)

	routes := make([]Route, 0)
	for _, path := range pathKeys {
		itemMap, ok := toStringMap(paths[path])
		if !ok {
			continue
		}
		for _, method := range methods {
			rawOp, exists := itemMap[method]
			if !exists {
				continue
			}
			op, _ := toStringMap(rawOp)
			route := Route{
				ID:       newID("route"),
				Protocol: ProtocolHTTP,
				Method:   strings.ToUpper(method),
				Path:     normalizeImportPath(path),
				Match:    MatchRule{},
			}
			name := ""
			if op != nil {
				name = firstNonEmpty(stringValue(op["summary"]), stringValue(op["operationId"]))
			}
			if name == "" {
				name = route.Method + " " + route.Path
			}
			route.Name = name
			status, headers, body := openAPIResponseExample(op)
			if body == "" && status != 204 {
				body = "{}"
			}
			if headers == nil {
				headers = map[string]string{}
			}
			if body != "" {
				if _, exists := headers["Content-Type"]; !exists {
					headers["Content-Type"] = "application/json; charset=utf-8"
				}
			}
			route.Response = &HTTPResponse{Status: status, Headers: headers, Body: body}
			routes = append(routes, route)
		}
	}
	if len(routes) == 0 {
		return nil, warnings, fmt.Errorf("文档中没有可导入的 HTTP 接口")
	}
	return routes, warnings, nil
}

// ParseHAR 从浏览器导出的 HAR 文件中提取请求与响应，生成可直接回放的 HTTP 模拟路由。
func ParseHAR(data []byte) ([]Route, []string, error) {
	var doc struct {
		Log struct {
			Entries []struct {
				Request struct {
					Method string `json:"method"`
					URL    string `json:"url"`
				} `json:"request"`
				Response struct {
					Status  int `json:"status"`
					Headers []struct {
						Name  string `json:"name"`
						Value string `json:"value"`
					} `json:"headers"`
					Content struct {
						MimeType string `json:"mimeType"`
						Text     string `json:"text"`
						Encoding string `json:"encoding"`
					} `json:"content"`
				} `json:"response"`
			} `json:"entries"`
		} `json:"log"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, nil, fmt.Errorf("解析 HAR 文件失败: %w", err)
	}
	if len(doc.Log.Entries) == 0 {
		return nil, nil, fmt.Errorf("HAR 文件中没有请求记录")
	}

	warnings := make([]string, 0)
	routes := make([]Route, 0, len(doc.Log.Entries))
	seen := make(map[string]struct{}, len(doc.Log.Entries))
	for i, entry := range doc.Log.Entries {
		method := strings.ToUpper(strings.TrimSpace(entry.Request.Method))
		if method == "" {
			method = "GET"
		}
		parsed, err := url.Parse(entry.Request.URL)
		if err != nil || parsed.Path == "" {
			warnings = append(warnings, fmt.Sprintf("第 %d 条记录 URL 无法解析，已跳过", i+1))
			continue
		}
		path := normalizeImportPath(parsed.Path)
		key := method + " " + path
		if _, exists := seen[key]; exists {
			warnings = append(warnings, fmt.Sprintf("重复请求 %s，已跳过后续记录", key))
			continue
		}
		seen[key] = struct{}{}

		body := entry.Response.Content.Text
		if entry.Response.Content.Encoding == "base64" {
			decoded, decodeErr := base64.StdEncoding.DecodeString(body)
			// 图片等二进制响应解码后不是合法 UTF-8 文本，留空避免写入配置后乱码或保存失败
			if decodeErr != nil || !utf8.Valid(decoded) || bytes.ContainsRune(decoded, 0) {
				body = ""
				warnings = append(warnings, fmt.Sprintf("%s 的响应体为二进制内容，已留空", key))
			} else {
				body = string(decoded)
			}
		} else if body != "" && (!utf8.ValidString(body) || strings.ContainsRune(body, 0)) {
			body = ""
			warnings = append(warnings, fmt.Sprintf("%s 的响应体为二进制内容，已留空", key))
		}
		headers := make(map[string]string)
		for _, header := range entry.Response.Headers {
			name := strings.TrimSpace(header.Name)
			if name == "" || isIgnoredHARHeader(name) {
				continue
			}
			// 统一规范化为标准响应头大小写，避免与默认 Content-Type 等键重复冲突
			headers[textproto.CanonicalMIMEHeaderKey(name)] = header.Value
		}
		status := entry.Response.Status
		if status < 100 || status > 599 {
			status = 200
		}
		routes = append(routes, Route{
			ID:       newID("route"),
			Name:     "录制：" + key,
			Protocol: ProtocolHTTP,
			Method:   method,
			Path:     path,
			Match:    MatchRule{},
			Response: &HTTPResponse{Status: status, Headers: headers, Body: body},
		})
	}
	if len(routes) == 0 {
		return nil, warnings, fmt.Errorf("没有可导入的请求记录")
	}
	return routes, warnings, nil
}

func isIgnoredHARHeader(name string) bool {
	switch strings.ToLower(name) {
	case "content-length", "content-encoding", "transfer-encoding", "connection", "keep-alive", "date", "server":
		return true
	default:
		return false
	}
}

func normalizeImportPath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	if len(path) > 1 {
		path = strings.TrimRight(path, "/")
	}
	return path
}

// openAPIResponseExample 从 OpenAPI operation 的 responses 中选取 2xx 示例，返回状态码、响应头与响应体。
func openAPIResponseExample(op map[string]any) (int, map[string]string, string) {
	if op == nil {
		return 200, nil, ""
	}
	responses, ok := toStringMap(op["responses"])
	if !ok || len(responses) == 0 {
		return 200, nil, ""
	}
	statusKey := ""
	for _, candidate := range []string{"200", "201", "202", "203", "204"} {
		if _, exists := responses[candidate]; exists {
			statusKey = candidate
			break
		}
	}
	if statusKey == "" {
		keys := make([]string, 0, len(responses))
		for key := range responses {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			if strings.HasPrefix(key, "2") {
				statusKey = key
				break
			}
		}
		if statusKey == "" {
			if _, exists := responses["default"]; exists {
				statusKey = "default"
			} else {
				statusKey = keys[0]
			}
		}
	}
	status := 200
	if parsed := parseStatusCode(statusKey); parsed > 0 {
		status = parsed
	}
	respObj, _ := toStringMap(responses[statusKey])
	if respObj == nil {
		return status, nil, ""
	}
	headers := openAPIResponseHeaders(respObj)
	body := openAPIMediaExample(respObj)
	return status, headers, body
}

func parseStatusCode(key string) int {
	if len(key) != 3 {
		return 0
	}
	value := 0
	for _, ch := range key {
		if ch < '0' || ch > '9' {
			return 0
		}
		value = value*10 + int(ch-'0')
	}
	if value < 100 || value > 599 {
		return 0
	}
	return value
}

func openAPIResponseHeaders(respObj map[string]any) map[string]string {
	rawHeaders, ok := toStringMap(respObj["headers"])
	if !ok || len(rawHeaders) == 0 {
		return nil
	}
	out := make(map[string]string)
	for name, raw := range rawHeaders {
		headerObj, ok := toStringMap(raw)
		if !ok {
			continue
		}
		value := stringValue(headerObj["example"])
		if value == "" {
			value = stringValue(headerObj["default"])
		}
		if value == "" {
			if schema, ok := toStringMap(headerObj["schema"]); ok {
				value = stringValue(schema["example"])
				if value == "" {
					value = stringValue(schema["default"])
				}
			}
		}
		if value != "" {
			out[textproto.CanonicalMIMEHeaderKey(name)] = value
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// openAPIMediaExample 从响应 content 中提取示例内容，优先 application/json。
func openAPIMediaExample(respObj map[string]any) string {
	content, ok := toStringMap(respObj["content"])
	if !ok || len(content) == 0 {
		return ""
	}
	media := any(nil)
	if jsonMedia, exists := content["application/json"]; exists {
		media = jsonMedia
	} else {
		keys := make([]string, 0, len(content))
		for key := range content {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		media = content[keys[0]]
	}
	mediaObj, ok := toStringMap(media)
	if !ok {
		return ""
	}
	if example, exists := mediaObj["example"]; exists {
		return encodeExample(example)
	}
	if examples, ok := toStringMap(mediaObj["examples"]); ok && len(examples) > 0 {
		keys := make([]string, 0, len(examples))
		for key := range examples {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		if item, ok := toStringMap(examples[keys[0]]); ok {
			if value, exists := item["value"]; exists {
				return encodeExample(value)
			}
		}
	}
	if schema, ok := toStringMap(mediaObj["schema"]); ok {
		if value := findSchemaExample(schema, 0); value != nil {
			return encodeExample(value)
		}
	}
	return ""
}

// findSchemaExample 递归查找 schema 中的 example / default，用于没有显式示例时兜底生成响应体。
func findSchemaExample(schema map[string]any, depth int) any {
	if depth > 6 {
		return nil
	}
	if value, exists := schema["example"]; exists {
		return value
	}
	if properties, ok := toStringMap(schema["properties"]); ok {
		out := make(map[string]any, len(properties))
		for name, raw := range properties {
			prop, ok := toStringMap(raw)
			if !ok {
				continue
			}
			value := findSchemaExample(prop, depth+1)
			if value == nil {
				value = stringValue(prop["default"])
				if value == "" {
					value = placeholderByType(stringValue(prop["type"]))
				}
			}
			out[name] = value
		}
		if len(out) > 0 {
			return out
		}
	}
	if items, ok := toStringMap(schema["items"]); ok {
		if value := findSchemaExample(items, depth+1); value != nil {
			return []any{value}
		}
	}
	if defaultValue, exists := schema["default"]; exists {
		return defaultValue
	}
	return nil
}

func placeholderByType(kind string) any {
	switch kind {
	case "integer", "number":
		return 0
	case "boolean":
		return false
	case "array":
		return []any{}
	case "object":
		return map[string]any{}
	default:
		return ""
	}
}

func encodeExample(value any) string {
	if value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return text
	}
	encoded, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return ""
	}
	return string(encoded)
}

func toStringMap(value any) (map[string]any, bool) {
	switch typed := value.(type) {
	case map[string]any:
		return typed, true
	case map[any]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			out[fmt.Sprint(key)] = item
		}
		return out, true
	default:
		return nil, false
	}
}

func stringValue(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case nil:
		return ""
	default:
		return fmt.Sprint(typed)
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
