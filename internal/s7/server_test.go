package s7

import (
	"encoding/binary"
	"encoding/hex"
	"math"
	"net"
	"testing"
	"time"
)

func TestStoreInitialValuesAndSnapshot(t *testing.T) {
	store, err := NewStore([]Block{
		{Area: "I", Size: 16, Fields: []Field{
			{Offset: 0, Bit: 0, Type: "bool", Value: true},
			{Offset: 1, Type: "byte", Value: 0x7F},
			{Offset: 2, Type: "int16", Value: -2},
			{Offset: 4, Type: "uint16", Value: 1000},
		}},
		{Area: "Q", Size: 8, ReadOnly: true, Fields: []Field{{Offset: 0, Type: "byte", Value: 1}}},
		{Area: "M", Size: 32, Fields: []Field{
			{Offset: 0, Bit: 3, Type: "bool", Value: true},
			{Offset: 4, Type: "float32", Value: 12.5},
			{Offset: 8, Type: "string", Length: 8, Value: "MOCK"},
		}},
		{Area: "V", Size: 64, Fields: []Field{
			{Offset: 0, Type: "float32", Value: 12.5},
			{Offset: 4, Type: "int16", Value: 100},
			{Offset: 6, Bit: 0, Type: "bool", Value: false},
			{Offset: 8, Type: "bytes", Length: 4, Value: "deadbeef"},
		}},
		{Area: "DB", DB: 2, Size: 16, Fields: []Field{{Offset: 0, Type: "float64", Value: 3.25}}},
	})
	if err != nil {
		t.Fatalf("NewStore 失败: %v", err)
	}

	// I 区字节布局校验：位 + 字节 + 大端 int16 + 大端 uint16
	got, code := store.ReadBytes(AreaInput, 0, 0, 6)
	if code != CodeSuccess {
		t.Fatalf("读取 I 区失败: 0x%02X", code)
	}
	want := []byte{0x01, 0x7F, 0xFF, 0xFE, 0x03, 0xE8}
	if hex.EncodeToString(got) != hex.EncodeToString(want) {
		t.Fatalf("I 区初始字节 = %x，期望 %x", got, want)
	}

	// M 区浮点与字符串
	mFloat, code := store.ReadBytes(AreaFlag, 0, 4, 4)
	if code != CodeSuccess || math.Float32frombits(binary.BigEndian.Uint32(mFloat)) != 12.5 {
		t.Fatalf("M 区浮点读取错误: code=0x%02X bytes=%x", code, mFloat)
	}
	mText, code := store.ReadBytes(AreaFlag, 0, 8, 8)
	if code != CodeSuccess || string(mText[:4]) != "MOCK" || mText[4] != 0 {
		t.Fatalf("M 区字符串读取错误: code=0x%02X bytes=%x", code, mText)
	}

	// V 区映射 DB1；位写入与只读拒绝
	bit, code := store.ReadBits(AreaDB, 1, 6*8+0, 1)
	if code != CodeSuccess || bit[0] != 0 {
		t.Fatalf("V 区位读取错误: code=0x%02X data=%x", code, bit)
	}
	if code := store.WriteBits(AreaDB, 1, 6*8+0, 1, []byte{1}); code != CodeSuccess {
		t.Fatalf("写入 DB1 位失败: 0x%02X", code)
	}
	bit, _ = store.ReadBits(AreaDB, 1, 6*8+0, 1)
	if bit[0] != 1 {
		t.Fatalf("写入后位值应为 1，实际 %x", bit)
	}
	if code := store.WriteBytes(AreaOutput, 0, 0, []byte{9}); code != CodeAccessDenied {
		t.Fatalf("只读区块写入应返回拒绝，实际 0x%02X", code)
	}
	if _, code := store.ReadBytes(AreaDB, 9, 0, 1); code != CodeObjectNotExist {
		t.Fatalf("不存在的 DB 应返回对象不存在，实际 0x%02X", code)
	}
	if _, code := store.ReadBytes(AreaDB, 1, 60, 8); code != CodeOutOfRange {
		t.Fatalf("越界读取应返回超出范围，实际 0x%02X", code)
	}

	// SetField 规范化返回值
	val, err := store.SetField(3, 0, "2.5")
	if err != nil {
		t.Fatalf("SetField 失败: %v", err)
	}
	if f, ok := val.(float32); !ok || f != 2.5 {
		t.Fatalf("SetField 返回值 = %#v，期望 float32(2.5)", val)
	}

	snap := store.Snapshot()
	if len(snap) != 5 {
		t.Fatalf("快照区块数 = %d，期望 5", len(snap))
	}
	if snap[3].Area != "DB" || snap[3].DB != 1 {
		t.Fatalf("V 区应规范化为 DB1，实际 %s %d", snap[3].Area, snap[3].DB)
	}
	addresses := map[string]bool{}
	for _, field := range snap[3].Fields {
		addresses[field.Address] = true
	}
	for _, wantAddr := range []string{"DB1.DBD0", "DB1.DBW4", "DB1.DBX6.0", "DB1.DBB8[4]"} {
		if !addresses[wantAddr] {
			t.Fatalf("缺少地址 %s，实际 %v", wantAddr, addresses)
		}
	}
	if snap[1].Access != "readonly" {
		t.Fatalf("Q 区 access 应为 readonly，实际 %s", snap[1].Access)
	}
}

