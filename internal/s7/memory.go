package s7

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
)

// S7 协议区域编码（S7ANY 地址中的 area 字节）。
const (
	AreaInput  byte = 0x81 // I / PE 输入区
	AreaOutput byte = 0x82 // Q / PA 输出区
	AreaFlag   byte = 0x83 // M / MK 标志区
	AreaDB     byte = 0x84 // DB 数据块
)

// S7 读取/写入数据项返回码。
const (
	CodeSuccess          byte = 0xFF
	CodeHardwareError    byte = 0x01
	CodeAccessDenied     byte = 0x03
	CodeOutOfRange       byte = 0x05
	CodeTypeNotSupported byte = 0x06
	CodeTypeInconsistent byte = 0x07
	CodeObjectNotExist   byte = 0x0A
)

const maxFieldLength = 1024
const maxBlockSize = 65536

// Field 描述内存区块中的一个类型化字段。
type Field struct {
	Offset int
	Bit    int
	Type   string
	Length int
	Value  any
}

// Block 描述一个可读写的内存区块（I/Q/M 区或某个 DB）。
type Block struct {
	Area     string
	DB       int
	Start    int
	Size     int
	ReadOnly bool
	Fields   []Field
}

type blockKey struct {
	area string
	db   int
}

type memoryBlock struct {
	spec Block
	data []byte
}

// Store 保存全部区块的布局与当前内存数据，支持并发读写。
type Store struct {
	mu     sync.RWMutex
	blocks map[blockKey]*memoryBlock
	order  []blockKey
}

// NormalizeType 将字段类型规范化为小写。
func NormalizeType(typ string) string {
	return strings.ToLower(strings.TrimSpace(typ))
}

// FieldByteSize 返回字段占用的字节数；bool 返回 0（单个位）。不支持的组合返回错误。
func FieldByteSize(typ string, length int) (int, error) {
	switch NormalizeType(typ) {
	case "bool":
		return 0, nil
	case "byte":
		return 1, nil
	case "int16", "uint16":
		return 2, nil
	case "int32", "uint32", "float32":
		return 4, nil
	case "float64":
		return 8, nil
	case "string", "bytes":
		if length < 1 || length > maxFieldLength {
			return 0, fmt.Errorf("类型 %s 的 length 必须在 1-%d 之间: %d", NormalizeType(typ), maxFieldLength, length)
		}
		return length, nil
	default:
		return 0, fmt.Errorf("不支持的数据类型: %s", typ)
	}
}

// ValidateFieldValue 校验字段初始值是否与类型、长度匹配。
func ValidateFieldValue(typ string, length int, value any) error {
	switch NormalizeType(typ) {
	case "bool":
		_, err := toBool(value)
		return err
	case "byte":
		_, err := toUnsigned(value, 8)
		return err
	case "int16":
		_, err := toSigned(value, 16)
		return err
	case "uint16":
		_, err := toUnsigned(value, 16)
		return err
	case "int32":
		_, err := toSigned(value, 32)
		return err
	case "uint32":
		_, err := toUnsigned(value, 32)
		return err
	case "float32":
		_, err := toFloat(value, 32)
		return err
	case "float64":
		_, err := toFloat(value, 64)
		return err
	case "string":
		if _, err := FieldByteSize("string", length); err != nil {
			return err
		}
		s, err := toString(value)
		if err != nil {
			return err
		}
		if len([]byte(s)) > length {
			return fmt.Errorf("字符串按 UTF-8 编码后的长度 %d 超过配置的 length %d", len([]byte(s)), length)
		}
		return nil
	case "bytes":
		if _, err := FieldByteSize("bytes", length); err != nil {
			return err
		}
		b, err := parseHexBytes(value)
		if err != nil {
			return err
		}
		if len(b) > length {
			return fmt.Errorf("字节数据长度 %d 超过配置的 length %d", len(b), length)
		}
		return nil
	default:
		_, err := FieldByteSize(typ, length)
		return err
	}
}

func canonicalArea(area string, db int) (string, int, error) {
	switch strings.ToUpper(strings.TrimSpace(area)) {
	case "I", "PE":
		return "I", 0, nil
	case "Q", "PA":
		return "Q", 0, nil
	case "M", "MK":
		return "M", 0, nil
	case "V":
		if db != 0 && db != 1 {
			return "", 0, fmt.Errorf("V 区固定映射为 DB1，不能指定 db=%d", db)
		}
		return "DB", 1, nil
	case "DB":
		if db < 1 || db > 65535 {
			return "", 0, fmt.Errorf("DB 区块的 db 必须在 1-65535 之间: %d", db)
		}
		return "DB", db, nil
	default:
		return "", 0, fmt.Errorf("不支持的区块区域: %s（可选 I、Q、M、V、DB）", area)
	}
}

