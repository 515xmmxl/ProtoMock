package engine

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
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
