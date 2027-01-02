package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/515xmmxl/ProtoMock/internal/s7"
)

const (
	defaultS7Port    = 102
	defaultS7PDUSize = 480
	minS7PDUSize     = 240
	maxS7PDUSize     = 960
	maxS7BlockSize   = 65536
	maxS7AddressSpan = 1 << 20
	maxS7TotalSize   = 1 << 20
)

// S7Config 描述项目级西门子 S7 协议服务端模拟配置，与 HTTP 路由、MQTT 相互独立。
type S7Config struct {
	Enabled    bool       `json:"enabled" yaml:"enabled"`
	Port       int        `json:"port" yaml:"port"`
	Rack       int        `json:"rack,omitempty" yaml:"rack,omitempty"`
	Slot       int        `json:"slot,omitempty" yaml:"slot,omitempty"`
	PDUSize    int        `json:"pdu_size,omitempty" yaml:"pdu_size,omitempty"`
	Identity   S7Identity `json:"identity,omitempty" yaml:"identity,omitempty"`
	MemoryFile string     `json:"memory_file,omitempty" yaml:"memory_file,omitempty"`
	Blocks     []S7Block  `json:"blocks,omitempty" yaml:"blocks,omitempty"`
}

// S7Identity 描述 SZL 识别返回的 CPU 标识；当前用于配置持久化与后续扩展。
type S7Identity struct {
	OrderNumber  string `json:"order_number,omitempty" yaml:"order_number,omitempty"`
	ModuleType   string `json:"module_type,omitempty" yaml:"module_type,omitempty"`
	SerialNumber string `json:"serial_number,omitempty" yaml:"serial_number,omitempty"`
}

// S7Block 描述一个模拟内存区块：I/Q/M 区或指定 DB；V 区固定映射为 DB1。
type S7Block struct {
	Area   string    `json:"area" yaml:"area"`
	DB     int       `json:"db,omitempty" yaml:"db,omitempty"`
	Start  int       `json:"start,omitempty" yaml:"start,omitempty"`
	Size   int       `json:"size" yaml:"size"`
	Access string    `json:"access,omitempty" yaml:"access,omitempty"`
	Values []S7Value `json:"values,omitempty" yaml:"values,omitempty"`
}

// S7Value 描述区块内的类型化字段与固定初始值。
type S7Value struct {
	Offset int    `json:"offset" yaml:"offset"`
	Bit    int    `json:"bit,omitempty" yaml:"bit,omitempty"`
	Type   string `json:"type" yaml:"type"`
	Length int    `json:"length,omitempty" yaml:"length,omitempty"`
	Value  any    `json:"value" yaml:"value"`
}

func normalizeS7(project *Project) {
	s := project.S7
	if s == nil {
		return
	}
	if s.Port == 0 {
		s.Port = defaultS7Port
	}
	if s.PDUSize == 0 {
		s.PDUSize = defaultS7PDUSize
	}
	if s.Slot == 0 {
		s.Slot = 1
	}
	s.MemoryFile = strings.TrimSpace(s.MemoryFile)
	s.Identity.OrderNumber = strings.TrimSpace(s.Identity.OrderNumber)
	s.Identity.ModuleType = strings.TrimSpace(s.Identity.ModuleType)
	s.Identity.SerialNumber = strings.TrimSpace(s.Identity.SerialNumber)
	for i := range s.Blocks {
		normalizeS7Block(&s.Blocks[i])
	}
}

func normalizeS7Block(b *S7Block) {
	b.Area = strings.ToUpper(strings.TrimSpace(b.Area))
	b.Access = strings.ToLower(strings.TrimSpace(b.Access))
	if b.Access == "" {
		b.Access = "readwrite"
	}
	for i := range b.Values {
		b.Values[i].Type = s7.NormalizeType(b.Values[i].Type)
	}
}

