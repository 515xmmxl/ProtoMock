package s7

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
)

const (
	tpktVersion   = 0x03
	s7ProtocolID  = 0x32
	rosctrJob     = 0x01
	rosctrAckData = 0x03

	cotpCR = 0xE0
	cotpCC = 0xD0
	cotpDR = 0x80
	cotpDT = 0xF0

	funcSetupCommunication = 0xF0
	funcReadVar            = 0x04
	funcWriteVar           = 0x05
	funcReadSZL            = 0x29

	maxTPKTLength = 1 << 20
)

// Identity 描述 SZL 查询时返回的 CPU 标识信息。
type Identity struct {
	OrderNumber  string
	ModuleType   string
	SerialNumber string
}

// Event 描述一次 S7 连接或读写交互，由引擎转换为管理台日志。
type Event struct {
	Type     string
	Remote   string
	Method   string
	Path     string
	Request  string
	Response string
	Message  string
	Status   int
	Matched  bool
}

// Options 是 S7 服务端运行参数。
type Options struct {
	PDUSize  int
	Rack     int
	Slot     int
	Identity Identity
	Store    *Store
	OnEvent  func(Event)
}

type serverRuntime struct {
	pduSize  int
	rack     int
	slot     int
	identity Identity
	store    *Store
	onEvent  func(Event)
}

// Server 是纯 Go 实现的 S7comm 服务端（ISO-on-TCP / TPKT / COTP / S7comm 子集）。
type Server struct {
	rt atomic.Pointer[serverRuntime]

	mu       sync.Mutex
	listener net.Listener
	conns    map[net.Conn]struct{}
	closed   bool
}

// NewServer 创建 S7 服务端，尚未开始监听。
func NewServer(opts Options) *Server {
	s := &Server{conns: make(map[net.Conn]struct{})}
	s.rt.Store(normalizeRuntime(opts))
	return s
}

func normalizeRuntime(opts Options) *serverRuntime {
	pdu := opts.PDUSize
	if pdu <= 0 {
		pdu = 480
	}
	if pdu < 240 {
		pdu = 240
	}
	if pdu > 960 {
		pdu = 960
	}
	return &serverRuntime{
		pduSize:  pdu,
		rack:     opts.Rack,
		slot:     opts.Slot,
		identity: opts.Identity,
		store:    opts.Store,
		onEvent:  opts.OnEvent,
	}
}

// Update 在热重载时替换内存、PDU 大小与标识信息；已建立连接在下一个请求生效。
func (s *Server) Update(opts Options) {
	s.rt.Store(normalizeRuntime(opts))
}

// Snapshot 返回当前内存区块的实时状态。
func (s *Server) Snapshot() []BlockSnapshot {
	rt := s.rt.Load()
	if rt == nil || rt.store == nil {
		return nil
	}
	return rt.store.Snapshot()
}

// SetField 写入当前内存中的字段值，供管理台调试使用。
func (s *Server) SetField(blockIndex, fieldIndex int, value any) (any, error) {
	rt := s.rt.Load()
	if rt == nil || rt.store == nil {
		return nil, errors.New("S7 服务端尚未初始化内存")
	}
	return rt.store.SetField(blockIndex, fieldIndex, value)
}

// Serve 在已创建的 TCP 监听上接受连接，阻塞直到监听关闭。
func (s *Server) Serve(listener net.Listener) error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		_ = listener.Close()
		return net.ErrClosed
	}
	s.listener = listener
	s.mu.Unlock()
	for {
		conn, err := listener.Accept()
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Temporary() {
				continue
			}
			return err
		}
		s.trackConn(conn, true)
		go s.serveConn(conn)
	}
}

// Close 关闭监听与全部已建立连接。
func (s *Server) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	listener := s.listener
	conns := make([]net.Conn, 0, len(s.conns))
	for conn := range s.conns {
		conns = append(conns, conn)
	}
	s.mu.Unlock()
	var err error
	if listener != nil {
		err = listener.Close()
	}
	for _, conn := range conns {
		_ = conn.Close()
	}
	return err
}

func (s *Server) trackConn(conn net.Conn, add bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if add {
		s.conns[conn] = struct{}{}
	} else {
		delete(s.conns, conn)
	}
}

