//go:build rtl8720dn_hosttest

package rtl8720dn

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"machine"
	"slices"
	"testing"
	"time"
)

// The tests share the package level RPC buffers, so none of them run in parallel.

type sentMsg struct {
	typ, fid, svc byte
	seq           uint32
	args          []byte
}

// fakeDev plays the module: it records what the host writes and lets a script
// queue frames for the host to read.
type fakeDev struct {
	t         *testing.T
	in        bytes.Buffer
	wire      []byte
	sent      []sentMsg
	onRequest func(m sentMsg)
}

func (d *fakeDev) Read(p []byte) (int, error) {
	if d.in.Len() == 0 {
		return 0, io.EOF
	}
	return d.in.Read(p)
}

func (d *fakeDev) Len() int { return d.in.Len() }

func (d *fakeDev) Write(p []byte) (int, error) {
	d.wire = append(d.wire, p...)
	for len(d.wire) >= frameHeaderLen {
		n := int(binary.LittleEndian.Uint16(d.wire))
		if len(d.wire) < frameHeaderLen+n {
			break
		}
		body := d.wire[frameHeaderLen : frameHeaderLen+n]
		if got, want := computeCRC16(body), binary.LittleEndian.Uint16(d.wire[2:]); got != want {
			d.t.Errorf("host sent bad CRC %04x, want %04x", got, want)
		}
		m := sentMsg{typ: body[0], fid: body[1], svc: body[2], seq: binary.LittleEndian.Uint32(body[4:]), args: append([]byte(nil), body[8:]...)}
		d.sent = append(d.sent, m)
		d.wire = d.wire[frameHeaderLen+n:]
		if m.typ == msgInvocation && d.onRequest != nil {
			d.onRequest(m)
		}
	}
	return len(p), nil
}

func (d *fakeDev) push(frames ...[]byte) {
	for _, f := range frames {
		d.in.Write(f)
	}
}

func newBLETestDevice(t *testing.T) (*rtl8720dn, *fakeDev) {
	d := &fakeDev{t: t}
	r := &rtl8720dn{uart: &machine.UART{Reader: d, Writer: d}, powered: true}
	return r, d
}

func frame(typ, fid, svc byte, seq uint32, args ...[]byte) []byte {
	body := []byte{typ, fid, svc, xVersion, 0, 0, 0, 0}
	binary.LittleEndian.PutUint32(body[4:], seq)
	for _, a := range args {
		body = append(body, a...)
	}
	out := make([]byte, 4, 4+len(body))
	binary.LittleEndian.PutUint16(out, uint16(len(body)))
	binary.LittleEndian.PutUint16(out[2:], computeCRC16(body))
	return append(out, body...)
}

func u32b(v uint32) []byte { return binary.LittleEndian.AppendUint32(nil, v) }
func u16b(v uint16) []byte { return binary.LittleEndian.AppendUint16(nil, v) }
func bin(b []byte) []byte  { return append(u32b(uint32(len(b))), b...) }

func scanInfoFixture(wide bool, addr [6]byte, addrType, advType uint8, rssi int8, ad []byte) []byte {
	var b []byte
	if wide {
		b = make([]byte, scanInfoLenWide)
		copy(b, addr[:])
		b[8], b[12], b[16], b[17] = addrType, advType, byte(rssi), byte(len(ad))
		copy(b[18:], ad)
		return b
	}
	b = make([]byte, scanInfoLenShort)
	copy(b, addr[:])
	b[6], b[7], b[8], b[9] = addrType, advType, byte(rssi), byte(len(ad))
	copy(b[10:], ad)
	return b
}

func scanCall(seq uint32, info []byte) []byte {
	return frame(msgInvocation, krpc_ble_callback_rpc_ble_gap_callback_id, krpc_ble_callback_service_id, seq, []byte{GAPCallbackScanInfo}, bin(info))
}

func ioMsg(subtype uint16, param [4]byte) []byte {
	b := make([]byte, ioMsgLen)
	binary.LittleEndian.PutUint16(b, 1)
	binary.LittleEndian.PutUint16(b[2:], subtype)
	copy(b[4:], param[:])
	return b
}

// lastReply returns the most recent reply the host wrote.
func (d *fakeDev) lastReply(t *testing.T) sentMsg {
	t.Helper()
	for _, m := range slices.Backward(d.sent) {
		if m.typ == msgReply {
			return m
		}
	}
	t.Fatal("host wrote no reply")
	return sentMsg{}
}

type gapCallbackArgs struct {
	typ  uint8
	data []byte
}

type gattcCallbackArgs struct {
	gattIf, connID uint8
	cb, extra      []byte
}

type gattsCallbackArgs struct {
	gattIf, connID uint8
	index          uint16
	event          RPC_T_SERVICE_CALLBACK_TYPE
	property       uint16
	wantRead       bool
	write          []byte
}

// fakeHandler is a BLECallbackHandler that copies what it gets, since the slices only live during the call.
type fakeHandler struct {
	gapMsgs []([]byte)
	gaps    []gapCallbackArgs
	gattcs  []gattcCallbackArgs
	gatts   []gattsCallbackArgs

	// Values returned by HandleGATTSCallback.
	read   []byte
	result RPC_T_APP_RESULT
	// onCall runs inside every callback, like a handler that is slow or misbehaves.
	onCall func()
}

func (h *fakeHandler) HandleGAPMsg(msg []byte) RPC_T_APP_RESULT {
	h.gapMsgs = append(h.gapMsgs, bytes.Clone(msg))
	h.called()
	return AppResultSuccess
}

func (h *fakeHandler) HandleGAPCallback(cbType uint8, data []byte) RPC_T_APP_RESULT {
	h.gaps = append(h.gaps, gapCallbackArgs{cbType, bytes.Clone(data)})
	h.called()
	return AppResultSuccess
}

func (h *fakeHandler) HandleGATTCCallback(gattIf, connID uint8, cb, extra []byte) RPC_T_APP_RESULT {
	h.gattcs = append(h.gattcs, gattcCallbackArgs{gattIf, connID, bytes.Clone(cb), bytes.Clone(extra)})
	h.called()
	return AppResultSuccess
}

func (h *fakeHandler) HandleGATTSCallback(gattIf, connID uint8, index uint16, event RPC_T_SERVICE_CALLBACK_TYPE, property uint16, wantRead bool, write []byte) ([]byte, RPC_T_APP_RESULT) {
	h.gatts = append(h.gatts, gattsCallbackArgs{gattIf, connID, index, event, property, wantRead, bytes.Clone(write)})
	h.called()
	return h.read, h.result
}

func (h *fakeHandler) called() {
	if h.onCall != nil {
		h.onCall()
	}
}

func newBLETestDeviceWithHandler(t *testing.T) (*rtl8720dn, *fakeDev, *fakeHandler) {
	r, d := newBLETestDevice(t)
	h := &fakeHandler{}
	r.BLE().SetBLECallbackHandler(h)
	return r, d, h
}