func validateFieldGeometry(f Field, blockSize int) error {
	typ := NormalizeType(f.Type)
	size, err := FieldByteSize(typ, f.Length)
	if err != nil {
		return err
	}
	if typ == "bool" {
		if f.Offset < 0 || f.Offset >= blockSize {
			return fmt.Errorf("位字段 offset %d 超出区块大小 %d", f.Offset, blockSize)
		}
		if f.Bit < 0 || f.Bit > 7 {
			return fmt.Errorf("位字段 bit 必须在 0-7 之间: %d", f.Bit)
		}
		return nil
	}
	if f.Offset < 0 || f.Offset+size > blockSize {
		return fmt.Errorf("字段 offset %d + 大小 %d 超出区块大小 %d", f.Offset, size, blockSize)
	}
	return nil
}

// NewStore 根据区块定义建立初始内存并编码初始值；区块重叠、字段越界或值非法时返回错误。
func NewStore(blocks []Block) (*Store, error) {
	store := &Store{blocks: make(map[blockKey]*memoryBlock, len(blocks))}
	for i := range blocks {
		b := blocks[i]
		area, db, err := canonicalArea(b.Area, b.DB)
		if err != nil {
			return nil, fmt.Errorf("区块 #%d: %w", i+1, err)
		}
		if b.Size < 1 || b.Size > maxBlockSize {
			return nil, fmt.Errorf("区块 #%d 的 size 必须在 1-%d 之间: %d", i+1, maxBlockSize, b.Size)
		}
		if b.Start < 0 {
			return nil, fmt.Errorf("区块 #%d 的 start 不能为负数", i+1)
		}
		key := blockKey{area: area, db: db}
		if _, exists := store.blocks[key]; exists {
			return nil, fmt.Errorf("区块重复定义: %s", BlockLabel(area, db))
		}
		data := make([]byte, b.Size)
		fields := make([]Field, len(b.Fields))
		for j := range b.Fields {
			f := b.Fields[j]
			f.Type = NormalizeType(f.Type)
			if err := validateFieldGeometry(f, b.Size); err != nil {
				return nil, fmt.Errorf("区块 %s 的字段 #%d: %w", BlockLabel(area, db), j+1, err)
			}
			if err := encodeFieldValue(f, data); err != nil {
				return nil, fmt.Errorf("区块 %s 的字段 #%d: %w", BlockLabel(area, db), j+1, err)
			}
			fields[j] = f
		}
		spec := b
		spec.Area = area
		spec.DB = db
		spec.Fields = fields
		store.blocks[key] = &memoryBlock{spec: spec, data: data}
		store.order = append(store.order, key)
	}
	return store, nil
}

// BlockLabel 返回区块的展示名称，例如 DB1、M 区。
func BlockLabel(area string, db int) string {
	if area == "DB" {
		return fmt.Sprintf("DB%d", db)
	}
	return area + " 区"
}

// Snapshot 返回全部区块的实时字段值与地址信息，供管理台展示与编辑。
func (s *Store) Snapshot() []BlockSnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]BlockSnapshot, 0, len(s.order))
	for bi, key := range s.order {
		mb := s.blocks[key]
		block := BlockSnapshot{
			Index:  bi,
			Area:   mb.spec.Area,
			DB:     mb.spec.DB,
			Start:  mb.spec.Start,
			Size:   mb.spec.Size,
			Access: "readwrite",
			Fields: make([]FieldSnapshot, 0, len(mb.spec.Fields)),
		}
		if mb.spec.ReadOnly {
			block.Access = "readonly"
		}
		for fi, f := range mb.spec.Fields {
			value, err := decodeFieldValue(f, mb.data)
			if err != nil {
				value = nil
			}
			block.Fields = append(block.Fields, FieldSnapshot{
				Index:   fi,
				Offset:  f.Offset,
				Bit:     f.Bit,
				Type:    f.Type,
				Length:  f.Length,
				Value:   value,
				Address: FormatAddress(mb.spec, f),
			})
		}
		out = append(out, block)
	}
	return out
}