func (s *Server) serveConn(conn net.Conn) {
	remote := conn.RemoteAddr().String()
	defer func() {
		s.trackConn(conn, false)
		_ = conn.Close()
		emit(s.rt.Load(), Event{Type: "disconnect", Remote: remote, Method: "DISCONNECT", Path: remote, Message: "S7 客户端已断开", Status: 200, Matched: true})
	}()
	emit(s.rt.Load(), Event{Type: "connect", Remote: remote, Method: "CONNECT", Path: remote, Message: "S7 客户端已连接", Status: 200, Matched: true})
	for {
		frame, err := readTPKT(conn)
		if err != nil {
			if !errors.Is(err, io.EOF) && !errors.Is(err, net.ErrClosed) {
				emit(s.rt.Load(), Event{Type: "error", Remote: remote, Method: "ERROR", Path: remote, Message: "读取 S7 数据帧失败: " + err.Error(), Status: 400, Matched: false})
			}
			return
		}
		resp, closeConn := s.handleFrame(frame, remote)
		if len(resp) > 0 {
			if err := writeTPKT(conn, resp); err != nil {
				return
			}
		}
		if closeConn {
			return
		}
	}
}

func readTPKT(r io.Reader) ([]byte, error) {
	header := make([]byte, 4)
	if _, err := io.ReadFull(r, header); err != nil {
		return nil, err
	}
	if header[0] != tpktVersion {
		return nil, fmt.Errorf("非法的 TPKT 版本: 0x%02X", header[0])
	}
	length := int(binary.BigEndian.Uint16(header[2:4]))
	if length < 4 || length > maxTPKTLength {
		return nil, fmt.Errorf("非法的 TPKT 长度: %d", length)
	}
	payload := make([]byte, length-4)
	if _, err := io.ReadFull(r, payload); err != nil {
		return nil, err
	}
	return payload, nil
}

func writeTPKT(w io.Writer, payload []byte) error {
	length := 4 + len(payload)
	if length > 65535 {
		return fmt.Errorf("TPKT 帧过长: %d", length)
	}
	header := []byte{tpktVersion, 0x00, byte(length >> 8), byte(length)}
	if _, err := w.Write(header); err != nil {
		return err
	}
	_, err := w.Write(payload)
	return err
}

func (s *Server) handleFrame(frame []byte, remote string) ([]byte, bool) {
	if len(frame) < 2 {
		return nil, false
	}
	headerLen := int(frame[0])
	if headerLen < 1 || 1+headerLen > len(frame) {
		return nil, false
	}
	switch frame[1] {
	case cotpCR:
		return handleCR(frame, s.rt.Load()), false
	case cotpDT:
		payload := frame[1+headerLen:]
		if len(payload) == 0 {
			return nil, false
		}
		resp := s.handleS7(payload, remote)
		if len(resp) == 0 {
			return nil, false
		}
		cotp := make([]byte, 3, 3+len(resp))
		cotp[0], cotp[1], cotp[2] = 0x02, cotpDT, 0x80
		return append(cotp, resp...), false
	case cotpDR:
		return nil, true
	default:
		return nil, false
	}
}

func handleCR(frame []byte, rt *serverRuntime) []byte {
	if len(frame) < 7 {
		return nil
	}
	li := int(frame[0])
	end := 1 + li
	if end > len(frame) {
		end = len(frame)
	}
	clientSrcRef := binary.BigEndian.Uint16(frame[4:6])
	var srcTSAP, dstTSAP []byte
	for off := 7; off+2 <= end; {
		code := frame[off]
		paramLen := int(frame[off+1])
		if off+2+paramLen > end {
			break
		}
		value := frame[off+2 : off+2+paramLen]
		switch code {
		case 0xC1:
			srcTSAP = value
		case 0xC2:
			dstTSAP = value
		}
		off += 2 + paramLen
	}
	if len(dstTSAP) != 2 {
		rack, slot := 0, 1
		if rt != nil {
			rack, slot = rt.rack, rt.slot
		}
		dstTSAP = []byte{0x01, byte((rack << 5) | slot)}
	}
	if len(srcTSAP) != 2 {
		srcTSAP = []byte{0x01, 0x00}
	}
	// CC: 目的引用为客户端的源引用，源 TSAP 为服务端（客户端请求的目的 TSAP），目的 TSAP 为客户端源 TSAP
	cc := []byte{
		0x11, cotpCC,
		0x00, 0x00, // 目的引用（稍后填充客户端源引用）
		0x00, 0x02, // 服务端源引用
		0x00, // class
		0xC0, 0x01, 0x0A,
		0xC1, 0x02, dstTSAP[0], dstTSAP[1],
		0xC2, 0x02, srcTSAP[0], srcTSAP[1],
	}
	binary.BigEndian.PutUint16(cc[2:4], clientSrcRef)
	return cc
}

