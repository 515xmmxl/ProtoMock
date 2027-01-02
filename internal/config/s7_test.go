package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func s7TestConfig(s7 *S7Config) *Config {
	return &Config{
		Version: CurrentVersion,
		Admin:   AdminConfig{Host: "127.0.0.1", AdminPort: 3100},
		Projects: []Project{
			{
				ID:       "demo",
				Name:     "演示项目",
				Host:     "127.0.0.1",
				MockPort: 3000,
				S7:       s7,
			},
		},
	}
}

func TestS7NormalizeAndValidate(t *testing.T) {
	cfg := s7TestConfig(&S7Config{
		Enabled: true,
		Blocks: []S7Block{
			{Area: " i ", Size: 16, Values: []S7Value{{Offset: 0, Bit: 0, Type: " BOOL ", Value: true}}},
			{Area: "v", Size: 32, Values: []S7Value{
				{Offset: 0, Type: "Float32", Value: 12.5},
				{Offset: 4, Type: "int16", Value: 100},
			}},
		},
	})
	Normalize(cfg)
	if err := Validate(cfg); err != nil {
		t.Fatalf("规范化后应通过校验: %v", err)
	}
	s7 := cfg.Projects[0].S7
	if s7.Port != 102 || s7.Slot != 1 || s7.PDUSize != 480 {
		t.Fatalf("S7 默认值不正确: port=%d slot=%d pdu=%d", s7.Port, s7.Slot, s7.PDUSize)
	}
	if s7.Blocks[0].Area != "I" || s7.Blocks[0].Access != "readwrite" || s7.Blocks[0].Values[0].Type != "bool" {
		t.Fatalf("区块与字段未正确规范化: %+v", s7.Blocks[0])
	}
}

func TestS7ValidateErrors(t *testing.T) {
	cases := []struct {
		name string
		s7   *S7Config
		want string
	}{
		{
			name: "端口与 mock_port 冲突",
			s7:   &S7Config{Enabled: true, Port: 3000, Slot: 1, PDUSize: 480},
			want: "冲突",
		},
		{
			name: "字段重叠",
			s7: &S7Config{Enabled: true, Port: 102, Slot: 1, PDUSize: 480, Blocks: []S7Block{
				{Area: "DB", DB: 1, Size: 16, Values: []S7Value{
					{Offset: 0, Type: "int32", Value: 1},
					{Offset: 2, Type: "int16", Value: 2},
				}},
			}},
			want: "重叠",
		},
		{
			name: "位字段重叠",
			s7: &S7Config{Enabled: true, Port: 102, Slot: 1, PDUSize: 480, Blocks: []S7Block{
				{Area: "M", Size: 4, Values: []S7Value{
					{Offset: 0, Bit: 0, Type: "bool", Value: true},
					{Offset: 0, Bit: 0, Type: "bool", Value: false},
				}},
			}},
			want: "重叠",
		},
		{
			name: "V 与 DB1 重复",
			s7: &S7Config{Enabled: true, Port: 102, Slot: 1, PDUSize: 480, Blocks: []S7Block{
				{Area: "V", Size: 8},
				{Area: "DB", DB: 1, Size: 8},
			}},
			want: "重复定义",
		},
		{
			name: "字符串超长",
			s7: &S7Config{Enabled: true, Port: 102, Slot: 1, PDUSize: 480, Blocks: []S7Block{
				{Area: "DB", DB: 1, Size: 8, Values: []S7Value{{Offset: 0, Type: "string", Length: 4, Value: "12345"}}},
			}},
			want: "超过",
		},
		{
			name: "非法数据类型",
			s7: &S7Config{Enabled: true, Port: 102, Slot: 1, PDUSize: 480, Blocks: []S7Block{
				{Area: "DB", DB: 1, Size: 8, Values: []S7Value{{Offset: 0, Type: "double", Value: 1}}},
			}},
			want: "不支持的数据类型",
		},
		{
			name: "字段越界",
			s7: &S7Config{Enabled: true, Port: 102, Slot: 1, PDUSize: 480, Blocks: []S7Block{
				{Area: "DB", DB: 1, Size: 4, Values: []S7Value{{Offset: 2, Type: "float32", Value: 1}}},
			}},
			want: "超出区块大小",
		},
		{
			name: "memory_file 与 blocks 同时配置",
			s7:   &S7Config{Enabled: true, Port: 102, Slot: 1, PDUSize: 480, MemoryFile: "s7.yaml", Blocks: []S7Block{{Area: "M", Size: 4}}},
			want: "不能同时配置",
		},
		{
			name: "非法访问权限",
			s7:   &S7Config{Enabled: true, Port: 102, Slot: 1, PDUSize: 480, Blocks: []S7Block{{Area: "M", Size: 4, Access: "rw"}}},
			want: "access",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := s7TestConfig(tc.s7)
			Normalize(cfg)
			err := Validate(cfg)
			if err == nil {
				t.Fatalf("期望校验失败（%s），实际通过", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("错误信息 = %q，期望包含 %q", err.Error(), tc.want)
			}
		})
	}
}

