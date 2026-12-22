package tmpl

import (
	"crypto/rand"
	"fmt"
	mrand "math/rand/v2"
	"net/textproto"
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
	Seq        int
	Now        time.Time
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
		"body":         func() string { return data.Body },
		"message":      func() string { return data.Message },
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
