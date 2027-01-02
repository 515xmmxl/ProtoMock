package engine

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/515xmmxl/ProtoMock/internal/config"
)

func TestS7RuntimeAdminMemoryAndHotUpdate(t *testing.T) {
	s7Port := freePort(t)
	eng := startTestEngine(t, testRoutes(), func(cfg *config.Config) {
		cfg.Projects[0].S7 = &config.S7Config{
			Enabled: true,
			Port:    s7Port,
			Blocks: []config.S7Block{
				{
					Area: "DB",
					DB:   1,
					Size: 32,
					Values: []config.S7Value{
						{Offset: 0, Type: "float32", Value: 1.5},
						{Offset: 4, Type: "int16", Value: 10},
					},
				},
				{Area: "M", Size: 8, Access: "readonly", Values: []config.S7Value{{Offset: 0, Bit: 0, Type: "bool", Value: true}}},
			},
		}
	})

	healthResp, err := http.Get(eng.AdminURL() + "/api/health")
	if err != nil {
		t.Fatalf("获取 health 失败: %v", err)
	}
	var health struct {
		Projects []struct {
			S7URL string `json:"s7_url"`
		} `json:"projects"`
	}
	if err := json.NewDecoder(healthResp.Body).Decode(&health); err != nil {
		t.Fatalf("解析 health 失败: %v", err)
	}
	healthResp.Body.Close()
	if len(health.Projects) != 1 || health.Projects[0].S7URL == "" {
		t.Fatalf("health 未返回 S7 地址: %+v", health.Projects)
	}

	memoryResp, err := http.Get(eng.AdminURL() + "/api/s7/memory?project_id=test")
	if err != nil {
		t.Fatalf("获取 S7 内存失败: %v", err)
	}
	var memory struct {
		Enabled bool `json:"enabled"`
		Blocks  []struct {
			Area   string `json:"area"`
			DB     int    `json:"db"`
			Fields []struct {
				Value   any    `json:"value"`
				Address string `json:"address"`
			} `json:"fields"`
		} `json:"blocks"`
	}
	if err := json.NewDecoder(memoryResp.Body).Decode(&memory); err != nil {
		t.Fatalf("解析 S7 内存失败: %v", err)
	}
	memoryResp.Body.Close()
	if !memory.Enabled || len(memory.Blocks) != 2 || len(memory.Blocks[0].Fields) != 2 {
		t.Fatalf("S7 内存结构异常: %+v", memory)
	}
	if memory.Blocks[0].Fields[0].Address != "DB1.DBD0" || memory.Blocks[0].Fields[0].Value != 1.5 {
		t.Fatalf("S7 内存字段异常: %+v", memory.Blocks[0].Fields[0])
	}

	writeBody := bytes.NewBufferString(`{"project_id":"test","block":0,"field":0,"value":2.5}`)
	writeResp, err := http.Post(eng.AdminURL()+"/api/s7/write", "application/json", writeBody)
	if err != nil {
		t.Fatalf("写入 S7 内存失败: %v", err)
	}
	raw, _ := io.ReadAll(writeResp.Body)
	writeResp.Body.Close()
	if writeResp.StatusCode != http.StatusOK || !bytes.Contains(raw, []byte(`"value":2.5`)) {
		t.Fatalf("写入 S7 内存响应异常: %d %s", writeResp.StatusCode, raw)
	}

	// 同一监听参数下修改初始值应热更新内存而不重建监听
	clone := *eng.StateConfig()
	next := clone
	next.Projects = append([]config.Project(nil), clone.Projects...)
	project := next.Projects[0]
	s7Copy := *project.S7
	s7Copy.Blocks = append([]config.S7Block(nil), project.S7.Blocks...)
	s7Copy.Blocks[0].Values = append([]config.S7Value(nil), project.S7.Blocks[0].Values...)
	s7Copy.Blocks[0].Values[0].Value = 5.5
	project.S7 = &s7Copy
	next.Projects[0] = project
	if _, err := eng.UpdateConfig(&next, false); err != nil {
		t.Fatalf("热更新 S7 配置失败: %v", err)
	}

	memoryResp, err = http.Get(eng.AdminURL() + "/api/s7/memory?project_id=test")
	if err != nil {
		t.Fatalf("再次获取 S7 内存失败: %v", err)
	}
	if err := json.NewDecoder(memoryResp.Body).Decode(&memory); err != nil {
		t.Fatalf("再次解析 S7 内存失败: %v", err)
	}
	memoryResp.Body.Close()
	if memory.Blocks[0].Fields[0].Value != 5.5 {
		t.Fatalf("热更新后 S7 内存值 = %v，期望 5.5", memory.Blocks[0].Fields[0].Value)
	}

	waitForLog(t, eng, func(entry LogEntry) bool {
		return entry.Protocol == "s7" && entry.Event == "write" && entry.Message == "管理台写入实时内存（未保存为初始值）"
	})
}

