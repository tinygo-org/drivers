package rtl8720dn

import "encoding/binary"

// BLECallbackHandler receives the BLE callbacks of the module.
//
// The methods mirror the functions of the generated rpc_ble_callback service.
// They run on the goroutine that is reading from the module, while the driver
// lock is held and the module waits for the reply, so an implementation must
// return quickly, must not block and must not call any method of the driver.
// The slices alias the receive buffer and are only valid until the method returns.
type BLECallbackHandler interface {
	// HandleGAPMsg handles rpc_ble_handle_gap_msg, a T_IO_MSG, see DecodeGAPMsg.
	HandleGAPMsg(msg []byte) RPC_T_APP_RESULT
	// HandleGAPCallback handles rpc_ble_gap_callback. cbType is one of the GAPCallback
	// constants, and data is a T_LE_SCAN_INFO for GAPCallbackScanInfo, see DecodeScanInfo.
	HandleGAPCallback(cbType uint8, data []byte) RPC_T_APP_RESULT
	// HandleGATTCCallback handles rpc_ble_gattc_callback, see DecodeGATTCCallback.
	HandleGATTCCallback(gattIf, connID uint8, cbData, extraData []byte) RPC_T_APP_RESULT
	// HandleGATTSCallback handles rpc_ble_gatts_callback. event is one of the ServiceCB
	// constants. property is the offset of a read for ServiceCBRead, the CCCD value for
	// ServiceCBCCCD and a ServerWriteType for ServiceCBWrite, which is not the client WriteType.
	//
	// The module blocks until the reply. When wantRead is set the returned slice is
	// sent as the value of a read request, at most MaxReadReplyLen bytes of it, and
	// an empty value is sent as a single zero byte, which the module needs.
	HandleGATTSCallback(gattIf, connID uint8, attribIndex uint16, event RPC_T_SERVICE_CALLBACK_TYPE, property uint16, wantRead bool, write []byte) (read []byte, result RPC_T_APP_RESULT)
}

// SetBLECallbackHandler registers h to receive the BLE callbacks, or unregisters
// the handler when h is nil. Without a handler the callbacks are answered with
// success and dropped.
//
// A handler is called while the driver reads from the module, inside the BLE calls
// that wait for a reply and inside Poll. It must never issue an RPC, which
// would wait for a reply that the module only sends after the handler returned.
func (b *BLE) SetBLECallbackHandler(h BLECallbackHandler) {
	b.r.mu.Lock()
	defer b.r.mu.Unlock()
	if h == nil && b.r.srv == nil {
		return
	}
	b.r.server().ble = h
}

// RPC_T_APP_RESULT values returned to the device (rpc_ble_common.erpc).
const (
	AppResultSuccess               RPC_T_APP_RESULT = 0x0000
	AppResultInvalidValueSize      RPC_T_APP_RESULT = 0x040D
	AppResultInsufficientResources RPC_T_APP_RESULT = 0x0411
)

// GAP callback types (cb_type of rpc_ble_gap_callback).
// Source: gap_callback_le.h and ble_common.h in Seeed_Arduino_rpcUnified.
const (
	GAPCallbackScanInfo     = 0x30
	GAPCallbackScanComplete = 0x34
)

// GAP message subtypes carried by T_IO_MSG (gap_msg.h).
const (
	GAPMsgDevStateChange   = 0x01
	GAPMsgConnStateChange  = 0x02
	GAPMsgConnParamUpdate  = 0x03
	GAPMsgConnMTUInfo      = 0x04
	GAPMsgAuthStateChange  = 0x05
	GAPMsgBondPasskeyDisp  = 0x06
	GAPMsgBondJustWorkLast = 0x0A
)

// T_BLE_CLIENT_CB_TYPE (ble_client.h).
const (
	ClientCBDiscoveryState  = 0
	ClientCBDiscoveryResult = 1
	ClientCBReadResult      = 2
	ClientCBWriteResult     = 3
	ClientCBNotifInd        = 4
	ClientCBDisconnect      = 5
)

