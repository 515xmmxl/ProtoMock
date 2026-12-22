package tmpl

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestRenderPlainText(t *testing.T) {
	out, err := Render("plain body", Data{})
	if err != nil {
		t.Fatal(err)
	}
	if out != "plain body" {
		t.Fatalf("输出 = %q", out)
	}
}

func TestRenderHelpers(t *testing.T) {
	data := Data{
		Method:     "POST",
		Path:       "/api/users/42",
		Query:      map[string]string{"verbose": "1"},
		Headers:    map[string]string{"X-Token": "abc"},
		Body:       `{"name":"demo"}`,
		PathParams: map[string]string{"id": "42"},
		Message:    "ping",
		Seq:        3,
		Now:        time.Date(2026, 12, 22, 10, 20, 30, 0, time.UTC),
	}
	source := `{"id":"{{path "id"}}","v":"{{query "verbose"}}","h":"{{header "x-token"}}","body":"{{body}}","msg":"{{message}}","seq":{{seq}},"ts":{{timestamp}},"time":"{{now "2006-01-02"}}","uuid":"{{uuid}}","n":{{randomInt 5 5}},"s":"{{randomString 8}}"}`
	out, err := Render(source, data)
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}
	for _, want := range []string{
		`"id":"42"`,
		`"v":"1"`,
		`"h":"abc"`,
		`"msg":"ping"`,
		`"seq":3`,
		`"ts":` + strconv.FormatInt(data.Now.Unix(), 10),
		`"time":"2026-12-22"`,
		`"n":5`,
		`"s":"`, // 随机字符串长度在下面单独断言
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("输出 %s 缺少 %s", out, want)
		}
	}
	uuidIdx := strings.Index(out, `"uuid":"`)
	if uuidIdx < 0 {
		t.Fatalf("输出缺少 uuid: %s", out)
	}
	uuidValue := out[uuidIdx+len(`"uuid":"`):]
	if len(uuidValue) < 36 || uuidValue[8] != '-' || uuidValue[13] != '-' {
		t.Fatalf("uuid 格式不正确: %s", out)
	}
}

func TestRenderTemplateError(t *testing.T) {
	if _, err := Render("{{path", Data{}); err == nil {
		t.Fatalf("非法模板应返回错误")
	}
	if _, err := Render("{{unknownFunc}}", Data{}); err == nil {
		t.Fatalf("未定义函数应返回错误")
	}
}

func TestRandomStringLength(t *testing.T) {
	if got := randomString(0); got != "" {
		t.Fatalf("长度 0 应返回空字符串")
	}
	if got := randomString(16); len(got) != 16 {
		t.Fatalf("长度 = %d，期望 16", len(got))
	}
}
