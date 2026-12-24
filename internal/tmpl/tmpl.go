package tmpl

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	mrand "math/rand/v2"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"text/template"
	"time"
)

// Data 是响应模板可访问的请求上下文。
type Data struct {
	Method     string
	Path       string
	Query      map[string]string
	Headers    map[string]string
	Body       string
	PathParams map[string]string
	Message    string
	Topic      string
	Payload    string
	Seq        int
	Now        time.Time
	BaseDir    string
}

// Render 渲染 mock 模板；不包含模板语法时直接返回原文。
func Render(source string, data Data) (string, error) {
	if !strings.Contains(source, "{{") {
		return source, nil
	}
	now := data.Now
	if now.IsZero() {
		now = time.Now()
	}
	funcs := template.FuncMap{
		"path":  func(key string) string { return data.PathParams[key] },
		"query": func(key string) string { return data.Query[key] },
		"header": func(key string) string {
			if value, ok := data.Headers[key]; ok {
				return value
			}
			return data.Headers[textproto.CanonicalMIMEHeaderKey(key)]
		},
		"body": func() string { return data.Body },
		"json": func(key string) string { return jsonField(data.Body, key) },
		"lookup": func(file, field, value string) (string, error) {
			return lookupJSONFile(data.BaseDir, file, field, value)
		},
		"message":      func() string { return data.Message },
		"topic":        func() string { return data.Topic },
		"payload":      func() string { return data.Payload },
		"seq":          func() int { return data.Seq },
		"timestamp":    func() int64 { return now.Unix() },
		"now":          func(layout ...string) string { return formatNow(now, layout...) },
		"uuid":         newUUID,
		"randomInt":    randomInt,
		"randomString": randomString,
		"upper":        strings.ToUpper,
		"lower":        strings.ToLower,
	}
	parsed, err := template.New("mock").Funcs(funcs).Parse(source)
	if err != nil {
		return "", fmt.Errorf("解析模板失败: %w", err)
	}
	var out strings.Builder
	if err := parsed.Execute(&out, nil); err != nil {
		return "", fmt.Errorf("渲染模板失败: %w", err)
	}
	return out.String(), nil
}

func formatNow(now time.Time, layout ...string) string {
	format := time.RFC3339
	if len(layout) > 0 && layout[0] != "" {
		format = layout[0]
	}
	return now.Format(format)
}

// jsonField 读取请求体 JSON 中指定字段的文本值，支持点号分隔的嵌套路径；缺失或非法 JSON 返回空字符串。
func jsonField(body, key string) string {
	if strings.TrimSpace(body) == "" || key == "" {
		return ""
	}
	decoder := json.NewDecoder(strings.NewReader(body))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return ""
	}
	fieldValue, ok := lookupField(value, key)
	if !ok {
		return ""
	}
	return jsonScalarString(fieldValue)
}

// lookupJSONFile 在 JSON 数组数据文件中查找指定字段等于 value 的第一条记录，返回其原始 JSON 文本。
// 未找到返回空字符串；数据文件缺失或格式非法时返回错误。
func lookupJSONFile(baseDir, file, field, value string) (string, error) {
	file = strings.TrimSpace(file)
	field = strings.TrimSpace(field)
	if file == "" || field == "" || value == "" {
		return "", nil
	}
	filePath := resolveDataPath(baseDir, file)
	raw, err := os.ReadFile(filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("数据文件不存在: %s", file)
		}
		return "", fmt.Errorf("读取数据文件失败: %w", err)
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return "", fmt.Errorf("解析数据文件 %s 失败（应为 JSON 数组）: %w", file, err)
	}
	for _, item := range items {
		decoder := json.NewDecoder(bytes.NewReader(item))
		decoder.UseNumber()
		var record any
		if err := decoder.Decode(&record); err != nil {
			continue
		}
		fieldValue, ok := lookupField(record, field)
		if !ok || jsonScalarString(fieldValue) != value {
			continue
		}
		var compacted bytes.Buffer
		if err := json.Compact(&compacted, item); err == nil {
			return compacted.String(), nil
		}
		return strings.TrimSpace(string(item)), nil
	}
	return "", nil
}

func resolveDataPath(baseDir, file string) string {
	if filepath.IsAbs(file) {
		return filepath.Clean(file)
	}
	base := strings.TrimSpace(baseDir)
	if base == "" {
		base = "."
	}
	return filepath.Clean(filepath.Join(base, file))
}

func lookupField(value any, field string) (any, bool) {
	current := value
	for _, part := range strings.Split(field, ".") {
		object, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		current, ok = object[part]
		if !ok {
			return nil, false
		}
	}
	return current, true
}

func jsonScalarString(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	case bool:
		if v {
			return "true"
		}
		return "false"
	case nil:
		return ""
	default:
		encoded, err := json.Marshal(v)
		if err != nil {
			return ""
		}
		return string(encoded)
	}
}

func newUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return ""
	}
	// 按 RFC 4122 设置版本 4 与变体位
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func randomInt(minValue, maxValue int) int {
	if maxValue <= minValue {
		return minValue
	}
	n := maxValue - minValue + 1
	if n <= 0 {
		return minValue
	}
	return minValue + mrand.IntN(n)
}

const randomAlphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

func randomString(length int) string {
	if length <= 0 {
		return ""
	}
	out := make([]byte, length)
	for i := range out {
		out[i] = randomAlphabet[mrand.IntN(len(randomAlphabet))]
	}
	return string(out)
}