// SetField 按区块与字段下标写入实时内存值，返回写入后重新解析出的标准值。
func (s *Store) SetField(blockIndex, fieldIndex int, value any) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if blockIndex < 0 || blockIndex >= len(s.order) {
		return nil, fmt.Errorf("区块下标超出范围: %d", blockIndex)
	}
	mb := s.blocks[s.order[blockIndex]]
	if fieldIndex < 0 || fieldIndex >= len(mb.spec.Fields) {
		return nil, fmt.Errorf("字段下标超出范围: %d", fieldIndex)
	}
	f := mb.spec.Fields[fieldIndex]
	f.Value = value
	if err := encodeFieldValue(f, mb.data); err != nil {
		return nil, err
	}
	return decodeFieldValue(f, mb.data)
}

// ReadBytes 从指定区域按字节读取数据。
func (s *Store) ReadBytes(areaCode byte, db, byteAddr, length int) ([]byte, byte) {
	if length <= 0 {
		return nil, CodeOutOfRange
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	mb, code := s.findBlockLocked(areaCode, db)
	if code != CodeSuccess {
		return nil, code
	}
	rel := byteAddr - mb.spec.Start
	if rel < 0 || rel+length > len(mb.data) {
		return nil, CodeOutOfRange
	}
	out := make([]byte, length)
	copy(out, mb.data[rel:rel+length])
	return out, CodeSuccess
}

// WriteBytes 向指定区域按字节写入数据。
func (s *Store) WriteBytes(areaCode byte, db, byteAddr int, data []byte) byte {
	if len(data) == 0 {
		return CodeOutOfRange
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	mb, code := s.findBlockLocked(areaCode, db)
	if code != CodeSuccess {
		return code
	}
	if mb.spec.ReadOnly {
		return CodeAccessDenied
	}
	rel := byteAddr - mb.spec.Start
	if rel < 0 || rel+len(data) > len(mb.data) {
		return CodeOutOfRange
	}
	copy(mb.data[rel:rel+len(data)], data)
	return CodeSuccess
}

// ReadBits 从地址字段指定的字节/位地址开始读取若干位，结果按低位在前打包成字节。
func (s *Store) ReadBits(areaCode byte, db int, addrField uint32, bits int) ([]byte, byte) {
	if bits <= 0 || bits > maxBlockSize*8 {
		return nil, CodeOutOfRange
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	mb, code := s.findBlockLocked(areaCode, db)
	if code != CodeSuccess {
		return nil, code
	}
	byteAddr := int(addrField >> 3)
	bitAddr := int(addrField & 7)
	startBit := (byteAddr-mb.spec.Start)*8 + bitAddr
	if startBit < 0 || startBit+bits > len(mb.data)*8 {
		return nil, CodeOutOfRange
	}
	out := make([]byte, (bits+7)/8)
	for i := 0; i < bits; i++ {
		pos := startBit + i
		if mb.data[pos/8]&(1<<uint(pos%8)) != 0 {
			out[i/8] |= 1 << uint(i%8)
		}
	}
	return out, CodeSuccess
}

// WriteBits 从地址字段指定的字节/位地址开始写入若干位，数据按低位在前打包。
func (s *Store) WriteBits(areaCode byte, db int, addrField uint32, bits int, data []byte) byte {
	if bits <= 0 || bits > maxBlockSize*8 || len(data) < (bits+7)/8 {
		return CodeOutOfRange
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	mb, code := s.findBlockLocked(areaCode, db)
	if code != CodeSuccess {
		return code
	}
	if mb.spec.ReadOnly {
		return CodeAccessDenied
	}
	byteAddr := int(addrField >> 3)
	bitAddr := int(addrField & 7)
	startBit := (byteAddr-mb.spec.Start)*8 + bitAddr
	if startBit < 0 || startBit+bits > len(mb.data)*8 {
		return CodeOutOfRange
	}
	for i := 0; i < bits; i++ {
		pos := startBit + i
		mask := byte(1 << uint(pos%8))
		if data[i/8]&(1<<uint(i%8)) != 0 {
			mb.data[pos/8] |= mask
		} else {
			mb.data[pos/8] &^= mask
		}
	}
	return CodeSuccess
}

func (s *Store) findBlockLocked(areaCode byte, db int) (*memoryBlock, byte) {
	var area string
	switch areaCode {
	case AreaInput:
		area = "I"
		db = 0
	case AreaOutput:
		area = "Q"
		db = 0
	case AreaFlag:
		area = "M"
		db = 0
	case AreaDB:
		area = "DB"
		if db < 1 || db > 65535 {
			return nil, CodeObjectNotExist
		}
	default:
		return nil, CodeOutOfRange
	}
	mb, ok := s.blocks[blockKey{area: area, db: db}]
	if !ok {
		if area == "DB" {
			return nil, CodeObjectNotExist
		}
		return nil, CodeOutOfRange
	}
	return mb, CodeSuccess
}

// FormatAddress 返回字段在 S7 地址表示法下的地址，例如 DB1.DBD0、M0.0、IW2。
func FormatAddress(block Block, f Field) string {
	addr := block.Start + f.Offset
	typ := NormalizeType(f.Type)
	size, _ := FieldByteSize(typ, f.Length)
	prefix := block.Area
	if block.Area == "DB" {
		prefix = fmt.Sprintf("DB%d.", block.DB)
	}
	if typ == "bool" {
		if block.Area == "DB" {
			return fmt.Sprintf("%sDBX%d.%d", prefix, addr, f.Bit)
		}
		return fmt.Sprintf("%s%d.%d", prefix, addr, f.Bit)
	}
	var code string
	switch {
	case typ == "string" || typ == "bytes":
		return fmt.Sprintf("%sDBB%d[%d]", prefix, addr, f.Length)
	case size == 1:
		code = "B"
	case size == 2:
		code = "W"
	default:
		code = "D"
	}
	if block.Area == "DB" {
		return fmt.Sprintf("%sDB%s%d", prefix, code, addr)
	}
	return fmt.Sprintf("%s%s%d", prefix, code, addr)
}

func encodeFieldValue(f Field, data []byte) error {
	typ := NormalizeType(f.Type)
	offset := f.Offset
	size, err := FieldByteSize(typ, f.Length)
	if err != nil {
		return err
	}
	if typ == "bool" {
		if offset < 0 || offset >= len(data) || f.Bit < 0 || f.Bit > 7 {
			return fmt.Errorf("位字段地址超出区块范围")
		}
		val, err := toBool(f.Value)
		if err != nil {
			return err
		}
		mask := byte(1 << uint(f.Bit))
		if val {
			data[offset] |= mask
		} else {
			data[offset] &^= mask
		}
		return nil
	}
	if offset < 0 || offset+size > len(data) {
		return fmt.Errorf("字段地址超出区块范围")
	}
	switch typ {
	case "byte":
		v, err := toUnsigned(f.Value, 8)
		if err != nil {
			return err
		}
		data[offset] = byte(v)
	case "int16":
		v, err := toSigned(f.Value, 16)
		if err != nil {
			return err
		}
		binary.BigEndian.PutUint16(data[offset:], uint16(int16(v)))
	case "uint16":
		v, err := toUnsigned(f.Value, 16)
		if err != nil {
			return err
		}
		binary.BigEndian.PutUint16(data[offset:], uint16(v))
	case "int32":
		v, err := toSigned(f.Value, 32)
		if err != nil {
			return err
		}
		binary.BigEndian.PutUint32(data[offset:], uint32(int32(v)))
	case "uint32":
		v, err := toUnsigned(f.Value, 32)
		if err != nil {
			return err
		}
		binary.BigEndian.PutUint32(data[offset:], uint32(v))
	case "float32":
		v, err := toFloat(f.Value, 32)
		if err != nil {
			return err
		}
		binary.BigEndian.PutUint32(data[offset:], math.Float32bits(float32(v)))
	case "float64":
		v, err := toFloat(f.Value, 64)
		if err != nil {
			return err
		}
		binary.BigEndian.PutUint64(data[offset:], math.Float64bits(v))
	case "string":
		s, err := toString(f.Value)
		if err != nil {
			return err
		}
		raw := []byte(s)
		if len(raw) > size {
			return fmt.Errorf("字符串按 UTF-8 编码后的长度 %d 超过配置的 length %d", len(raw), size)
		}
		for i := 0; i < size; i++ {
			data[offset+i] = 0
		}
		copy(data[offset:offset+size], raw)
	case "bytes":
		b, err := parseHexBytes(f.Value)
		if err != nil {
			return err
		}
		if len(b) > size {
			return fmt.Errorf("字节数据长度 %d 超过配置的 length %d", len(b), size)
		}
		for i := 0; i < size; i++ {
			data[offset+i] = 0
		}
		copy(data[offset:offset+size], b)
	}
	return nil
}

func decodeFieldValue(f Field, data []byte) (any, error) {
	typ := NormalizeType(f.Type)
	size, err := FieldByteSize(typ, f.Length)
	if err != nil {
		return nil, err
	}
	offset := f.Offset
	if typ == "bool" {
		if offset < 0 || offset >= len(data) || f.Bit < 0 || f.Bit > 7 {
			return nil, fmt.Errorf("位字段地址超出区块范围")
		}
		return data[offset]&(1<<uint(f.Bit)) != 0, nil
	}
	if offset < 0 || offset+size > len(data) {
		return nil, fmt.Errorf("字段地址超出区块范围")
	}
	buf := data[offset : offset+size]
	switch typ {
	case "byte":
		return int(buf[0]), nil
	case "int16":
		return int(int16(binary.BigEndian.Uint16(buf))), nil
	case "uint16":
		return int(binary.BigEndian.Uint16(buf)), nil
	case "int32":
		return int(int32(binary.BigEndian.Uint32(buf))), nil
	case "uint32":
		return binary.BigEndian.Uint32(buf), nil
	case "float32":
		return math.Float32frombits(binary.BigEndian.Uint32(buf)), nil
	case "float64":
		return math.Float64frombits(binary.BigEndian.Uint64(buf)), nil
	case "string":
		text := string(buf)
		if idx := strings.IndexByte(text, 0); idx >= 0 {
			text = text[:idx]
		}
		return text, nil
	case "bytes":
		return hex.EncodeToString(buf), nil
	}
	return nil, fmt.Errorf("不支持的数据类型: %s", typ)
}

func toBool(v any) (bool, error) {
	switch x := v.(type) {
	case bool:
		return x, nil
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case "true", "1", "on", "yes":
			return true, nil
		case "false", "0", "off", "no", "":
			return false, nil
		}
	case int:
		return x != 0, nil
	case int64:
		return x != 0, nil
	case float64:
		return x != 0, nil
	}
	return false, fmt.Errorf("无法将 %v 解析为布尔值", v)
}

func toSigned(v any, bits int) (int64, error) {
	var n int64
	switch x := v.(type) {
	case int:
		n = int64(x)
	case int8:
		n = int64(x)
	case int16:
		n = int64(x)
	case int32:
		n = int64(x)
	case int64:
		n = x
	case uint:
		if uint64(x) > math.MaxInt64 {
			return 0, fmt.Errorf("数值超出 int%d 范围", bits)
		}
		n = int64(x)
	case uint8:
		n = int64(x)
	case uint16:
		n = int64(x)
	case uint32:
		n = int64(x)
	case uint64:
		if x > math.MaxInt64 {
			return 0, fmt.Errorf("数值超出 int%d 范围", bits)
		}
		n = int64(x)
	case float32:
		if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) || math.Trunc(float64(x)) != float64(x) {
			return 0, fmt.Errorf("数值必须为整数: %v", x)
		}
		n = int64(x)
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) || math.Trunc(x) != x {
			return 0, fmt.Errorf("数值必须为整数: %v", x)
		}
		n = int64(x)
	case string:
		parsed, err := strconv.ParseInt(strings.TrimSpace(x), 0, 64)
		if err != nil {
			return 0, fmt.Errorf("无法解析整数: %q", x)
		}
		n = parsed
	default:
		return 0, fmt.Errorf("无法解析整数: %v", v)
	}
	// 使用 int64 边界时避免 1<<63 溢出
	if bits < 64 {
		min := -(int64(1) << uint(bits-1))
		max := (int64(1) << uint(bits-1)) - 1
		if n < min || n > max {
			return 0, fmt.Errorf("数值 %d 超出 int%d 范围（%d ~ %d）", n, bits, min, max)
		}
	}
	return n, nil
}

func toUnsigned(v any, bits int) (uint64, error) {
	var n uint64
	switch x := v.(type) {
	case int:
		if x < 0 {
			return 0, fmt.Errorf("数值不能为负数: %d", x)
		}
		n = uint64(x)
	case int8:
		if x < 0 {
			return 0, fmt.Errorf("数值不能为负数: %d", x)
		}
		n = uint64(x)
	case int16:
		if x < 0 {
			return 0, fmt.Errorf("数值不能为负数: %d", x)
		}
		n = uint64(x)
	case int32:
		if x < 0 {
			return 0, fmt.Errorf("数值不能为负数: %d", x)
		}
		n = uint64(x)
	case int64:
		if x < 0 {
			return 0, fmt.Errorf("数值不能为负数: %d", x)
		}
		n = uint64(x)
	case uint:
		n = uint64(x)
	case uint8:
		n = uint64(x)
	case uint16:
		n = uint64(x)
	case uint32:
		n = uint64(x)
	case uint64:
		n = x
	case float32:
		f := float64(x)
		if math.IsNaN(f) || math.IsInf(f, 0) || f < 0 || math.Trunc(f) != f {
			return 0, fmt.Errorf("数值必须为非负整数: %v", x)
		}
		n = uint64(f)
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) || x < 0 || math.Trunc(x) != x {
			return 0, fmt.Errorf("数值必须为非负整数: %v", x)
		}
		n = uint64(x)
	case string:
		trimmed := strings.TrimSpace(x)
		parsed, err := strconv.ParseUint(trimmed, 0, 64)
		if err != nil {
			return 0, fmt.Errorf("无法解析非负整数: %q", x)
		}
		n = parsed
	default:
		return 0, fmt.Errorf("无法解析非负整数: %v", v)
	}
	if bits < 64 {
		max := (uint64(1) << uint(bits)) - 1
		if n > max {
			return 0, fmt.Errorf("数值 %d 超出 uint%d 范围（0 ~ %d）", n, bits, max)
		}
	}
	return n, nil
}