// RPC_T_SERVICE_CALLBACK_TYPE (rpc_ble_callback.erpc).
const (
	ServiceCBCCCD  RPC_T_SERVICE_CALLBACK_TYPE = 1
	ServiceCBRead  RPC_T_SERVICE_CALLBACK_TYPE = 2
	ServiceCBWrite RPC_T_SERVICE_CALLBACK_TYPE = 3
)

// T_DISCOVERY_RESULT_TYPE (profile_client.h).
const (
	discSrvUUID16       = 0
	discSrvUUID128      = 1
	discSrvData         = 2
	discCharUUID16      = 3
	discCharUUID128     = 4
	discCharDescUUID16  = 5
	discCharDescUUID128 = 6
)

// Sizes of the raw C structs sent as binary. The firmware sends sizeof(), and
// ARM GCC may use 1 byte or 4 byte enums, so the length selects the layout.
const (
	ioMsgLen         = 8  // T_IO_MSG {u16 type, u16 subtype, u32 param}
	scanInfoLenWide  = 52 // T_LE_SCAN_INFO with 4 byte enums
	scanInfoLenShort = 41 // T_LE_SCAN_INFO with 1 byte enums
	clientCBLenWide  = 36 // T_BLE_CLIENT_CB_DATA with 4 byte enums
	clientCBLenShort = 28 // T_BLE_CLIENT_CB_DATA with 1 byte enums
)

// The methods below implement the generated rpc_ble_callback_handler by
// passing the callbacks on to the registered BLECallbackHandler.

func (s *callbackServer) rpc_ble_handle_gap_msg(gap_msg []byte) RPC_T_APP_RESULT {
	s.trackLink(gap_msg)
	if s.ble == nil {
		return AppResultSuccess
	}
	return s.ble.HandleGAPMsg(gap_msg)
}

func (s *callbackServer) rpc_ble_gap_callback(cb_type uint8, cb_data []byte) RPC_T_APP_RESULT {
	if s.ble == nil {
		return AppResultSuccess
	}
	return s.ble.HandleGAPCallback(cb_type, cb_data)
}

func (s *callbackServer) rpc_ble_gattc_callback(gatt_if, conn_id uint8, cb_data, extra_data []byte) RPC_T_APP_RESULT {
	if s.ble == nil {
		return AppResultSuccess
	}
	return s.ble.HandleGATTCCallback(gatt_if, conn_id, cb_data, extra_data)
}

func (s *callbackServer) rpc_ble_gatts_callback(gatt_if, conn_id uint8, attrib_index uint16, event RPC_T_SERVICE_CALLBACK_TYPE, property uint16, want_read_cb_data bool, write_cb_data, app_cb_data []byte) ([]byte, RPC_T_APP_RESULT) {
	result := AppResultSuccess
	var read []byte
	if s.ble != nil {
		read, result = s.ble.HandleGATTSCallback(gatt_if, conn_id, attrib_index, event, property, want_read_cb_data, write_cb_data)
	}
	if !want_read_cb_data {
		return nil, result
	}
	return clipRead(read), result
}

// mtuLinks is the number of connection IDs whose MTU state is tracked.
const mtuLinks = 32

// trackLink records from a T_IO_MSG whether the ATT MTU exchange of a link has finished.
// It runs for every GAP message whether or not a handler is registered.
func (s *callbackServer) trackLink(msg []byte) {
	var m GAPMsg
	if !DecodeGAPMsg(msg, &m) || m.ConnID >= mtuLinks {
		return
	}
	switch m.Subtype {
	case GAPMsgConnStateChange:
		s.mtuDone &^= 1 << m.ConnID
	case GAPMsgConnMTUInfo:
		s.mtuDone |= 1 << m.ConnID
	}
}