func TestRead_ReplyMatchedAcrossInterleavedInvocation(t *testing.T) {
	r, d, h := newBLETestDeviceWithHandler(t)
	r.seq = 5
	d.onRequest = func(m sentMsg) {
		d.push(
			// A reply for another sequence and an invocation arrive first.
			frame(msgReply, m.fid, m.svc, m.seq+100, []byte{0}),
			scanCall(77, scanInfoFixture(true, [6]byte{1, 2, 3, 4, 5, 6}, 1, 0, -40, []byte{2, 1, 6})),
			frame(msgReply, m.fid, m.svc, m.seq, []byte{1}),
		)
	}
	if !r.rpc_ble_init() {
		t.Fatal("rpc_ble_init did not return the matched reply")
	}
	if r.seq != 6 {
		t.Fatalf("seq %d, want 6", r.seq)
	}
	rep := d.lastReply(t)
	if rep.seq != 77 || rep.fid != krpc_ble_callback_rpc_ble_gap_callback_id || rep.svc != krpc_ble_callback_service_id || !bytes.Equal(rep.args, u32b(0)) {
		t.Fatalf("callback reply %+v", rep)
	}
	if len(h.gaps) != 1 || h.gaps[0].typ != GAPCallbackScanInfo {
		t.Fatalf("handler calls %+v", h.gaps)
	}
	var s ScanReport
	if !DecodeScanInfo(h.gaps[0].data, &s) {
		t.Fatal("scan info was not decodable")
	}
	if s.Addr != [6]byte{1, 2, 3, 4, 5, 6} || s.RSSI != -40 || s.AddrType != AddrRandom || !bytes.Equal(s.AD(), []byte{2, 1, 6}) {
		t.Fatalf("scan report %+v", s)
	}
}

func TestRead_BoolReplyIgnoresStalePayload(t *testing.T) {
	r, d := newBLETestDevice(t)
	for i := range payload {
		payload[i] = 0xff
	}
	d.onRequest = func(m sentMsg) { d.push(frame(msgReply, m.fid, m.svc, m.seq, []byte{1})) }
	if !r.rpc_ble_init() {
		t.Fatal("one byte bool reply decoded as false")
	}
	d.onRequest = func(m sentMsg) { d.push(frame(msgReply, m.fid, m.svc, m.seq, []byte{0})) }
	for i := range payload {
		payload[i] = 0xff
	}
	if r.rpc_ble_init() {
		t.Fatal("one byte false reply decoded as true")
	}
}

func TestRead_StrictModeServesBLECallback(t *testing.T) {
	r, d, h := newBLETestDeviceWithHandler(t)
	r.captureRPCErr = true
	d.onRequest = func(m sentMsg) {
		d.push(scanCall(9, scanInfoFixture(false, [6]byte{}, 0, 0, 0, nil)),
			frame(msgReply, m.fid, m.svc, m.seq, u32b(0)))
	}
	r.rpc_wifi_ssl_get_socket(1)
	if r.rpcErr != nil {
		t.Fatal(r.rpcErr)
	}
	if rep := d.lastReply(t); rep.seq != 9 {
		t.Fatalf("callback reply %+v", rep)
	}
	if len(h.gaps) != 1 {
		t.Fatalf("handler calls %d", len(h.gaps))
	}
}

func TestPoll_ServesWithoutPendingCall(t *testing.T) {
	r, d, h := newBLETestDeviceWithHandler(t)
	b := r.BLE()
	if n, err := b.Poll(); n != 0 || err != nil {
		t.Fatalf("idle poll %d %v", n, err)
	}
	d.push(scanCall(1, scanInfoFixture(true, [6]byte{}, 0, 0, 0, nil)), frame(msgReply, 1, 1, 1, u32b(0)))
	n, err := b.Poll()
	if n != 2 || err != nil {
		t.Fatalf("poll %d %v", n, err)
	}
	if d.lastReply(t).seq != 1 {
		t.Fatal("scan callback was not answered")
	}
	if len(h.gaps) != 1 {
		t.Fatalf("handler calls %d, want 1: a reply nobody waits for is not a callback", len(h.gaps))
	}
}

func TestPoll_TransportError(t *testing.T) {
	r, d := newBLETestDevice(t)
	d.in.Write([]byte{9, 0}) // header cut short
	if _, err := r.BLE().Poll(); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("got %v", err)
	}
}

func gattsCall(seq uint32, svc uint8, index uint16, event uint32, property uint16, wantRead bool, write []byte) []byte {
	args := [][]byte{{svc, 0, byte(index), byte(index >> 8)}, u32b(event), u16b(property)}
	if wantRead {
		args = append(args, []byte{0})
	} else {
		args = append(args, []byte{1})
	}
	if write == nil {
		args = append(args, []byte{1})
	} else {
		args = append(args, []byte{0}, bin(write))
	}
	args = append(args, []byte{1})
	return frame(msgInvocation, krpc_ble_callback_rpc_ble_gatts_callback_id, krpc_ble_callback_service_id, seq, args...)
}

func TestGATTS_ReadReplyCarriesReadCBData(t *testing.T) {
	r, d, h := newBLETestDeviceWithHandler(t)
	b := r.BLE()
	for _, tc := range []struct {
		name     string
		read     []byte
		wantRead bool
		want     []byte
	}{
		{"value", []byte{10, 20, 30}, true, append(bin([]byte{10, 20, 30}), u32b(0)...)},
		{"empty value is one zero byte", nil, true, append(bin([]byte{0}), u32b(0)...)},
		{"longest value", bytes.Repeat([]byte{7}, MaxReadReplyLen), true, append(bin(bytes.Repeat([]byte{7}, MaxReadReplyLen)), u32b(0)...)},
		{"longer value is cut", bytes.Repeat([]byte{7}, MaxReadReplyLen+1), true, append(bin(bytes.Repeat([]byte{7}, MaxReadReplyLen)), u32b(0)...)},
		{"not requested", []byte{1}, false, u32b(0)},
	} {
		h.read = tc.read
		d.push(gattsCall(40, 3, 7, uint32(ServiceCBRead), 1, tc.wantRead, nil))
		if _, err := b.Poll(); err != nil {
			t.Fatal(tc.name, err)
		}
		if rep := d.lastReply(t); rep.fid != krpc_ble_callback_rpc_ble_gatts_callback_id || rep.seq != 40 || !bytes.Equal(rep.args, tc.want) {
			t.Fatalf("%s: reply %+v, want % x", tc.name, rep, tc.want)
		}
		got := h.gatts[len(h.gatts)-1]
		if got.gattIf != 3 || got.index != 7 || got.event != ServiceCBRead || got.property != 1 || got.wantRead != tc.wantRead {
			t.Fatalf("%s: handler got %+v", tc.name, got)
		}
	}
}

func TestGATTS_WriteAndCCCD(t *testing.T) {
	r, d, h := newBLETestDeviceWithHandler(t)
	b := r.BLE()
	d.push(
		gattsCall(1, 2, 9, uint32(ServiceCBWrite), uint16(WriteRequest), false, []byte("hi")),
		gattsCall(2, 2, 10, uint32(ServiceCBCCCD), 0x0001, false, nil),
	)
	if n, err := b.Poll(); n != 2 || err != nil {
		t.Fatalf("poll %d %v", n, err)
	}
	if len(h.gatts) != 2 {
		t.Fatalf("handler calls %d", len(h.gatts))
	}
	if w := h.gatts[0]; w.event != ServiceCBWrite || w.index != 9 || w.property != 1 || string(w.write) != "hi" || w.wantRead {
		t.Fatalf("write %+v", w)
	}
	if c := h.gatts[1]; c.event != ServiceCBCCCD || c.index != 10 || c.property != 1 || c.write != nil {
		t.Fatalf("cccd %+v", c)
	}
	for _, m := range d.sent {
		if !bytes.Equal(m.args, u32b(0)) {
			t.Fatalf("reply %+v", m)
		}
	}
}