func TestStoreValidationErrors(t *testing.T) {
	cases := []struct {
		name   string
		blocks []Block
	}{
		{"重复区块", []Block{{Area: "M", Size: 8}, {Area: "M", Size: 4}}},
		{"V 与 DB1 冲突", []Block{{Area: "V", Size: 8}, {Area: "DB", DB: 1, Size: 8}}},
		{"字段越界", []Block{{Area: "DB", DB: 1, Size: 4, Fields: []Field{{Offset: 2, Type: "float32", Value: 1}}}}},
		{"位越界", []Block{{Area: "M", Size: 4, Fields: []Field{{Offset: 0, Bit: 8, Type: "bool", Value: true}}}}},
		{"值类型非法", []Block{{Area: "M", Size: 4, Fields: []Field{{Offset: 0, Type: "byte", Value: 300}}}}},
		{"负整数字段", []Block{{Area: "M", Size: 4, Fields: []Field{{Offset: 0, Type: "uint16", Value: -1}}}}},
		{"字符串超长", []Block{{Area: "M", Size: 16, Fields: []Field{{Offset: 0, Type: "string", Length: 4, Value: "toolong"}}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewStore(tc.blocks); err == nil {
				t.Fatalf("期望校验失败，但成功创建了 Store")
			}
		})
	}
}

func startTestS7Server(t *testing.T, store *Store) (string, *Server) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败: %v", err)
	}
	server := NewServer(Options{PDUSize: 480, Rack: 0, Slot: 1, Store: store})
	go func() {
		_ = server.Serve(listener)
	}()
	t.Cleanup(func() {
		_ = server.Close()
	})
	return listener.Addr().String(), server
}

type testS7Client struct {
	t    *testing.T
	conn net.Conn
	ref  uint16
}

func dialTestS7(t *testing.T, addr string) *testS7Client {
	t.Helper()
	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatalf("连接 S7 服务失败: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	cr := []byte{
		0x11, 0xE0,
		0x00, 0x00,
		0x00, 0x01,
		0x00,
		0xC0, 0x01, 0x0A,
		0xC1, 0x02, 0x01, 0x00,
		0xC2, 0x02, 0x01, 0x02,
	}
	if err := writeTPKT(conn, cr); err != nil {
		t.Fatalf("发送 COTP CR 失败: %v", err)
	}
	resp, err := readTPKT(conn)
	if err != nil {
		t.Fatalf("读取 COTP CC 失败: %v", err)
	}
	if len(resp) < 7 || resp[1] != 0xD0 {
		t.Fatalf("未收到 COTP CC: %x", resp)
	}
	if binary.BigEndian.Uint16(resp[2:4]) != 1 {
		t.Fatalf("COTP 目的引用未回显客户端源引用: %x", resp[:7])
	}
	return &testS7Client{t: t, conn: conn, ref: 1}
}

func (c *testS7Client) sendJob(param, data []byte) []byte {
	c.t.Helper()
	pdu := make([]byte, 10, 10+len(param)+len(data))
	pdu[0] = 0x32
	pdu[1] = 0x01
	binary.BigEndian.PutUint16(pdu[4:6], c.ref)
	binary.BigEndian.PutUint16(pdu[6:8], uint16(len(param)))
	binary.BigEndian.PutUint16(pdu[8:10], uint16(len(data)))
	pdu = append(pdu, param...)
	pdu = append(pdu, data...)
	frame := append([]byte{0x02, 0xF0, 0x80}, pdu...)
	if err := writeTPKT(c.conn, frame); err != nil {
		c.t.Fatalf("发送 S7 PDU 失败: %v", err)
	}
	respFrame, err := readTPKT(c.conn)
	if err != nil {
		c.t.Fatalf("读取 S7 响应失败: %v", err)
	}
	if len(respFrame) < 3+12 || respFrame[1] != 0xF0 {
		c.t.Fatalf("非法的 S7 响应帧: %x", respFrame)
	}
	resp := respFrame[3:]
	if resp[0] != 0x32 || resp[1] != 0x03 {
		c.t.Fatalf("非法的 S7 Ack_Data: %x", resp)
	}
	return resp
}

