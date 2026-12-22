package rtl8720dn

import "errors"

// Sources for the constants below:
//   erpc_idl/rpc_ble_*.erpc in Seeed-Studio/seeed-ambd-firmware
//   src/rtl_ble/*.h in Seeed-Studio/Seeed_Arduino_rpcUnified

var (
	// ErrBLENotInitialized is returned when the BLE API is used before the module is powered up.
	ErrBLENotInitialized = errors.New("rtl8720dn: ble: not initialized")
	// ErrBLEInvalidArgument is returned when an argument cannot be encoded.
	ErrBLEInvalidArgument = errors.New("rtl8720dn: ble: invalid argument")
	// ErrBLETimeout is returned when the module does not answer a call in time.
	// A reply that arrives late is dropped.
	ErrBLETimeout = errors.New("rtl8720dn: ble: no reply from the module")
	// ErrBLEFailed is returned when the device reports failure without a cause code.
	ErrBLEFailed = errors.New("rtl8720dn: ble: operation failed")
	// ErrBLEMTUPending is returned by the GATT client calls that need the ATT MTU exchange
	// of the link to be over: the discovery calls, ReadAttr and WriteAttr with WriteRequest.
	//
	// The module drops a link after about 4 seconds when it gets such a request before the
	// exchange has finished, and it reports no error for the call. The driver treats the
	// exchange as finished once GAPMsgConnMTUInfo has arrived for the connection ID since the
	// last GAPMsgConnStateChange. A connection that the driver has not seen come up counts
	// as pending. Serve the module with Poll and retry after GAPMsgConnMTUInfo.
	// WriteAttr with WriteCommand does not need the exchange and never returns this error.
	ErrBLEMTUPending = errors.New("rtl8720dn: ble: ATT MTU exchange not finished")
)

// GAPCause is a T_GAP_CAUSE value returned by the device.
type GAPCause uint32

// GAP causes, RPC_T_GAP_CAUSE in rpc_ble_common.erpc.
const (
	GAPCauseSuccess        GAPCause = 0x00
	GAPCauseAlreadyInReq   GAPCause = 0x01
	GAPCauseInvalidState   GAPCause = 0x02
	GAPCauseInvalidParam   GAPCause = 0x03
	GAPCauseNonConn        GAPCause = 0x04
	GAPCauseNotFindIRK     GAPCause = 0x05
	GAPCauseErrorCredits   GAPCause = 0x06
	GAPCauseSendReqFailed  GAPCause = 0x07
	GAPCauseNoResource     GAPCause = 0x08
	GAPCauseInvalidPDUSize GAPCause = 0x09
	GAPCauseNotFind        GAPCause = 0x0a
	GAPCauseConnLimit      GAPCause = 0x0b
	GAPCauseNoBond         GAPCause = 0x0c
	GAPCauseErrorUnknown   GAPCause = 0xff
)

// Error implements error.
func (c GAPCause) Error() string {
	switch c {
	case GAPCauseAlreadyInReq:
		return "rtl8720dn: ble: already in progress"
	case GAPCauseInvalidState:
		return "rtl8720dn: ble: invalid state"
	case GAPCauseInvalidParam:
		return "rtl8720dn: ble: invalid parameter"
	case GAPCauseNonConn:
		return "rtl8720dn: ble: no connection"
	case GAPCauseNotFindIRK:
		return "rtl8720dn: ble: IRK not found"
	case GAPCauseErrorCredits:
		return "rtl8720dn: ble: credits error"
	case GAPCauseSendReqFailed:
		return "rtl8720dn: ble: send request failed"
	case GAPCauseNoResource:
		return "rtl8720dn: ble: no resource"
	case GAPCauseInvalidPDUSize:
		return "rtl8720dn: ble: invalid PDU size"
	case GAPCauseNotFind:
		return "rtl8720dn: ble: not found"
	case GAPCauseConnLimit:
		return "rtl8720dn: ble: connection limit"
	case GAPCauseNoBond:
		return "rtl8720dn: ble: no bond"
	}
	return "rtl8720dn: ble: unknown cause"
}