func TestServerWriteType_PassedRaw(t *testing.T) {
	// T_WRITE_TYPE of the server differs from the client WriteType, so both have to stay distinct.
	if ServerWriteRequest != 0 || ServerWriteCommand != 1 || ServerWriteSignedCommand != 2 || ServerWriteLong != 3 {
		t.Fatal("server write type values changed")
	}
	if uint16(ServerWriteRequest) == uint16(WriteRequest) {
		t.Fatal("server and client write request must not share a value")
	}
	r, d, h := newBLETestDeviceWithHandler(t)
	for i, want := range []ServerWriteType{ServerWriteRequest, ServerWriteCommand, ServerWriteSignedCommand, ServerWriteLong} {
		d.push(gattsCall(uint32(i+1), 2, 9, uint32(ServiceCBWrite), uint16(want), false, []byte{byte(i)}))
	}
	if n, err := r.BLE().Poll(); n != 4 || err != nil {
		t.Fatalf("poll %d %v", n, err)
	}
	for i, w := range h.gatts {
		if got := ServerWriteType(w.property); got != ServerWriteType(i) || w.event != ServiceCBWrite {
			t.Fatalf("write %d: property %d event %d", i, w.property, w.event)
		}
	}
}

func TestGATTS_HandlerResultIsSentToTheModule(t *testing.T) {
	r, d, h := newBLETestDeviceWithHandler(t)
	for _, res := range []RPC_T_APP_RESULT{AppResultInvalidValueSize, AppResultInsufficientResources} {
		h.result = res
		d.push(gattsCall(1, 2, 9, uint32(ServiceCBWrite), 1, false, []byte{1}))
		if _, err := r.BLE().Poll(); err != nil {
			t.Fatal(err)
		}
		if rep := d.lastReply(t); !bytes.Equal(rep.args, u32b(uint32(res))) {
			t.Fatalf("reply % x, want result %#x", rep.args, res)
		}
	}
}

func TestHandler_AbsentOrRemovedAnswersSuccess(t *testing.T) {
	r, d := newBLETestDevice(t)
	b := r.BLE()
	// Unregistering before anything was registered allocates nothing.
	b.SetBLECallbackHandler(nil)
	if r.srv != nil {
		t.Fatal("server allocated by unregistering")
	}
	d.push(
		scanCall(1, scanInfoFixture(true, [6]byte{}, 0, 0, 0, nil)),
		frame(msgInvocation, krpc_ble_callback_rpc_ble_handle_gap_msg_id, krpc_ble_callback_service_id, 2, bin(ioMsg(GAPMsgConnStateChange, [4]byte{}))),
		frame(msgInvocation, krpc_ble_callback_rpc_ble_gattc_callback_id, krpc_ble_callback_service_id, 3, []byte{1, 0}, bin(make([]byte, clientCBLenShort)), bin(nil)),
		gattsCall(4, 1, 2, uint32(ServiceCBRead), 0, true, nil),
		gattsCall(5, 1, 2, uint32(ServiceCBWrite), 1, false, []byte{1}),
	)
	if n, err := b.Poll(); n != 5 || err != nil {
		t.Fatalf("poll %d %v", n, err)
	}
	if len(d.sent) != 5 {
		t.Fatalf("%d replies", len(d.sent))
	}
	for i, m := range d.sent {
		want := u32b(0)
		if i == 3 {
			// The module cannot take an empty read value.
			want = append(bin([]byte{0}), u32b(0)...)
		}
		if !bytes.Equal(m.args, want) {
			t.Fatalf("reply %d: %+v", i, m)
		}
	}

	h := &fakeHandler{}
	b.SetBLECallbackHandler(h)
	d.push(scanCall(6, scanInfoFixture(true, [6]byte{}, 0, 0, 0, nil)))
	b.Poll()
	b.SetBLECallbackHandler(nil)
	d.push(scanCall(7, scanInfoFixture(true, [6]byte{}, 0, 0, 0, nil)))
	b.Poll()
	if len(h.gaps) != 1 {
		t.Fatalf("handler calls %d, want 1", len(h.gaps))
	}
}

func TestHandler_RunsUnderTheDriverLock(t *testing.T) {
	r, d, h := newBLETestDeviceWithHandler(t)
	h.onCall = func() {
		if r.mu.TryLock() {
			r.mu.Unlock()
			t.Error("handler ran without the driver lock")
		}
	}
	d.push(scanCall(1, scanInfoFixture(true, [6]byte{}, 0, 0, 0, nil)))
	if _, err := r.BLE().Poll(); err != nil {
		t.Fatal(err)
	}
	if len(h.gaps) != 1 {
		t.Fatalf("handler calls %d", len(h.gaps))
	}
}

func TestRead_OversizeBLECallbackAnsweredAndDrained(t *testing.T) {
	r, d, h := newBLETestDeviceWithHandler(t)
	big := frame(msgInvocation, krpc_ble_callback_rpc_ble_gattc_callback_id, krpc_ble_callback_service_id, 8, make([]byte, rxBufLen+10))
	d.onRequest = func(m sentMsg) {
		d.push(big, frame(msgReply, m.fid, m.svc, m.seq, []byte{1}))
	}
	if !r.rpc_ble_init() {
		t.Fatal("reply lost after oversize frame")
	}
	if rep := d.lastReply(t); rep.seq != 8 || !bytes.Equal(rep.args, u32b(uint32(AppResultInsufficientResources))) {
		t.Fatalf("reply %+v", rep)
	}
	if len(h.gattcs) != 0 {
		t.Fatal("handler called for a callback that was not stored")
	}
}

func TestRead_UnknownInvocationDroppedWithoutStrict(t *testing.T) {
	r, d := newBLETestDevice(t)
	d.onRequest = func(m sentMsg) {
		d.push(frame(msgInvocation, 1, 0x30, 1), frame(msgOneway, 1, krpc_wifi_callback_service_id, 2, bin([]byte{1})),
			frame(msgReply, m.fid, m.svc, m.seq, []byte{1}))
	}
	if !r.rpc_ble_init() {
		t.Fatal("call failed")
	}
	if len(d.sent) != 1 {
		t.Fatalf("unexpected replies: %+v", d.sent[1:])
	}
}