func parseAck(t *testing.T, resp []byte) (param, data []byte, engErr byte) {
	t.Helper()
	if len(resp) < 12 {
		t.Fatalf("Ack_Data 过短: %x", resp)
	}
	if binary.BigEndian.Uint16(resp[4:6]) != 1 {
		t.Fatalf("PDU 引用未回显: %x", resp[:6])
	}
	paramLen := int(binary.BigEndian.Uint16(resp[6:8]))
	dataLen := int(binary.BigEndian.Uint16(resp[8:10]))
	if 12+paramLen+dataLen > len(resp) {
		t.Fatalf("Ack_Data 长度字段越界")
	}
	return resp[12 : 12+paramLen], resp[12+paramLen : 12+paramLen+dataLen], resp[11]
}

func s7Item(ts byte, length uint16, db int, area byte, addrField uint32) []byte {
	item := make([]byte, 12)
	item[0], item[1], item[2] = 0x12, 0x0A, 0x10
	item[3] = ts
	binary.BigEndian.PutUint16(item[4:6], length)
	binary.BigEndian.PutUint16(item[6:8], uint16(db))
	item[8] = area
	item[9] = byte(addrField >> 16)
	item[10] = byte(addrField >> 8)
	item[11] = byte(addrField)
	return item
}

func buildReadParam(items ...[]byte) []byte {
	param := []byte{0x04, byte(len(items))}
	for _, item := range items {
		param = append(param, item...)
	}
	return param
}