func (s *Server) handleS7(pdu []byte, remote string) []byte {
	rt := s.rt.Load()
	if rt == nil || rt.store == nil || len(pdu) < 10 {
		return nil
	}
	if pdu[0] != s7ProtocolID || pdu[1] != rosctrJob {
		return nil
	}
	ref := binary.BigEndian.Uint16(pdu[4:6])
	paramLen := int(binary.BigEndian.Uint16(pdu[6:8]))
	dataLen := int(binary.BigEndian.Uint16(pdu[8:10]))
	if paramLen < 0 || dataLen < 0 || 10+paramLen+dataLen > len(pdu) {
		return buildAckData(ref, nil, nil, 0x81, 0x04)
	}
	param := pdu[10 : 10+paramLen]
	data := pdu[10+paramLen : 10+paramLen+dataLen]
	if len(param) == 0 {
		return buildAckData(ref, nil, nil, 0x81, 0x04)
	}
	switch param[0] {
	case funcSetupCommunication:
		return handleSetup(rt, ref, param)
	case funcReadVar:
		return handleRead(rt, ref, param, remote)
	case funcWriteVar:
		return handleWrite(rt, ref, param, data, remote)
	case funcReadSZL:
		return buildAckData(ref, nil, nil, 0x81, 0x04)
	default:
		return buildAckData(ref, nil, nil, 0x81, 0x04)
	}
}

func buildAckData(ref uint16, param, data []byte, errClass, errCode byte) []byte {
	out := make([]byte, 12, 12+len(param)+len(data))
	out[0] = s7ProtocolID
	out[1] = rosctrAckData
	binary.BigEndian.PutUint16(out[4:6], ref)
	binary.BigEndian.PutUint16(out[6:8], uint16(len(param)))
	binary.BigEndian.PutUint16(out[8:10], uint16(len(data)))
	out[10] = errClass
	out[11] = errCode
	out = append(out, param...)
	out = append(out, data...)
	return out
}

func handleSetup(rt *serverRuntime, ref uint16, param []byte) []byte {
	if len(param) < 8 {
		return buildAckData(ref, nil, nil, 0x81, 0x04)
	}
	amqCalling := binary.BigEndian.Uint16(param[2:4])
	amqCalled := binary.BigEndian.Uint16(param[4:6])
	clientPDU := int(binary.BigEndian.Uint16(param[6:8]))
	negotiated := rt.pduSize
	if clientPDU > 0 && clientPDU < negotiated {
		negotiated = clientPDU
	}
	if negotiated < 240 {
		negotiated = 240
	}
	if negotiated > rt.pduSize {
		negotiated = rt.pduSize
	}
	respParam := []byte{
		funcSetupCommunication, 0x00,
		byte(amqCalling >> 8), byte(amqCalling),
		byte(amqCalled >> 8), byte(amqCalled),
		byte(negotiated >> 8), byte(negotiated),
	}
	return buildAckData(ref, respParam, nil, 0, 0)
}

type varSpec struct {
	transportSize byte
	length        int
	db            int
	area          byte
	addrField     uint32
}

func parseVarSpec(item []byte) (varSpec, bool) {
	if len(item) < 12 || item[0] != 0x12 || item[1] != 0x0A || item[2] != 0x10 {
		return varSpec{}, false
	}
	return varSpec{
		transportSize: item[3],
		length:        int(binary.BigEndian.Uint16(item[4:6])),
		db:            int(binary.BigEndian.Uint16(item[6:8])),
		area:          item[8],
		addrField:     uint32(item[9])<<16 | uint32(item[10])<<8 | uint32(item[11]),
	}, true
}

func elementSize(ts byte) (int, bool) {
	switch ts {
	case 0x02, 0x03: // BYTE / CHAR
		return 1, true
	case 0x04, 0x05, 0x09, 0x0C, 0x0E, 0x0F: // WORD / INT / DATE / S5TIME / COUNTER / TIMER
		return 2, true
	case 0x06, 0x07, 0x08, 0x0A, 0x0B: // DWORD / DINT / REAL / TOD / TIME
		return 4, true
	case 0x0D: // DATE_AND_TIME
		return 8, true
	default:
		return 0, false
	}
}