func TestWiFiCallbacks_MinimalReplies(t *testing.T) {
	r, d := newBLETestDevice(t)
	b := r.BLE()
	d.push(
		frame(msgOneway, krpc_wifi_callback_rpc_wifi_event_callback_id, krpc_wifi_callback_service_id, 1, bin([]byte{1, 2})),
		// rpc_wifi_dns_found(string hostname, binary ipaddr, binary arg @nullable)
		frame(msgInvocation, krpc_wifi_callback_rpc_wifi_dns_found_id, krpc_wifi_callback_service_id, 2,
			bin([]byte("host")), bin([]byte{1, 2, 3, 4}), []byte{1}),
		// rpc_tcp_poll_fn(uint32 func, binary arg, binary tpcb)
		frame(msgInvocation, krpc_wifi_callback_rpc_tcp_poll_fn_id, krpc_wifi_callback_service_id, 3,
			u32b(7), bin([]byte{1}), bin([]byte{2})),
	)
	if n, err := b.Poll(); n != 3 || err != nil {
		t.Fatalf("%d %v", n, err)
	}
	if len(d.sent) != 2 {
		t.Fatalf("%d replies", len(d.sent))
	}
	if d.sent[0].seq != 2 || len(d.sent[0].args) != 0 {
		t.Fatalf("dns_found reply %+v", d.sent[0])
	}
	if d.sent[1].seq != 3 || !bytes.Equal(d.sent[1].args, u32b(0)) {
		t.Fatalf("tcp_poll reply %+v", d.sent[1])
	}
}

func TestDecodeScanInfo(t *testing.T) {
	ad := []byte{2, 1, 6, 5, 9, 'a', 'b', 'c', 'd'}
	for _, wide := range []bool{true, false} {
		var s ScanReport
		if !DecodeScanInfo(scanInfoFixture(wide, [6]byte{6, 5, 4, 3, 2, 1}, 2, 4, -90, ad), &s) {
			t.Fatalf("wide=%t rejected", wide)
		}
		if s.Addr != [6]byte{6, 5, 4, 3, 2, 1} || s.AddrType != AddrPublicIdentity || s.AdvType != AdvTypeScanResponse || s.RSSI != -90 || !bytes.Equal(s.AD(), ad) {
			t.Fatalf("wide=%t: %+v", wide, s)
		}
	}
	var s ScanReport
	if DecodeScanInfo(make([]byte, 40), &s) {
		t.Fatal("odd size accepted")
	}
	bad := scanInfoFixture(true, [6]byte{}, 0, 0, 0, nil)
	bad[17] = 32
	if DecodeScanInfo(bad, &s) {
		t.Fatal("data_len above 31 accepted")
	}
}

func clientCB(wide bool, cbType uint32, union []byte) []byte {
	if wide {
		b := make([]byte, clientCBLenWide)
		binary.LittleEndian.PutUint32(b[4:], cbType)
		copy(b[8:], union)
		return b
	}
	b := make([]byte, clientCBLenShort)
	b[1] = byte(cbType)
	copy(b[4:], union)
	return b
}

func gattcCall(ifID, conn uint8, cb, extra []byte) []byte {
	return frame(msgInvocation, krpc_ble_callback_rpc_ble_gattc_callback_id, krpc_ble_callback_service_id, 3, []byte{ifID, conn}, bin(cb), bin(extra))
}

func TestGATTCCallbacks(t *testing.T) {
	uuid := [16]byte{0xf0, 0xde, 0xbc, 0x9a, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}
	for _, wide := range []bool{true, false} {
		enum := func(v uint32) []byte {
			if wide {
				return u32b(v)
			}
			return []byte{byte(v)}
		}
		resultOff := 2
		if wide {
			resultOff = 4
		}
		charResult := func() []byte {
			u := append([]byte(nil), enum(discCharUUID128)...)
			u = append(u, make([]byte, resultOff-len(u))...)
			u = append(u, u16b(0x10)...)
			u = append(u, u16b(0x1a)...)
			u = append(u, u16b(0x11)...)
			return append(u, uuid[:]...)
		}()
		r, d, h := newBLETestDeviceWithHandler(t)
		d.push(
			gattcCall(1, 0, clientCB(wide, ClientCBDiscoveryState, enum(2)), []byte{0}),
			gattcCall(1, 0, clientCB(wide, ClientCBDiscoveryResult, charResult), []byte{0}),
			gattcCall(1, 0, clientCB(wide, ClientCBWriteResult, append(append(u16b(0), u16b(0x12)...), enum(1)...)), []byte{0}),
			gattcCall(1, 0, clientCB(wide, ClientCBReadResult, append(append(u16b(0), u16b(0x11)...), u16b(2)...)), []byte{7, 8, 9}),
			gattcCall(2, 3, clientCB(wide, ClientCBNotifInd, append(append([]byte{1, 0}, u16b(0x11)...), u16b(3)...)), []byte{4, 5, 6}),
			gattcCall(1, 0, clientCB(wide, ClientCBDisconnect, []byte{4}), []byte{0}),
		)
		if n, err := r.BLE().Poll(); n != 6 || err != nil {
			t.Fatalf("wide=%t poll %d %v", wide, n, err)
		}
		if len(h.gattcs) != 6 {
			t.Fatalf("wide=%t handler calls %d", wide, len(h.gattcs))
		}
		var cbs [6]GATTCCallback
		for i, c := range h.gattcs {
			if !DecodeGATTCCallback(c.cb, c.extra, &cbs[i]) {
				t.Fatalf("wide=%t callback %d rejected", wide, i)
			}
		}
		if c := cbs[0]; c.Type != ClientCBDiscoveryState || c.State != 2 || h.gattcs[0].gattIf != 1 {
			t.Fatalf("wide=%t state %+v", wide, c)
		}
		want := DiscoveryResult{Kind: DiscoveryCharacteristic, DeclHandle: 0x10, Properties: 0x1a, ValueHandle: 0x11, UUID: uuid, UUIDLen: 16}
		if c := cbs[1]; c.Type != ClientCBDiscoveryResult || c.Discovery != want {
			t.Fatalf("wide=%t discovery %+v", wide, c.Discovery)
		}
		if c := cbs[2]; c.Type != ClientCBWriteResult || c.Handle != 0x12 || c.WriteType != WriteRequest || c.Status != 0 {
			t.Fatalf("wide=%t write %+v", wide, c)
		}
		if c := cbs[3]; c.Type != ClientCBReadResult || c.Handle != 0x11 || !bytes.Equal(c.Value, []byte{7, 8}) {
			t.Fatalf("wide=%t read %+v", wide, c)
		}
		if c := cbs[4]; c.Type != ClientCBNotifInd || !c.Notify || c.Handle != 0x11 || !bytes.Equal(c.Value, []byte{4, 5, 6}) || h.gattcs[4].connID != 3 {
			t.Fatalf("wide=%t notif %+v", wide, c)
		}
		if c := cbs[5]; c.Type != ClientCBDisconnect || c.ConnID != 4 {
			t.Fatalf("wide=%t disconnect %+v", wide, c)
		}
	}
}

func TestDecodeGATTCCallback_Rejects(t *testing.T) {
	var c GATTCCallback
	if DecodeGATTCCallback(make([]byte, 30), nil, &c) {
		t.Fatal("odd size accepted")
	}
	if DecodeGATTCCallback(clientCB(true, 99, nil), nil, &c) {
		t.Fatal("unknown callback type accepted")
	}
	if DecodeGATTCCallback(clientCB(false, ClientCBDiscoveryResult, []byte{99}), nil, &c) {
		t.Fatal("discovery result of an unknown kind accepted")
	}
}