// mtuFinished reports whether the ATT MTU exchange of the link has finished.
func (s *callbackServer) mtuFinished(connID uint8) bool {
	return connID < mtuLinks && s.mtuDone&(1<<connID) != 0
}

// zeroValue is what the device gets for an absent read value.
var zeroValue = [1]byte{}

// clipRead fits read into the reply buffer. The device cannot take a zero length
// value (erpc_malloc(0)), so an empty value is sent as a single zero byte like
// Seeed_Arduino_rpcUnified does (rpc_ble_callback_impl.cpp).
func clipRead(read []byte) []byte {
	if len(read) == 0 {
		return zeroValue[:]
	}
	if len(read) > MaxReadReplyLen {
		return read[:MaxReadReplyLen]
	}
	return read
}

// DecodeGAPMsg decodes the T_IO_MSG of HandleGAPMsg. It reports false when msg has the wrong size.
func DecodeGAPMsg(msg []byte, dst *GAPMsg) bool {
	if len(msg) != ioMsgLen {
		return false
	}
	subtype := binary.LittleEndian.Uint16(msg[2:])
	p := msg[4:8]
	*dst = GAPMsg{Subtype: subtype}
	switch subtype {
	case GAPMsgDevStateChange:
		// T_GAP_DEV_STATE is a one byte bitfield, LSB first on little-endian GCC.
		dst.Device = DeviceState{
			Init: p[0] & 1, AdvSub: p[0] >> 1 & 1, Adv: p[0] >> 2 & 3,
			Scan: p[0] >> 4 & 3, Conn: p[0] >> 6 & 3,
			Cause: binary.LittleEndian.Uint16(p[2:]),
		}
	case GAPMsgConnStateChange, GAPMsgConnParamUpdate, GAPMsgAuthStateChange:
		dst.ConnID, dst.State = p[0], p[1]
		dst.Status = binary.LittleEndian.Uint16(p[2:])
	case GAPMsgConnMTUInfo:
		dst.ConnID = p[0]
		dst.MTU = binary.LittleEndian.Uint16(p[2:])
	default:
		dst.ConnID = p[0]
	}
	return true
}

// DecodeScanInfo decodes T_LE_SCAN_INFO {u8 bd_addr[6]; enum remote_addr_type;
// enum adv_type; i8 rssi; u8 data_len; u8 data[31]}, the data of GAPCallbackScanInfo.
// It reports false when b has an unknown size or a data length above MaxAdvDataLen.
func DecodeScanInfo(b []byte, dst *ScanReport) bool {
	var addrOff, advOff, rssiOff int
	switch len(b) {
	case scanInfoLenWide:
		addrOff, advOff, rssiOff = 8, 12, 16
	case scanInfoLenShort:
		addrOff, advOff, rssiOff = 6, 7, 8
	default:
		return false
	}
	n := b[rssiOff+1]
	if n > MaxAdvDataLen {
		return false
	}
	*dst = ScanReport{}
	copy(dst.Addr[:], b[:6])
	dst.AddrType = AddrType(b[addrOff])
	dst.AdvType = AdvType(b[advOff])
	dst.RSSI = int8(b[rssiOff])
	dst.DataLen = n
	copy(dst.Data[:], b[rssiOff+2:rssiOff+2+int(n)])
	return true
}