func validateS7(s *S7Config, projectLabel string) error {
	if s == nil {
		return nil
	}
	prefix := fmt.Sprintf("项目 %q 的 s7", projectLabel)
	if s.Port < 1 || s.Port > 65535 {
		return fmt.Errorf("%s.port 必须在 1-65535 之间: %d", prefix, s.Port)
	}
	if s.Rack < 0 || s.Rack > 7 {
		return fmt.Errorf("%s.rack 必须在 0-7 之间: %d", prefix, s.Rack)
	}
	if s.Slot < 0 || s.Slot > 31 {
		return fmt.Errorf("%s.slot 必须在 0-31 之间: %d", prefix, s.Slot)
	}
	if s.PDUSize < minS7PDUSize || s.PDUSize > maxS7PDUSize {
		return fmt.Errorf("%s.pdu_size 必须在 %d-%d 之间: %d", prefix, minS7PDUSize, maxS7PDUSize, s.PDUSize)
	}
	if len([]byte(s.Identity.OrderNumber)) > 64 || len([]byte(s.Identity.ModuleType)) > 64 || len([]byte(s.Identity.SerialNumber)) > 64 {
		return fmt.Errorf("%s.identity 各字段长度不能超过 64 字节", prefix)
	}
	if s.MemoryFile != "" && len(s.Blocks) > 0 {
		return fmt.Errorf("%s.memory_file 与 blocks 不能同时配置（区块定义只能放在其中一处）", prefix)
	}
	if err := validateS7Blocks(s.Blocks, prefix+".blocks"); err != nil {
		return err
	}
	return nil
}

type s7Span struct {
	start int
	end   int
	label string
}

func validateS7Blocks(blocks []S7Block, label string) error {
	seenBlocks := make(map[string]string, len(blocks))
	total := 0
	for i := range blocks {
		b := &blocks[i]
		bLabel := fmt.Sprintf("%s[%d]", label, i)
		area := strings.ToUpper(strings.TrimSpace(b.Area))
		switch area {
		case "I", "Q", "M":
			if b.DB != 0 {
				return fmt.Errorf("%s：%s 区不能配置 db: %d", bLabel, area, b.DB)
			}
			bLabel = fmt.Sprintf("%s（%s 区）", bLabel, area)
		case "V":
			if b.DB != 0 && b.DB != 1 {
				return fmt.Errorf("%s：V 区固定映射为 DB1，不能配置 db=%d", bLabel, b.DB)
			}
			bLabel = fmt.Sprintf("%s（V 区 / DB1）", bLabel)
		case "DB":
			if b.DB < 1 || b.DB > 65535 {
				return fmt.Errorf("%s：DB 区块的 db 必须在 1-65535 之间: %d", bLabel, b.DB)
			}
			bLabel = fmt.Sprintf("%s（DB%d）", bLabel, b.DB)
		default:
			return fmt.Errorf("%s：不支持的区块区域 %q（可选 I、Q、M、V、DB）", bLabel, b.Area)
		}
		key := area
		if area == "V" {
			key = "DB1"
		}
		if area == "DB" {
			key = fmt.Sprintf("DB%d", b.DB)
		}
		if prev, ok := seenBlocks[key]; ok {
			return fmt.Errorf("%s：内存区块重复定义（已由 %s 定义）", bLabel, prev)
		}
		seenBlocks[key] = bLabel
		if b.Start < 0 {
			return fmt.Errorf("%s：start 不能为负数", bLabel)
		}
		if b.Size < 1 || b.Size > maxS7BlockSize {
			return fmt.Errorf("%s：size 必须在 1-%d 之间: %d", bLabel, maxS7BlockSize, b.Size)
		}
		if b.Start+b.Size > maxS7AddressSpan {
			return fmt.Errorf("%s：start + size 不能超过 %d 字节", bLabel, maxS7AddressSpan)
		}
		total += b.Size
		if total > maxS7TotalSize {
			return fmt.Errorf("%s：所有区块总大小不能超过 %d 字节", label, maxS7TotalSize)
		}
		if b.Access != "readwrite" && b.Access != "readonly" {
			return fmt.Errorf("%s：access 仅支持 readwrite 或 readonly: %q", bLabel, b.Access)
		}
		spans := make([]s7Span, 0, len(b.Values))
		for j := range b.Values {
			v := &b.Values[j]
			vLabel := fmt.Sprintf("%s.values[%d]", bLabel, j)
			v.Type = s7.NormalizeType(v.Type)
			size, err := s7.FieldByteSize(v.Type, v.Length)
			if err != nil {
				return fmt.Errorf("%s: %w", vLabel, err)
			}
			if v.Bit < 0 || v.Bit > 7 {
				return fmt.Errorf("%s：bit 必须在 0-7 之间: %d", vLabel, v.Bit)
			}
			var start, end int
			if v.Type == "bool" {
				if v.Offset < 0 || v.Offset >= b.Size {
					return fmt.Errorf("%s：位字段 offset %d 超出区块大小 %d", vLabel, v.Offset, b.Size)
				}
				start = v.Offset*8 + v.Bit
				end = start + 1
			} else {
				if v.Offset < 0 || v.Offset+size > b.Size {
					return fmt.Errorf("%s：字段 offset %d + 大小 %d 超出区块大小 %d", vLabel, v.Offset, size, b.Size)
				}
				start = v.Offset * 8
				end = (v.Offset + size) * 8
			}
			for _, span := range spans {
				if span.start < end && start < span.end {
					return fmt.Errorf("%s：字段区间与 %s 重叠", vLabel, span.label)
				}
			}
			spans = append(spans, s7Span{start: start, end: end, label: vLabel})
			if err := s7.ValidateFieldValue(v.Type, v.Length, v.Value); err != nil {
				return fmt.Errorf("%s：初始值非法: %w", vLabel, err)
			}
		}
	}
	return nil
}