func TestDecodeDiscovery(t *testing.T) {
	uuid16 := func(v uint16) [16]byte { return [16]byte{byte(v), byte(v >> 8)} }
	for _, tc := range []struct {
		name string
		typ  uint32
		data []byte
		want DiscoveryResult
	}{
		{"service16", discSrvUUID16, []byte{1, 0, 5, 0, 0x0f, 0x18}, DiscoveryResult{Kind: DiscoveryService, StartHandle: 1, EndHandle: 5, UUID: uuid16(0x180f), UUIDLen: 2}},
		{"service by uuid", discSrvData, []byte{2, 0, 6, 0}, DiscoveryResult{Kind: DiscoveryService, StartHandle: 2, EndHandle: 6}},
		{"char16", discCharUUID16, []byte{3, 0, 0x12, 0, 4, 0, 0x19, 0x2a}, DiscoveryResult{Kind: DiscoveryCharacteristic, DeclHandle: 3, Properties: 0x12, ValueHandle: 4, UUID: uuid16(0x2a19), UUIDLen: 2}},
		{"desc16", discCharDescUUID16, []byte{5, 0, 0x02, 0x29}, DiscoveryResult{Kind: DiscoveryDescriptor, Handle: 5, UUID: uuid16(0x2902), UUIDLen: 2}},
	} {
		var got DiscoveryResult
		if !decodeDiscovery(tc.data, tc.typ, &got) || got != tc.want {
			t.Fatalf("%s: %+v, want %+v", tc.name, got, tc.want)
		}
	}
	var got DiscoveryResult
	if decodeDiscovery([]byte{1, 0}, discSrvUUID16, &got) || decodeDiscovery(make([]byte, 30), 99, &got) {
		t.Fatal("bad input accepted")
	}
}

func TestDecodeGAPMsg(t *testing.T) {
	call := func(subtype uint16, p [4]byte) []byte {
		return frame(msgInvocation, krpc_ble_callback_rpc_ble_handle_gap_msg_id, krpc_ble_callback_service_id, 1, bin(ioMsg(subtype, p)))
	}
	r, d, h := newBLETestDeviceWithHandler(t)
	d.push(
		// init=1 adv_sub=0 adv=2 scan=1 conn=0, cause 0x0102
		call(GAPMsgDevStateChange, [4]byte{1 | 2<<2 | 1<<4, 0, 2, 1}),
		call(GAPMsgConnStateChange, [4]byte{0, byte(ConnConnected), 0x13, 0x02}),
		call(GAPMsgConnParamUpdate, [4]byte{0, 1, 0x34, 0x12}),
		call(GAPMsgConnMTUInfo, [4]byte{0, 0, 0xf7, 0}),
		call(GAPMsgAuthStateChange, [4]byte{0, 1, 5, 0}),
		call(0x0A, [4]byte{3}),
	)
	if n, err := r.BLE().Poll(); n != 6 || err != nil {
		t.Fatalf("%d %v", n, err)
	}
	var m [6]GAPMsg
	for i, raw := range h.gapMsgs {
		if !DecodeGAPMsg(raw, &m[i]) {
			t.Fatalf("message %d rejected", i)
		}
	}
	if m[0].Subtype != GAPMsgDevStateChange || m[0].Device != (DeviceState{Init: 1, Adv: 2, Scan: 1, Cause: 0x0102}) {
		t.Fatalf("device %+v", m[0])
	}
	if m[1].Subtype != GAPMsgConnStateChange || m[1].State != uint8(ConnConnected) || m[1].Status != 0x0213 {
		t.Fatalf("conn %+v", m[1])
	}
	if m[2].Subtype != GAPMsgConnParamUpdate || m[2].State != 1 || m[2].Status != 0x1234 {
		t.Fatalf("param update %+v", m[2])
	}
	if m[3].Subtype != GAPMsgConnMTUInfo || m[3].MTU != 0xf7 {
		t.Fatalf("mtu %+v", m[3])
	}
	if m[4].Subtype != GAPMsgAuthStateChange || m[4].State != 1 || m[4].Status != 5 {
		t.Fatalf("auth %+v", m[4])
	}
	if m[5].Subtype != 0x0A || m[5].ConnID != 3 {
		t.Fatalf("bond %+v", m[5])
	}
	var g GAPMsg
	if DecodeGAPMsg(make([]byte, 7), &g) {
		t.Fatal("short message accepted")
	}
}

// gapMsgCall is the module telling the host a T_IO_MSG.
func gapMsgCall(seq uint32, subtype uint16, p [4]byte) []byte {
	return frame(msgInvocation, krpc_ble_callback_rpc_ble_handle_gap_msg_id, krpc_ble_callback_service_id, seq, bin(ioMsg(subtype, p)))
}

// linkEvent feeds a GAP message about connection connID to the driver.
func linkEvent(t *testing.T, r *rtl8720dn, d *fakeDev, subtype uint16, connID, state uint8) {
	t.Helper()
	d.push(gapMsgCall(900, subtype, [4]byte{connID, state}))
	if n, err := r.BLE().Poll(); n != 1 || err != nil {
		t.Fatalf("poll %d %v", n, err)
	}
}

func TestBLEAPI_Marshaling(t *testing.T) {
	r, d := newBLETestDevice(t)
	b := r.BLE()
	d.onRequest = func(m sentMsg) {
		var res []byte
		switch {
		case m.svc == 0x0C && m.fid == 0x02: // rpc_ble_create_service returns uint8
			res = []byte{4}
		case m.svc == 0x09 && m.fid == 0x04: // rpc_le_get_conn_id: out uint8 then bool
			res = []byte{7, 1}
		default:
			res = u32b(0)
		}
		d.push(frame(msgReply, m.fid, m.svc, m.seq, res))
	}
	last := func() sentMsg { return d.sent[len(d.sent)-1] }

	cp := RPC_T_GAP_LE_CONN_REQ_PARAM{
		ScanInterval: 1, ScanWindow: 2, ConnIntervalMin: 3, ConnIntervalMax: 4,
		ConnLatency: 5, SupvTout: 6, CeLenMin: 7, CeLenMax: 8,
	}
	if err := b.SetConnParams(cp); err != nil {
		t.Fatal(err)
	}
	want := append(u32b(0), 1, 0, 2, 0, 3, 0, 4, 0, 5, 0, 6, 0, 7, 0, 8, 0)
	if m := last(); m.svc != 0x09 || m.fid != 0x0B || !bytes.Equal(m.args, want) {
		t.Fatalf("set_conn_param %+v", m)
	}

	addr := [6]byte{1, 2, 3, 4, 5, 6}
	if err := b.Connect(addr, AddrRandom, 1000); err != nil {
		t.Fatal(err)
	}
	want = append([]byte{0}, addr[:]...)
	want = append(want, u32b(1)...)
	want = append(want, u32b(0)...)
	want = append(want, 0xe8, 0x03)
	if m := last(); m.fid != 0x0C || !bytes.Equal(m.args, want) {
		t.Fatalf("le_connect % x", m.args)
	}

	id, err := b.ConnID(addr, AddrPublic)
	if err != nil || id != 7 {
		t.Fatalf("conn id %d %v", id, err)
	}

	app, err := b.CreateService([16]byte{15: 0xaa}, 16, true)
	if err != nil || app != 4 {
		t.Fatalf("create service %d %v", app, err)
	}
	if m := last(); len(m.args) != 18 || m.args[15] != 0xaa || m.args[16] != 16 || m.args[17] != 1 {
		t.Fatalf("create_service args % x", m.args)
	}

	linkEvent(t, r, d, GAPMsgConnMTUInfo, 0, 0)
	if err := b.WriteAttr(0, 1, WriteRequest, 0x0f, []byte{1, 0}); err != nil {
		t.Fatal(err)
	}
	m := last()
	if m.svc != 0x0B || m.fid != 0x0E || !bytes.Equal(m.args, append([]byte{0, 1}, append(u32b(1), append(u16b(0x0f), bin([]byte{1, 0})...)...)...)) {
		t.Fatalf("attr_write % x", m.args)
	}

	if err := b.SetAdvParam(AdvParamIntervalMin, []byte{0x20, 0}); err != nil {
		t.Fatal(err)
	}
	if m := last(); m.svc != 0x07 || m.fid != 0x01 || !bytes.Equal(m.args, append(u32b(uint32(AdvParamIntervalMin)), bin([]byte{0x20, 0})...)) {
		t.Fatalf("adv_set_param % x", m.args)
	}
	if err := b.SetScanParam(ScanParamWindow, []byte{4, 0}); err != nil {
		t.Fatal(err)
	}
	if m := last(); m.svc != 0x08 || m.fid != 0x01 || !bytes.Equal(m.args, append(u32b(uint32(ScanParamWindow)), bin([]byte{4, 0})...)) {
		t.Fatalf("scan_set_param % x", m.args)
	}

	if _, err := b.CreateService([16]byte{}, 3, true); !errors.Is(err, ErrBLEInvalidArgument) {
		t.Fatalf("UUID length 3: %v", err)
	}
}