func TestS7MemoryMarshalRoundTrip(t *testing.T) {
	blocks := []S7Block{
		{
			Area: "db",
			DB:   1,
			Size: 64,
			Values: []S7Value{
				{Offset: 0, Type: "float32", Value: 12.5},
				{Offset: 4, Type: "int16", Value: 100},
				{Offset: 8, Type: "bool", Bit: 2, Value: true},
				{Offset: 12, Type: "string", Length: 8, Value: "MOCK-01"},
			},
		},
		{Area: "M", Size: 16, Access: "readonly", Values: []S7Value{{Offset: 0, Type: "byte", Value: 1}}},
	}
	NormalizeS7Blocks(blocks)
	if err := ValidateS7Blocks(blocks); err != nil {
		t.Fatalf("区块定义应合法: %v", err)
	}
	yamlData, err := MarshalS7MemoryYAML(blocks)
	if err != nil {
		t.Fatalf("导出 YAML 失败: %v", err)
	}
	jsonData, err := MarshalS7MemoryJSON(blocks)
	if err != nil {
		t.Fatalf("导出 JSON 失败: %v", err)
	}
	for name, data := range map[string][]byte{"yaml": yamlData, "json": jsonData} {
		parsed, err := ParseS7MemoryFile(data)
		if err != nil {
			t.Fatalf("解析导出的 %s 失败: %v\n%s", name, err, data)
		}
		if len(parsed) != 2 || parsed[0].Area != "DB" || parsed[0].DB != 1 || parsed[1].Access != "readonly" {
			t.Fatalf("%s 往返区块不一致: %+v", name, parsed)
		}
		if len(parsed[0].Values) != 4 || parsed[0].Values[0].Type != "float32" || parsed[0].Values[2].Bit != 2 {
			t.Fatalf("%s 往返字段不一致: %+v", name, parsed[0].Values)
		}
	}
	if _, err := ParseS7MemoryFile([]byte("  \n")); err == nil || !strings.Contains(err.Error(), "为空") {
		t.Fatalf("空内容应返回明确错误，实际: %v", err)
	}
}

func TestS7MemoryFileLoad(t *testing.T) {
	dir := t.TempDir()
	memoryFile := filepath.Join(dir, "s7-memory.yaml")
	memoryYAML := `blocks:
  - area: DB
    db: 1
    size: 64
    values:
      - { offset: 0, type: float32, value: 12.5 }
      - { offset: 4, type: int16, value: 100 }
  - area: M
    size: 16
    access: readonly
    values:
      - { offset: 0, bit: 0, type: bool, value: true }
`
	if err := os.WriteFile(memoryFile, []byte(memoryYAML), 0o644); err != nil {
		t.Fatalf("写入内存文件失败: %v", err)
	}
	cfgPath := filepath.Join(dir, "protomock.yaml")
	cfgYAML := `version: 2
admin:
  host: 127.0.0.1
  admin_port: 3100
projects:
  - id: demo
    name: 演示项目
    host: 127.0.0.1
    mock_port: 3000
    s7:
      enabled: true
      port: 1102
      memory_file: s7-memory.yaml
    routes: []
`
	if err := os.WriteFile(cfgPath, []byte(cfgYAML), 0o644); err != nil {
		t.Fatalf("写入配置失败: %v", err)
	}
	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load 失败: %v", err)
	}
	blocks, err := ResolveS7Blocks(dir, cfg.Projects[0].S7)
	if err != nil {
		t.Fatalf("解析内存文件失败: %v", err)
	}
	if len(blocks) != 2 || blocks[0].Area != "DB" || blocks[0].DB != 1 || blocks[1].Access != "readonly" {
		t.Fatalf("内存文件区块解析异常: %+v", blocks)
	}
	if blocks[0].Values[0].Type != "float32" || blocks[0].Values[1].Value != 100 {
		t.Fatalf("内存文件字段解析异常: %+v", blocks[0].Values)
	}

	// memory_file 缺失时 Load 应直接报错
	if err := os.Remove(memoryFile); err != nil {
		t.Fatalf("删除内存文件失败: %v", err)
	}
	if _, err := Load(cfgPath); err == nil || !strings.Contains(err.Error(), "S7 内存文件") {
		t.Fatalf("缺失内存文件应返回明确错误，实际: %v", err)
	}
}