func TestServerSetupReadWrite(t *testing.T) {
	store, err := NewStore([]Block{
		{Area: "M", Size: 32, Fields: []Field{
			{Offset: 0, Bit: 1, Type: "bool", Value: true},
			{Offset: 4, Type: "int32", Value: 123456},
		}},
		{Area: "DB", DB: 1, Size: 32, Fields: []Field{
			{Offset: 0, Type: "float32", Value: 12.5},
			{Offset: 4, Type: "int16", Value: 100},
		}},
		{Area: "Q", Size: 8, ReadOnly: true, Fields: []Field{{Offset: 0, Type: "byte", Value: 7}}},
	})
	if err != nil {
		t.Fatalf("NewStore 失败: %v", err)
	}
	addr, _ := startTestS7Server(t, store)
	client := dialTestS7(t, addr)

	// Setup Communication：客户端请求 960，服务端配置 480，应协商为 480
	setupResp := client.sendJob([]byte{0xF0, 0x00, 0x00, 0x01, 0x00, 0x01, 0x03, 0xC0}, nil)
	param, data, engErr := parseAck(t, setupResp)
	if engErr != 0 || len(data) != 0 || len(param) != 8 || param[0] != 0xF0 {
		t.Fatalf("Setup 响应异常: err=0x%02X param=%x data=%x", engErr, param, data)
	}
	if got := binary.BigEndian.Uint16(param[6:8]); got != 480 {
		t.Fatalf("协商 PDU 长度 = %d，期望 480", got)
	}

	// 读取：DB1.DBB0 4 字节（float32）+ M0.1 位
	readParam := buildReadParam(
		s7Item(0x02, 4, 1, AreaDB, 0),
		s7Item(0x01, 1, 0, AreaFlag, 0*8+1),
	)
	resp := client.sendJob(readParam, nil)
	param, data, engErr = parseAck(t, resp)
	if engErr != 0 || len(param) != 2 || param[0] != 0x04 || param[1] != 2 {
		t.Fatalf("Read 响应参数异常: err=0x%02X param=%x", engErr, param)
	}
	if len(data) < 10 {
		t.Fatalf("Read 响应数据过短: %x", data)
	}
	if data[0] != CodeSuccess || data[1] != 0x04 || binary.BigEndian.Uint16(data[2:4]) != 32 {
		t.Fatalf("第一个读项头异常: %x", data[:4])
	}
	if got := math.Float32frombits(binary.BigEndian.Uint32(data[4:8])); got != 12.5 {
		t.Fatalf("读取浮点值 = %v，期望 12.5", got)
	}
	bitItem := data[8:]
	if bitItem[0] != CodeSuccess || bitItem[1] != 0x03 || binary.BigEndian.Uint16(bitItem[2:4]) != 1 || bitItem[4] != 1 {
		t.Fatalf("位读取响应异常: %x", bitItem)
	}

	// 读取越界与不存在的 DB 应分别返回 0x05 / 0x0A
	resp = client.sendJob(buildReadParam(
		s7Item(0x02, 8, 1, AreaDB, 28*8),
		s7Item(0x02, 1, 9, AreaDB, 0),
	), nil)
	_, data, _ = parseAck(t, resp)
	if len(data) != 2 || data[0] != CodeOutOfRange || data[1] != CodeObjectNotExist {
		t.Fatalf("错误码响应异常: %x", data)
	}

	// 写 DB1.DBD0 = 3.5（字节偏移 0 共 4 字节）
	writeParam := []byte{0x05, 0x01}
	writeParam = append(writeParam, s7Item(0x02, 4, 1, AreaDB, 0)...)
	newBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(newBytes, math.Float32bits(3.5))
	writeData := []byte{0x00, 0x04, 0x00, 0x20}
	writeData = append(writeData, newBytes...)
	resp = client.sendJob(writeParam, writeData)
	param, data, engErr = parseAck(t, resp)
	if engErr != 0 || len(param) != 2 || param[0] != 0x05 || len(data) != 1 || data[0] != CodeSuccess {
		t.Fatalf("Write 响应异常: err=0x%02X param=%x data=%x", engErr, param, data)
	}
	got, code := store.ReadBytes(AreaDB, 1, 0, 4)
	if code != CodeSuccess || math.Float32frombits(binary.BigEndian.Uint32(got)) != 3.5 {
		t.Fatalf("写入后存储值异常: code=0x%02X bytes=%x", code, got)
	}

	// 写入只读 Q 区应被拒绝（0x03）
	writeParam = []byte{0x05, 0x01}
	writeParam = append(writeParam, s7Item(0x02, 1, 0, AreaOutput, 0)...)
	writeData = []byte{0x00, 0x04, 0x00, 0x08, 0x55}
	resp = client.sendJob(writeParam, writeData)
	_, data, _ = parseAck(t, resp)
	if len(data) != 1 || data[0] != CodeAccessDenied {
		t.Fatalf("只读写入应返回 0x03，实际 %x", data)
	}

	// 位写入：写 Q 区以外写 M0.1 = 0
	wParam := []byte{0x05, 0x01}
	wParam = append(wParam, s7Item(0x01, 1, 0, AreaFlag, 0*8+1)...)
	wData := []byte{0x00, 0x04, 0x00, 0x01, 0x00}
	resp = client.sendJob(wParam, wData)
	_, data, _ = parseAck(t, resp)
	if len(data) != 1 || data[0] != CodeSuccess {
		t.Fatalf("位写入失败: %x", data)
	}
	bit, _ := store.ReadBits(AreaFlag, 0, 0*8+1, 1)
	if bit[0] != 0 {
		t.Fatalf("位写入后应为 0，实际 %x", bit)
	}

	// 未知功能码返回 Ack_Data 头部错误 0x81/0x04
	resp = client.sendJob([]byte{0x7F, 0x00}, nil)
	_, _, engErr = parseAck(t, resp)
	if engErr != 0x04 {
		t.Fatalf("未知功能码错误码 = 0x%02X，期望 0x04", engErr)
	}
}

func TestServerUpdateStore(t *testing.T) {
	store1, _ := NewStore([]Block{{Area: "DB", DB: 1, Size: 8, Fields: []Field{{Offset: 0, Type: "int16", Value: 1}}}})
	addr, server := startTestS7Server(t, store1)
	client := dialTestS7(t, addr)
	client.sendJob([]byte{0xF0, 0x00, 0x00, 0x01, 0x00, 0x01, 0x01, 0xE0}, nil)

	store2, _ := NewStore([]Block{{Area: "DB", DB: 1, Size: 8, Fields: []Field{{Offset: 0, Type: "int16", Value: 2}}}})
	server.Update(Options{PDUSize: 480, Store: store2})

	resp := client.sendJob(buildReadParam(s7Item(0x02, 2, 1, AreaDB, 0)), nil)
	_, data, _ := parseAck(t, resp)
	if len(data) != 6 || binary.BigEndian.Uint16(data[4:6]) != 2 {
		t.Fatalf("更新 Store 后读取结果异常: %x", data)
	}
}