func TestBLEAPI_Address(t *testing.T) {
	r, d := newBLETestDevice(t)
	b := r.BLE()
	want := [6]byte{0x11, 0x22, 0x33, 0x44, 0x55, 0x66}
	cause := GAPCauseSuccess
	d.onRequest = func(m sentMsg) {
		d.push(frame(msgReply, m.fid, m.svc, m.seq, bin(want[:]), u32b(uint32(cause))))
	}
	got, err := b.Address()
	if err != nil || got != want {
		t.Fatalf("Address = % x, %v", got, err)
	}
	// rpc_gap_get_param(RPC_GAP_PARAM_BD_ADDR)
	if m := d.sent[0]; m.svc != 0x03 || m.fid != 0x02 || !bytes.Equal(m.args, u32b(0x200)) {
		t.Fatalf("get_param %+v", m)
	}

	cause = GAPCauseInvalidState
	if got, err := b.Address(); !errors.Is(err, GAPCauseInvalidState) || got != ([6]byte{}) {
		t.Fatalf("failed Address = % x, %v", got, err)
	}
	r.uart = nil
	if _, err := b.Address(); !errors.Is(err, ErrBLENotInitialized) {
		t.Fatalf("got %v", err)
	}
}

func TestBLEAPI_ConnAddr(t *testing.T) {
	r, d := newBLETestDevice(t)
	b := r.BLE()
	peer := [6]byte{1, 2, 3, 4, 5, 6}
	found := byte(1)
	d.onRequest = func(m sentMsg) {
		// rpc_le_get_conn_addr: out uint8[6], out uint8 type, then bool
		d.push(frame(msgReply, m.fid, m.svc, m.seq, peer[:], []byte{byte(AddrRandom), found}))
	}
	addr, typ, err := b.ConnAddr(3)
	if err != nil || addr != peer || typ != AddrRandom {
		t.Fatalf("ConnAddr = % x, %d, %v", addr, typ, err)
	}
	if m := d.sent[0]; m.svc != 0x09 || m.fid != 0x03 || !bytes.Equal(m.args, []byte{3}) {
		t.Fatalf("get_conn_addr %+v", m)
	}

	found = 0
	if addr, _, err := b.ConnAddr(3); !errors.Is(err, ErrBLEFailed) || addr != ([6]byte{}) {
		t.Fatalf("unknown connection = % x, %v", addr, err)
	}
}

// stallDev behaves like the UART of a module that has gone quiet: Read returns nothing instead of EOF.
type stallDev struct{ *fakeDev }

func (s stallDev) Read(p []byte) (int, error) {
	if s.in.Len() == 0 {
		return 0, nil
	}
	return s.in.Read(p)
}

func TestBLEAPI_ReplyTimeout(t *testing.T) {
	d := &fakeDev{t: t}
	r := &rtl8720dn{uart: &machine.UART{Reader: stallDev{d}, Writer: d}, powered: true, replyTimeout: 30 * time.Millisecond}
	b := r.BLE()

	start := time.Now()
	if err := b.AdvStop(); !errors.Is(err, ErrBLETimeout) {
		t.Fatalf("AdvStop without a reply: %v", err)
	}
	if el := time.Since(start); el < 30*time.Millisecond || el > 2*time.Second {
		t.Fatalf("gave up after %v", el)
	}
	if r.track {
		t.Fatal("track left set")
	}
	if len(d.sent) != 1 {
		t.Fatalf("sent %d messages", len(d.sent))
	}
	late := d.sent[0]

	// The late reply to the first call arrives in front of the reply to the second one.
	d.onRequest = func(m sentMsg) {
		d.push(frame(msgReply, late.fid, late.svc, late.seq, u32b(uint32(GAPCauseInvalidState))),
			frame(msgReply, m.fid, m.svc, m.seq, u32b(0)))
	}
	if err := b.AdvStop(); err != nil {
		t.Fatalf("AdvStop after a timeout: %v", err)
	}

	// A timeout leaves no stale values for the generated decoder.
	d.onRequest = nil
	for i := range payload {
		payload[i] = 0xff
	}
	if _, err := b.Address(); !errors.Is(err, ErrBLETimeout) {
		t.Fatalf("Address without a reply: %v", err)
	}
}

func TestBLEAPI_CauseAndTransportErrors(t *testing.T) {
	r, d := newBLETestDevice(t)
	b := r.BLE()
	d.onRequest = func(m sentMsg) { d.push(frame(msgReply, m.fid, m.svc, m.seq, u32b(uint32(GAPCauseInvalidState)))) }
	if err := b.AdvStart(); !errors.Is(err, GAPCauseInvalidState) {
		t.Fatalf("got %v", err)
	}
	d.onRequest = nil
	if err := b.AdvStop(); !errors.Is(err, io.EOF) {
		t.Fatalf("got %v", err)
	}
	if r.track {
		t.Fatal("track left set")
	}
	r.uart = nil
	if err := b.AdvStop(); !errors.Is(err, ErrBLENotInitialized) {
		t.Fatalf("got %v", err)
	}
}

func TestBLEAPI_PowerOn(t *testing.T) {
	r := &rtl8720dn{}
	if err := r.BLE().PowerOn(); !errors.Is(err, ErrBLENotInitialized) {
		t.Fatalf("PowerOn without a config: %v", err)
	}
	if r.track {
		t.Fatal("track left set")
	}
	r, _ = newBLETestDevice(t)
	if err := r.BLE().PowerOn(); err != nil {
		t.Fatalf("PowerOn of a module that is up: %v", err)
	}
}