// DecodeGATTCCallback decodes the arguments of HandleGATTCCallback.
// It reports false when cb has an unknown size or does not hold the type it announces.
func DecodeGATTCCallback(cb, extra []byte, dst *GATTCCallback) bool {
	var es, u int // enum size and union offset
	switch len(cb) {
	case clientCBLenWide:
		es, u = 4, 8
	case clientCBLenShort:
		es, u = 1, 4
	default:
		return false
	}
	// app_id is a byte, cb_type follows with enum alignment.
	cbType := uint32(cb[1])
	if es == 4 {
		cbType = binary.LittleEndian.Uint32(cb[4:])
	}
	*dst = GATTCCallback{}
	switch cbType {
	case ClientCBDiscoveryState:
		dst.State = uint8(leEnum(cb[u:], es))
	case ClientCBDiscoveryResult:
		if !decodeDiscovery(cb[u+discResultOffset(es):], leEnum(cb[u:], es), &dst.Discovery) {
			return false
		}
	case ClientCBReadResult:
		dst.Status, dst.Handle = le16(cb, u), le16(cb, u+2)
		dst.Value = clipValue(extra, le16(cb, u+4))
	case ClientCBWriteResult:
		dst.Status, dst.Handle = le16(cb, u), le16(cb, u+2)
		dst.WriteType = WriteType(leEnum(cb[u+4:], es))
	case ClientCBNotifInd:
		dst.Notify = cb[u] != 0
		dst.Handle = le16(cb, u+2)
		dst.Value = clipValue(extra, le16(cb, u+4))
	case ClientCBDisconnect:
		dst.ConnID = cb[u]
	default:
		return false
	}
	dst.Type = uint8(cbType)
	return true
}

// discResultOffset is the offset of the result union inside
// T_BLE_CLIENT_DISCOVERY_RESULT, which follows the discov_type enum with 2 byte alignment.
func discResultOffset(enumSize int) int {
	if enumSize == 4 {
		return 4
	}
	return 2
}

func le16(b []byte, off int) uint16 { return binary.LittleEndian.Uint16(b[off:]) }

func leEnum(b []byte, size int) uint32 {
	if size == 4 {
		return binary.LittleEndian.Uint32(b)
	}
	return uint32(b[0])
}

// clipValue limits extra to the value_size reported by the device.
func clipValue(extra []byte, size uint16) []byte {
	if int(size) < len(extra) {
		return extra[:size]
	}
	return extra
}

// decodeDiscovery decodes the T_GATT_*_ELEM union member selected by typ.
// Sizes: profile_client.h in Seeed_Arduino_rpcUnified.
func decodeDiscovery(b []byte, typ uint32, d *DiscoveryResult) bool {
	need := 0
	switch typ {
	case discSrvUUID16:
		need = 6
	case discSrvUUID128:
		need = 20
	case discSrvData:
		need = 4
	case discCharUUID16:
		need = 8
	case discCharUUID128:
		need = 22
	case discCharDescUUID16:
		need = 4
	case discCharDescUUID128:
		need = 18
	default:
		return false
	}
	if len(b) < need {
		return false
	}
	le := binary.LittleEndian
	switch typ {
	case discSrvUUID16, discSrvUUID128, discSrvData:
		d.Kind = DiscoveryService
		d.StartHandle, d.EndHandle = le.Uint16(b), le.Uint16(b[2:])
		switch typ {
		case discSrvUUID16:
			d.setUUID16(b[4:6])
		case discSrvUUID128:
			d.setUUID128(b[4:20])
		}
	case discCharUUID16, discCharUUID128:
		d.Kind = DiscoveryCharacteristic
		d.DeclHandle, d.Properties, d.ValueHandle = le.Uint16(b), le.Uint16(b[2:]), le.Uint16(b[4:])
		if typ == discCharUUID16 {
			d.setUUID16(b[6:8])
		} else {
			d.setUUID128(b[6:22])
		}
	default:
		d.Kind = DiscoveryDescriptor
		d.Handle = le.Uint16(b)
		if typ == discCharDescUUID16 {
			d.setUUID16(b[2:4])
		} else {
			d.setUUID128(b[2:18])
		}
	}
	return true
}

func (d *DiscoveryResult) setUUID16(b []byte) {
	d.UUIDLen = 2
	copy(d.UUID[:], b)
}

func (d *DiscoveryResult) setUUID128(b []byte) {
	d.UUIDLen = 16
	copy(d.UUID[:], b)
}