// S7MemoryFile 是独立 S7 内存文件的顶层结构（YAML 或 JSON）。
type S7MemoryFile struct {
	Blocks []S7Block `json:"blocks" yaml:"blocks"`
}

// ParseS7MemoryFile 解析并校验独立的 S7 内存文件内容。
func ParseS7MemoryFile(data []byte) ([]S7Block, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, fmt.Errorf("S7 内存文件内容为空")
	}
	var file S7MemoryFile
	if err := yaml.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("解析 S7 内存文件失败: %w", err)
	}
	NormalizeS7Blocks(file.Blocks)
	if err := ValidateS7Blocks(file.Blocks); err != nil {
		return nil, err
	}
	return file.Blocks, nil
}

// NormalizeS7Blocks 按配置规范原地规范化区块定义（区域大写、类型/权限小写并补默认值）。
func NormalizeS7Blocks(blocks []S7Block) {
	for i := range blocks {
		normalizeS7Block(&blocks[i])
	}
}

// ValidateS7Blocks 校验 S7 区块定义是否合法，错误信息可直接展示给用户。
func ValidateS7Blocks(blocks []S7Block) error {
	return validateS7Blocks(blocks, "blocks")
}

// MarshalS7MemoryYAML 将 S7 区块定义编码为 memory_file 标准 YAML 格式。
func MarshalS7MemoryYAML(blocks []S7Block) ([]byte, error) {
	if blocks == nil {
		blocks = []S7Block{}
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(S7MemoryFile{Blocks: blocks}); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// MarshalS7MemoryJSON 将 S7 区块定义编码为 memory_file 标准 JSON 格式。
func MarshalS7MemoryJSON(blocks []S7Block) ([]byte, error) {
	if blocks == nil {
		blocks = []S7Block{}
	}
	data, err := json.MarshalIndent(S7MemoryFile{Blocks: blocks}, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// ResolveS7Blocks 返回项目实际生效的内存区块定义：配置了 memory_file 时从该文件读取，否则使用内联 blocks。
func ResolveS7Blocks(baseDir string, s *S7Config) ([]S7Block, error) {
	if s == nil {
		return nil, nil
	}
	if s.MemoryFile == "" {
		return s.Blocks, nil
	}
	path := s.MemoryFile
	if !filepath.IsAbs(path) {
		path = filepath.Join(baseDir, path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取 S7 内存文件失败（%s）: %w", s.MemoryFile, err)
	}
	blocks, err := ParseS7MemoryFile(data)
	if err != nil {
		return nil, fmt.Errorf("S7 内存文件 %s: %w", s.MemoryFile, err)
	}
	return blocks, nil
}

func validateS7MemoryFiles(cfg *Config, baseDir string) error {
	for i := range cfg.Projects {
		project := &cfg.Projects[i]
		if project.S7 == nil || project.S7.MemoryFile == "" {
			continue
		}
		if _, err := ResolveS7Blocks(baseDir, project.S7); err != nil {
			return fmt.Errorf("项目 %q 的 s7 配置无效: %w", project.Name, err)
		}
	}
	return nil
}