func TestBLEAPI_InitCalls(t *testing.T) {
	r, d := newBLETestDevice(t)
	d.onRequest = func(m sentMsg) {
		res := u32b(1)
		if m.svc == 0x05 { // le_set_gap_param returns a cause
			res = u32b(0)
		}
		d.push(frame(msgReply, m.fid, m.svc, m.seq, res))
	}
	b := r.BLE()
	for _, err := range []error{b.Init(), b.ServerInit(MaxServerApps), b.ClientInit(MaxClientApps), b.SetDeviceName("wio"), b.Start()} {
		if err != nil {
			t.Fatal(err)
		}
	}
	type call struct{ svc, fid byte }
	var got []call
	for _, m := range d.sent {
		got = append(got, call{m.svc, m.fid})
	}
	// ble_init, ble_server_init, ble_client_init, le_set_gap_param, ble_start.
	want := []call{{2, 1}, {0x0C, 1}, {0x0B, 1}, {0x05, 4}, {2, 2}}
	if !slices.Equal(got, want) {
		t.Fatalf("calls %v, want %v", got, want)
	}
	if !bytes.Equal(d.sent[1].args, []byte{MaxServerApps}) || !bytes.Equal(d.sent[2].args, []byte{MaxClientApps}) {
		t.Fatalf("app counts % x, % x", d.sent[1].args, d.sent[2].args)
	}
	name := d.sent[3].args
	if len(name) != 4+4+deviceNameBufLen || string(name[8:11]) != "wio" {
		t.Fatalf("device name args % x", name)
	}
	if err := b.SetDeviceName(string(make([]byte, 40))); !errors.Is(err, ErrBLEInvalidArgument) {
		t.Fatalf("long name: %v", err)
	}
}

func TestBLEAPI_EveryCallEncodesItsRPC(t *testing.T) {
	r, d := newBLETestDevice(t)
	b := r.BLE()
	d.onRequest = func(m sentMsg) {
		res := u32b(0)
		if m.svc == 0x0C && (m.fid == 0x03 || m.fid == 0x08) { // bool results
			res = u32b(1)
		}
		d.push(frame(msgReply, m.fid, m.svc, m.seq, res))
	}
	linkEvent(t, r, d, GAPMsgConnMTUInfo, 0, 0)
	for _, tc := range []struct {
		name     string
		call     func() error
		svc, fid byte
	}{
		{"Init", b.Init, 0x02, 0x01},
		{"ServerInit", func() error { return b.ServerInit(1) }, 0x0C, 0x01},
		{"ClientInit", func() error { return b.ClientInit(1) }, 0x0B, 0x01},
		{"Start", b.Start, 0x02, 0x02},
		{"SetDeviceName", func() error { return b.SetDeviceName("x") }, 0x05, 0x04},
		{"SetMTU", func() error { return b.SetMTU(247) }, 0x06, 0x04},
		{"SetAdvParam", func() error { return b.SetAdvParam(AdvParamData, []byte{2, 1, 6}) }, 0x07, 0x01},
		{"AdvStart", b.AdvStart, 0x07, 0x03},
		{"AdvStop", b.AdvStop, 0x07, 0x04},
		{"SetScanParam", func() error { return b.SetScanParam(ScanParamMode, []byte{1}) }, 0x08, 0x01},
		{"ScanStart", b.ScanStart, 0x08, 0x03},
		{"ScanStartTimed", func() error { return b.ScanStartTimed(1000) }, 0x08, 0x04},
		{"ScanStop", b.ScanStop, 0x08, 0x05},
		{"AddClient", func() error { _, err := b.AddClient(); return err }, 0x0B, 0x02},
		{"Disconnect", func() error { return b.Disconnect(0) }, 0x09, 0x07},
		{"UpdateConnParams", func() error { return b.UpdateConnParams(0, RPC_T_GAP_LE_CONN_REQ_PARAM{}) }, 0x09, 0x0D},
		{"DiscoverPrimaryServices", func() error { return b.DiscoverPrimaryServices(0, 1) }, 0x0B, 0x04},
		{"DiscoverServiceByUUID16", func() error { return b.DiscoverServiceByUUID16(0, 1, 0x180f) }, 0x0B, 0x05},
		{"DiscoverServiceByUUID128", func() error { return b.DiscoverServiceByUUID128(0, 1, [16]byte{1}) }, 0x0B, 0x06},
		{"DiscoverCharacteristics", func() error { return b.DiscoverCharacteristics(0, 1, 1, 0xffff) }, 0x0B, 0x08},
		{"DiscoverDescriptors", func() error { return b.DiscoverDescriptors(0, 1, 1, 0xffff) }, 0x0B, 0x0B},
		{"ReadAttr", func() error { return b.ReadAttr(0, 1, 3) }, 0x0B, 0x0C},
		{"WriteAttr", func() error { return b.WriteAttr(0, 1, WriteRequest, 3, []byte{1}) }, 0x0B, 0x0E},
		{"ConfirmIndication", func() error { return b.ConfirmIndication(0) }, 0x0B, 0x0F},
		{"CreateService", func() error { _, err := b.CreateService([16]byte{1}, 2, true); return err }, 0x0C, 0x02},
		{"CreateChar", func() error { _, err := b.CreateChar(1, [16]byte{1}, 2, 0x12, 1); return err }, 0x0C, 0x06},
		{"CreateDesc", func() error {
			_, err := b.CreateDesc(1, 3, [16]byte{0x02, 0x29}, 2, 0x10, 0x11, 2, []byte{0, 0})
			return err
		}, 0x0C, 0x07},
		{"StartService", func() error { _, err := b.StartService(1); return err }, 0x0C, 0x04},
		{"DeleteService", func() error { return b.DeleteService(1) }, 0x0C, 0x03},
		{"SendNotification", func() error { return b.SendNotification(0, 1, 3, []byte{1}, PDUNotification) }, 0x0C, 0x08},
		{"Deinit", b.Deinit, 0x02, 0x03},
	} {
		before := len(d.sent)
		if err := tc.call(); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if len(d.sent) == before {
			t.Fatalf("%s sent nothing", tc.name)
		}
		if m := d.sent[before]; m.svc != tc.svc || m.fid != tc.fid {
			t.Fatalf("%s sent service %d function %d, want %d/%d", tc.name, m.svc, m.fid, tc.svc, tc.fid)
		}
	}
	for _, err := range []error{
		errOf(b.CreateChar(1, [16]byte{}, 0, 0, 0)),
		errOf(b.CreateDesc(1, 1, [16]byte{}, 4, 0, 0, 0, nil)),
	} {
		if !errors.Is(err, ErrBLEInvalidArgument) {
			t.Fatalf("invalid UUID length: %v", err)
		}
	}
}