func toFloat(v any, bits int) (float64, error) {
	var f float64
	switch x := v.(type) {
	case float32:
		f = float64(x)
	case float64:
		f = x
	case int:
		f = float64(x)
	case int8:
		f = float64(x)
	case int16:
		f = float64(x)
	case int32:
		f = float64(x)
	case int64:
		f = float64(x)
	case uint:
		f = float64(x)
	case uint8:
		f = float64(x)
	case uint16:
		f = float64(x)
	case uint32:
		f = float64(x)
	case uint64:
		f = float64(x)
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(x), bits)
		if err != nil {
			return 0, fmt.Errorf("无法解析浮点数: %q", x)
		}
		f = parsed
	default:
		return 0, fmt.Errorf("无法解析浮点数: %v", v)
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, fmt.Errorf("浮点数不能为 NaN 或无穷大")
	}
	if bits == 32 && math.Abs(f) > math.MaxFloat32 {
		return 0, fmt.Errorf("数值超出 float32 范围: %v", f)
	}
	return f, nil
}

func toString(v any) (string, error) {
	switch x := v.(type) {
	case string:
		return x, nil
	case nil:
		return "", nil
	case []byte:
		return string(x), nil
	default:
		return "", fmt.Errorf("字符串字段的值必须是字符串: %v", v)
	}
}