func handleRead(rt *serverRuntime, ref uint16, param []byte, remote string) []byte {
	if len(param) < 2 {
		return buildAckData(ref, nil, nil, 0x81, 0x04)
	}
	count := int(param[1])
	if count <= 0 || len(param) < 2+count*12 {
		return buildAckData(ref, nil, nil, 0x81, 0x04)
	}
	respParam := []byte{funcReadVar, byte(count)}
	data := make([]byte, 0, count*8)
	specs := make([]string, 0, count)
	var firstErr byte
	for i := 0; i < count; i++ {
		item := param[2+i*12 : 2+(i+1)*12]
		spec, ok := parseVarSpec(item)
		if !ok {
			data = append(data, CodeTypeNotSupported)
			if firstErr == 0 {
				firstErr = CodeTypeNotSupported
			}
			continue
		}
		specs = append(specs, describeSpec(spec))
		if spec.transportSize == 0x01 {
			if spec.length <= 0 {
				data = append(data, CodeOutOfRange)
				if firstErr == 0 {
					firstErr = CodeOutOfRange
				}
				continue
			}
			buf, code := rt.store.ReadBits(spec.area, spec.db, spec.addrField, spec.length)
			if code != CodeSuccess {
				data = append(data, code)
				if firstErr == 0 {
					firstErr = code
				}
				continue
			}
			data = append(data, CodeSuccess, 0x03, byte(spec.length>>8), byte(spec.length))
			data = append(data, buf...)
			continue
		}
		elem, ok := elementSize(spec.transportSize)
		if !ok {
			data = append(data, CodeTypeNotSupported)
			if firstErr == 0 {
				firstErr = CodeTypeNotSupported
			}
			continue
		}
		byteLen := spec.length * elem
		// 响应数据长度字段按位编码且为 uint16，单条读取项最多 8191 字节
		if spec.length <= 0 || byteLen <= 0 || byteLen > 8191 {
			data = append(data, CodeOutOfRange)
			if firstErr == 0 {
				firstErr = CodeOutOfRange
			}
			continue
		}
		buf, code := rt.store.ReadBytes(spec.area, spec.db, int(spec.addrField>>3), byteLen)
		if code != CodeSuccess {
			data = append(data, code)
			if firstErr == 0 {
				firstErr = code
			}
			continue
		}
		bitLen := len(buf) * 8
		data = append(data, CodeSuccess, 0x04, byte(bitLen>>8), byte(bitLen))
		data = append(data, buf...)
	}
	resp := buildAckData(ref, respParam, data, 0, 0)
	status, matched := 200, true
	if firstErr != 0 {
		matched = false
		status = 400
		if firstErr == CodeAccessDenied {
			status = 403
		}
	}
	emit(rt, Event{
		Type: "read", Remote: remote, Method: "READ",
		Path: strings.Join(specs, "; "), Request: strings.Join(specs, ", "),
		Response: truncateHex(data, 160), Message: readWriteMessage("读取", count, firstErr),
		Status: status, Matched: matched,
	})
	return resp
}