func TestS7ConfigExportAndParseAPI(t *testing.T) {
	s7Port := freePort(t)
	eng := startTestEngine(t, testRoutes(), func(cfg *config.Config) {
		cfg.Projects[0].S7 = &config.S7Config{Enabled: true, Port: s7Port, Blocks: []config.S7Block{{Area: "DB", DB: 1, Size: 32}}}
	})

	// 解析上传的 YAML memory_file 内容
	yamlText := "blocks:\n  - area: DB\n    db: 1\n    size: 32\n    values:\n      - { offset: 0, type: float32, value: 12.5 }\n"
	parseResp, err := http.Post(eng.AdminURL()+"/api/s7/parse-memory", "text/yaml; charset=utf-8", strings.NewReader(yamlText))
	if err != nil {
		t.Fatalf("请求解析接口失败: %v", err)
	}
	var parsed struct {
		Blocks []config.S7Block `json:"blocks"`
	}
	if err := json.NewDecoder(parseResp.Body).Decode(&parsed); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	parseResp.Body.Close()
	if parseResp.StatusCode != http.StatusOK || len(parsed.Blocks) != 1 || parsed.Blocks[0].Values[0].Type != "float32" {
		t.Fatalf("解析接口响应异常: status=%d blocks=%+v", parseResp.StatusCode, parsed.Blocks)
	}

	// 解析非法内容返回 400
	badResp, err := http.Post(eng.AdminURL()+"/api/s7/parse-memory", "text/yaml", strings.NewReader("blocks:\n  - area: XX\n    size: 8\n"))
	if err != nil {
		t.Fatalf("请求非法解析失败: %v", err)
	}
	badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("非法内容状态码 = %d，期望 400", badResp.StatusCode)
	}

	// 导出页面当前区块为 YAML / JSON
	exportBody := `{"project_id":"test","format":"yaml","blocks":[{"area":"db","db":1,"size":32,"values":[{"offset":0,"type":"float32","value":12.5}]}]}`
	exportResp, err := http.Post(eng.AdminURL()+"/api/s7/export", "application/json", strings.NewReader(exportBody))
	if err != nil {
		t.Fatalf("请求导出接口失败: %v", err)
	}
	exportText, _ := io.ReadAll(exportResp.Body)
	exportResp.Body.Close()
	if exportResp.StatusCode != http.StatusOK || !bytes.Contains(exportText, []byte("blocks:")) || !bytes.Contains(exportText, []byte("float32")) {
		t.Fatalf("YAML 导出响应异常: status=%d body=%s", exportResp.StatusCode, exportText)
	}
	exportBody = `{"project_id":"test","format":"json","blocks":[{"area":"DB","db":1,"size":32,"values":[{"offset":0,"type":"float32","value":12.5}]}]}`
	exportResp, err = http.Post(eng.AdminURL()+"/api/s7/export", "application/json", strings.NewReader(exportBody))
	if err != nil {
		t.Fatalf("请求 JSON 导出失败: %v", err)
	}
	exportText, _ = io.ReadAll(exportResp.Body)
	exportResp.Body.Close()
	var exported struct {
		Blocks []config.S7Block `json:"blocks"`
	}
	if exportResp.StatusCode != http.StatusOK || json.Unmarshal(exportText, &exported) != nil || len(exported.Blocks) != 1 || exported.Blocks[0].Values[0].Type != "float32" {
		t.Fatalf("JSON 导出响应异常: status=%d body=%s", exportResp.StatusCode, exportText)
	}

	// 未传 blocks 时按项目已保存配置导出
	exportResp, err = http.Post(eng.AdminURL()+"/api/s7/export", "application/json", strings.NewReader(`{"project_id":"test","format":"yaml"}`))
	if err != nil {
		t.Fatalf("请求项目导出失败: %v", err)
	}
	exportText, _ = io.ReadAll(exportResp.Body)
	exportResp.Body.Close()
	if exportResp.StatusCode != http.StatusOK || !bytes.Contains(exportText, []byte("db: 1")) {
		t.Fatalf("项目配置导出异常: status=%d body=%s", exportResp.StatusCode, exportText)
	}
}