func parseHexBytes(v any) ([]byte, error) {
	switch x := v.(type) {
	case nil:
		return nil, nil
	case string:
		cleaned := strings.NewReplacer(" ", "", "\t", "", "\n", "", "\r", "", "0x", "", "0X", "").Replace(strings.TrimSpace(x))
		if cleaned == "" {
			return nil, nil
		}
		if len(cleaned)%2 != 0 {
			return nil, fmt.Errorf("十六进制字节数据长度必须为偶数: %q", x)
		}
		b, err := hex.DecodeString(cleaned)
		if err != nil {
			return nil, fmt.Errorf("十六进制字节数据非法: %v", err)
		}
		return b, nil
	case []byte:
		return x, nil
	default:
		return nil, fmt.Errorf("bytes 字段的值必须是十六进制字符串: %v", v)
	}
}

// BlockSnapshot 是管理台查看的单个区块实时状态。
type BlockSnapshot struct {
	Index  int             `json:"index"`
	Area   string          `json:"area"`
	DB     int             `json:"db,omitempty"`
	Start  int             `json:"start"`
	Size   int             `json:"size"`
	Access string          `json:"access"`
	Fields []FieldSnapshot `json:"fields"`
}

// FieldSnapshot 是管理台查看的单个字段实时值。
type FieldSnapshot struct {
	Index   int    `json:"index"`
	Offset  int    `json:"offset"`
	Bit     int    `json:"bit,omitempty"`
	Type    string `json:"type"`
	Length  int    `json:"length,omitempty"`
	Value   any    `json:"value"`
	Address string `json:"address"`
}