// mtuGatedCalls are the calls that wait for the ATT MTU exchange, each for connection 0.
func mtuGatedCalls(b *BLE) []struct {
	name     string
	call     func() error
	svc, fid byte
} {
	return []struct {
		name     string
		call     func() error
		svc, fid byte
	}{
		{"DiscoverPrimaryServices", func() error { return b.DiscoverPrimaryServices(0, 1) }, 0x0B, 0x04},
		{"DiscoverServiceByUUID16", func() error { return b.DiscoverServiceByUUID16(0, 1, 0x180f) }, 0x0B, 0x05},
		{"DiscoverServiceByUUID128", func() error { return b.DiscoverServiceByUUID128(0, 1, [16]byte{1}) }, 0x0B, 0x06},
		{"DiscoverCharacteristics", func() error { return b.DiscoverCharacteristics(0, 1, 1, 0xffff) }, 0x0B, 0x08},
		{"DiscoverDescriptors", func() error { return b.DiscoverDescriptors(0, 1, 1, 0xffff) }, 0x0B, 0x0B},
		{"ReadAttr", func() error { return b.ReadAttr(0, 1, 3) }, 0x0B, 0x0C},
		{"WriteAttr request", func() error { return b.WriteAttr(0, 1, WriteRequest, 3, []byte{1}) }, 0x0B, 0x0E},
	}
}

func TestBLEAPI_MTUPending(t *testing.T) {
	r, d := newBLETestDevice(t)
	b := r.BLE()
	d.onRequest = func(m sentMsg) { d.push(frame(msgReply, m.fid, m.svc, m.seq, u32b(0))) }

	// No handler is registered, the driver tracks the link on its own.
	for _, phase := range []string{"never seen", "connected", "after MTU", "disconnected", "reconnected"} {
		switch phase {
		case "connected", "reconnected":
			linkEvent(t, r, d, GAPMsgConnStateChange, 0, uint8(ConnConnected))
		case "after MTU":
			linkEvent(t, r, d, GAPMsgConnMTUInfo, 0, 0)
		case "disconnected":
			linkEvent(t, r, d, GAPMsgConnStateChange, 0, uint8(ConnDisconnected))
		}
		ready := phase == "after MTU"
		for _, tc := range mtuGatedCalls(b) {
			before := len(d.sent)
			err := tc.call()
			if ready {
				if err != nil {
					t.Fatalf("%s: %s: %v", phase, tc.name, err)
				}
				if len(d.sent) != before+1 || d.sent[before].svc != tc.svc || d.sent[before].fid != tc.fid {
					t.Fatalf("%s: %s sent %+v", phase, tc.name, d.sent[before:])
				}
				continue
			}
			if !errors.Is(err, ErrBLEMTUPending) {
				t.Fatalf("%s: %s: %v, want ErrBLEMTUPending", phase, tc.name, err)
			}
			if len(d.sent) != before {
				t.Fatalf("%s: %s sent an RPC", phase, tc.name)
			}
		}
		if r.track {
			t.Fatalf("%s: track left set", phase)
		}
	}
}

func TestBLEAPI_MTUPending_WriteCommandPasses(t *testing.T) {
	r, d := newBLETestDevice(t)
	b := r.BLE()
	d.onRequest = func(m sentMsg) { d.push(frame(msgReply, m.fid, m.svc, m.seq, u32b(0))) }
	linkEvent(t, r, d, GAPMsgConnStateChange, 0, uint8(ConnConnected))
	for _, wt := range []WriteType{WriteCommand, WriteSignedCmd} {
		before := len(d.sent)
		if err := b.WriteAttr(0, 1, wt, 3, []byte{1}); err != nil {
			t.Fatalf("write type %d: %v", wt, err)
		}
		if len(d.sent) != before+1 {
			t.Fatalf("write type %d sent %d messages", wt, len(d.sent)-before)
		}
	}
	if err := b.WriteAttr(0, 1, WriteRequest, 3, []byte{1}); !errors.Is(err, ErrBLEMTUPending) {
		t.Fatalf("write request before MTU: %v", err)
	}
}

func TestBLEAPI_MTUPending_PerConnectionAndReset(t *testing.T) {
	r, d := newBLETestDevice(t)
	b := r.BLE()
	d.onRequest = func(m sentMsg) { d.push(frame(msgReply, m.fid, m.svc, m.seq, u32b(0))) }
	linkEvent(t, r, d, GAPMsgConnMTUInfo, 1, 0)
	if err := b.ReadAttr(0, 1, 3); !errors.Is(err, ErrBLEMTUPending) {
		t.Fatalf("other connection: %v", err)
	}
	if err := b.ReadAttr(1, 1, 3); err != nil {
		t.Fatalf("connection with MTU: %v", err)
	}
	// An ID the driver cannot track never becomes ready.
	linkEvent(t, r, d, GAPMsgConnMTUInfo, mtuLinks, 0)
	if err := b.ReadAttr(mtuLinks, 1, 3); !errors.Is(err, ErrBLEMTUPending) {
		t.Fatalf("untracked connection: %v", err)
	}
	// A reset of the stack forgets every link.
	if err := b.Deinit(); err != nil {
		t.Fatal(err)
	}
	if err := b.ReadAttr(1, 1, 3); !errors.Is(err, ErrBLEMTUPending) {
		t.Fatalf("after Deinit: %v", err)
	}
	// Not set up at all stays an initialization error.
	r.uart = nil
	if err := b.ReadAttr(1, 1, 3); !errors.Is(err, ErrBLENotInitialized) {
		t.Fatalf("no uart: %v", err)
	}
}

func TestBLEAPI_MTUPending_HandlerStillSeesMessages(t *testing.T) {
	r, d, h := newBLETestDeviceWithHandler(t)
	d.onRequest = func(m sentMsg) { d.push(frame(msgReply, m.fid, m.svc, m.seq, u32b(0))) }
	linkEvent(t, r, d, GAPMsgConnMTUInfo, 0, 0)
	if len(h.gapMsgs) != 1 {
		t.Fatalf("handler got %d messages", len(h.gapMsgs))
	}
	if err := r.BLE().ReadAttr(0, 1, 3); err != nil {
		t.Fatal(err)
	}
}

func errOf[T any](_ T, err error) error { return err }

func TestMalformedAndReplyFailure(t *testing.T) {
	r, d, h := newBLETestDeviceWithHandler(t)
	b := r.BLE()
	// A GAP callback whose binary length runs past the frame gets no reply.
	d.push(frame(msgInvocation, krpc_ble_callback_rpc_ble_gap_callback_id, krpc_ble_callback_service_id, 1, []byte{GAPCallbackScanInfo}, u32b(500)))
	if _, err := b.Poll(); err != nil {
		t.Fatal(err)
	}
	if len(d.sent) != 0 || len(h.gaps) != 0 {
		t.Fatalf("sent %d, handler calls %d", len(d.sent), len(h.gaps))
	}
	// Data of an unexpected size is the handler's to judge, the device is answered all the same.
	d.push(scanCall(2, make([]byte, 10)))
	b.Poll()
	if len(d.sent) != 1 || len(h.gaps) != 1 {
		t.Fatalf("sent %d, handler calls %d", len(d.sent), len(h.gaps))
	}
	// A failed reply write is reported.
	fault := errors.New("uart down")
	r.uart.Writer = uartWriter(func([]byte) (int, error) { return 0, fault })
	d.push(scanCall(3, scanInfoFixture(true, [6]byte{}, 0, 0, 0, nil)))
	if _, err := b.Poll(); !errors.Is(err, fault) {
		t.Fatalf("got %v", err)
	}
	if GAPCauseNotFind.Error() == GAPCause(0x77).Error() {
		t.Fatal("cause strings are not distinct")
	}
}