// Parameter IDs of the set_param RPCs (RPC_T_LE_ADV_PARAM_TYPE and RPC_T_LE_SCAN_PARAM_TYPE).
const (
	AdvParamData         RPC_T_LE_ADV_PARAM_TYPE = 0x261
	AdvParamScanRspData  RPC_T_LE_ADV_PARAM_TYPE = 0x262
	AdvParamEventType    RPC_T_LE_ADV_PARAM_TYPE = 0x263
	AdvParamChannelMap   RPC_T_LE_ADV_PARAM_TYPE = 0x266
	AdvParamFilterPolicy RPC_T_LE_ADV_PARAM_TYPE = 0x267
	AdvParamIntervalMin  RPC_T_LE_ADV_PARAM_TYPE = 0x268
	AdvParamIntervalMax  RPC_T_LE_ADV_PARAM_TYPE = 0x269

	ScanParamMode         RPC_T_LE_SCAN_PARAM_TYPE = 0x241
	ScanParamInterval     RPC_T_LE_SCAN_PARAM_TYPE = 0x242
	ScanParamWindow       RPC_T_LE_SCAN_PARAM_TYPE = 0x243
	ScanParamFilterPolicy RPC_T_LE_SCAN_PARAM_TYPE = 0x244
	ScanParamFilterDup    RPC_T_LE_SCAN_PARAM_TYPE = 0x245
)

// Limits of the firmware.
const (
	// MaxServerApps is BLE_SERVER_MAX_APPS in ble_common.h.
	MaxServerApps = 5
	// MaxClientApps is BLE_CLIENT_MAX_APPS in ble_common.h.
	MaxClientApps = 1
	// MaxAdvDataLen is GAP_MAX_ADV_LEN, the longest advertising or scan response payload.
	MaxAdvDataLen = 31
	// MaxDeviceNameLen is GAP_DEVICE_NAME_LEN minus the terminating NUL.
	MaxDeviceNameLen = 39

	maxLinks         = 1 // BLE_LE_MAX_LINKS
	deviceNameBufLen = MaxDeviceNameLen + 1
)

// AddrType is T_GAP_REMOTE_ADDR_TYPE.
type AddrType uint8

// Address types.
const (
	AddrPublic         AddrType = 0
	AddrRandom         AddrType = 1
	AddrPublicIdentity AddrType = 2
	AddrRandomIdentity AddrType = 3
)

// AdvType is the advertising event type, T_GAP_ADV_EVT_TYPE in scan reports.
type AdvType uint8

// Advertising event types seen in scan reports.
const (
	AdvTypeUndirected     AdvType = 0
	AdvTypeDirected       AdvType = 1
	AdvTypeScannable      AdvType = 2
	AdvTypeNonConnectable AdvType = 3
	AdvTypeScanResponse   AdvType = 4
)

// WriteType is T_GATT_WRITE_TYPE.
type WriteType uint8

// GATT write types.
const (
	WriteRequest   WriteType = 0x01
	WriteCommand   WriteType = 0x02
	WriteSignedCmd WriteType = 0x04
)

// ServerWriteType is the T_WRITE_TYPE of a write to an attribute of the GATT server.
// The module passes it as the property argument of HandleGATTSCallback for ServiceCBWrite.
// It is not the client-side WriteType, the values differ.
type ServerWriteType uint16

// GATT server write types, T_WRITE_TYPE of the Realtek stack.
const (
	// ServerWriteRequest is a write that the peer expects a response to.
	ServerWriteRequest ServerWriteType = 0
	// ServerWriteCommand is a write without response.
	ServerWriteCommand ServerWriteType = 1
	// ServerWriteSignedCommand is a signed write without response.
	ServerWriteSignedCommand ServerWriteType = 2
	// ServerWriteLong is a long write, sent as prepared writes followed by an execute.
	ServerWriteLong ServerWriteType = 3
)

// PDUType is T_GATT_PDU_TYPE for server-initiated transfers.
type PDUType uint8

// GATT PDU types.
const (
	PDUAny          PDUType = 0
	PDUNotification PDUType = 1
	PDUIndication   PDUType = 2
)

// Discovery states reported as GATTCCallback.State of ClientCBDiscoveryState.
// Source: T_DISCOVERY_STATE in profile_client.h of Seeed_Arduino_rpcUnified.
const (
	DiscStateIdle            uint8 = 0
	DiscStateService         uint8 = 1
	DiscStateServiceDone     uint8 = 2
	DiscStateRelation        uint8 = 3
	DiscStateRelationDone    uint8 = 4
	DiscStateChar            uint8 = 5
	DiscStateCharDone        uint8 = 6
	DiscStateCharUUID16Done  uint8 = 7
	DiscStateCharUUID128Done uint8 = 8
	DiscStateDescriptor      uint8 = 9
	DiscStateDescriptorDone  uint8 = 10
	DiscStateFailed          uint8 = 11
)

// ConnectionState is T_GAP_CONN_STATE.
type ConnectionState uint8

// Connection states.
const (
	ConnDisconnected  ConnectionState = 0
	ConnConnecting    ConnectionState = 1
	ConnConnected     ConnectionState = 2
	ConnDisconnecting ConnectionState = 3
)