func handleWrite(rt *serverRuntime, ref uint16, param, data []byte, remote string) []byte {
	if len(param) < 2 {
		return buildAckData(ref, nil, nil, 0x81, 0x04)
	}
	count := int(param[1])
	if count <= 0 || len(param) < 2+count*12 {
		return buildAckData(ref, nil, nil, 0x81, 0x04)
	}
	payloads := make([][]byte, 0, count)
	offset := 0
	for i := 0; i < count; i++ {
		if offset+4 > len(data) {
			return buildAckData(ref, nil, nil, 0x81, 0x04)
		}
		ts := data[offset+1]
		length := int(binary.BigEndian.Uint16(data[offset+2 : offset+4]))
		offset += 4
		var size int
		switch ts {
		case 0x03, 0x04:
			size = (length + 7) / 8
		case 0x02, 0x09:
			size = length
		default:
			size = (length + 7) / 8
		}
		if size < 0 || offset+size > len(data) {
			return buildAckData(ref, nil, nil, 0x81, 0x04)
		}
		payloads = append(payloads, data[offset:offset+size])
		offset += size
	}
	respParam := []byte{funcWriteVar, byte(count)}
	result := make([]byte, 0, count)
	specs := make([]string, 0, count)
	var firstErr byte
	for i := 0; i < count; i++ {
		item := param[2+i*12 : 2+(i+1)*12]
		spec, ok := parseVarSpec(item)
		if !ok {
			result = append(result, CodeTypeNotSupported)
			if firstErr == 0 {
				firstErr = CodeTypeNotSupported
			}
			continue
		}
		specs = append(specs, describeSpec(spec))
		payload := payloads[i]
		var code byte
		if spec.transportSize == 0x01 {
			bits := spec.length
			if bits <= 0 || len(payload) < (bits+7)/8 {
				code = CodeTypeInconsistent
			} else {
				code = rt.store.WriteBits(spec.area, spec.db, spec.addrField, bits, payload)
			}
		} else {
			elem, ok := elementSize(spec.transportSize)
			if !ok {
				code = CodeTypeNotSupported
			} else {
				byteLen := spec.length * elem
				switch {
				case spec.length <= 0 || byteLen <= 0 || byteLen > maxBlockSize:
					code = CodeOutOfRange
				case len(payload) < byteLen:
					code = CodeTypeInconsistent
				default:
					code = rt.store.WriteBytes(spec.area, spec.db, int(spec.addrField>>3), payload[:byteLen])
				}
			}
		}
		result = append(result, code)
		if code != CodeSuccess && firstErr == 0 {
			firstErr = code
		}
	}
	resp := buildAckData(ref, respParam, result, 0, 0)
	status, matched := 200, true
	if firstErr != 0 {
		matched = false
		status = 400
		if firstErr == CodeAccessDenied {
			status = 403
		}
	}
	emit(rt, Event{
		Type: "write", Remote: remote, Method: "WRITE",
		Path: strings.Join(specs, "; "), Request: truncateHex(data, 160),
		Response: fmt.Sprintf("返回码 %s", formatCodes(result)), Message: readWriteMessage("写入", count, firstErr),
		Status: status, Matched: matched,
	})
	return resp
}

func readWriteMessage(action string, count int, errCode byte) string {
	if errCode == 0 || errCode == CodeSuccess {
		return fmt.Sprintf("%s %d 项成功", action, count)
	}
	return fmt.Sprintf("%s %d 项失败：%s", action, count, codeText(errCode))
}

func formatCodes(codes []byte) string {
	parts := make([]string, len(codes))
	for i, code := range codes {
		parts[i] = fmt.Sprintf("0x%02X", code)
	}
	return strings.Join(parts, ",")
}

func codeText(code byte) string {
	switch code {
	case CodeSuccess:
		return "成功"
	case CodeHardwareError:
		return "硬件错误"
	case CodeAccessDenied:
		return "只读区块禁止写入"
	case CodeOutOfRange:
		return "地址超出已定义区块范围"
	case CodeTypeNotSupported:
		return "不支持的数据类型"
	case CodeTypeInconsistent:
		return "数据类型或长度不一致"
	case CodeObjectNotExist:
		return "DB 或区域不存在"
	default:
		return fmt.Sprintf("未知错误(0x%02X)", code)
	}
}

func describeSpec(spec varSpec) string {
	area := "?"
	switch spec.area {
	case AreaInput:
		area = "I"
	case AreaOutput:
		area = "Q"
	case AreaFlag:
		area = "M"
	case AreaDB:
		area = fmt.Sprintf("DB%d", spec.db)
	}
	byteAddr := spec.addrField >> 3
	bit := spec.addrField & 7
	if spec.transportSize == 0x01 {
		if spec.area == AreaDB {
			return fmt.Sprintf("%s.DBX%d.%d x%d", area, byteAddr, bit, spec.length)
		}
		return fmt.Sprintf("%s%d.%d x%d", area, byteAddr, bit, spec.length)
	}
	elem, ok := elementSize(spec.transportSize)
	if !ok {
		elem = 1
	}
	bytes := spec.length * elem
	switch spec.area {
	case AreaDB:
		return fmt.Sprintf("%s.DBB%d x%d", area, byteAddr, bytes)
	default:
		return fmt.Sprintf("%sB%d x%d", area, byteAddr, bytes)
	}
}

func truncateHex(data []byte, limit int) string {
	text := hex.EncodeToString(data)
	if limit > 0 && len(text) > limit {
		return text[:limit] + "..."
	}
	return text
}

func emit(rt *serverRuntime, ev Event) {
	if rt != nil && rt.onEvent != nil {
		rt.onEvent(ev)
	}
}
