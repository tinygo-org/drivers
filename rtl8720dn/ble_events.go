package rtl8720dn

// The types below are what the Decode functions in ble_callbacks.go produce.
// They hold no state and none of them points into the receive buffers, except
// GATTCCallback.Value.

// ScanReport is a decoded T_LE_SCAN_INFO.
type ScanReport struct {
	// Addr is bd_addr as sent by the device, Addr[0] is the least significant byte.
	Addr     [6]byte
	AddrType AddrType
	AdvType  AdvType
	RSSI     int8
	DataLen  uint8
	// Data holds the raw advertising or scan response AD structures.
	Data [MaxAdvDataLen]byte
}

// AD returns the raw AD bytes of the report.
func (s *ScanReport) AD() []byte { return s.Data[:s.DataLen] }

// DeviceState is a decoded T_GAP_DEV_STATE_CHANGE.
type DeviceState struct {
	Init   uint8
	AdvSub uint8
	Adv    uint8
	Scan   uint8
	Conn   uint8
	Cause  uint16
}

// GAPMsg is a decoded T_IO_MSG of the GAP_MSG_* subtypes.
//
// Only the fields listed next to the subtype are valid.
type GAPMsg struct {
	Subtype uint16
	// ConnID is valid for every subtype but GAPMsgDevStateChange.
	ConnID uint8
	// State is valid for GAPMsgConnStateChange, GAPMsgConnParamUpdate and GAPMsgAuthStateChange.
	State uint8
	// Status is the disconnect or update cause for the subtypes that have State.
	Status uint16
	// MTU is valid for GAPMsgConnMTUInfo.
	MTU uint16
	// Device is valid for GAPMsgDevStateChange.
	Device DeviceState
}

// DiscoveryKind tells which discovery RPC produced a DiscoveryResult.
type DiscoveryKind uint8

// Discovery result kinds.
const (
	DiscoveryNone DiscoveryKind = iota
	DiscoveryService
	DiscoveryCharacteristic
	DiscoveryDescriptor
)

// DiscoveryResult is one decoded discovery element.
type DiscoveryResult struct {
	Kind DiscoveryKind
	// StartHandle and EndHandle bound a service.
	StartHandle uint16
	EndHandle   uint16
	// DeclHandle, Properties and ValueHandle describe a characteristic.
	DeclHandle  uint16
	Properties  uint16
	ValueHandle uint16
	// Handle is the descriptor handle.
	Handle uint16
	// UUID is in ATT wire order, UUID[0] is the least significant byte.
	// UUIDLen is 2 or 16, and 0 for service-by-UUID results.
	UUID    [16]byte
	UUIDLen uint8
}

// GATTCCallback is a decoded T_BLE_CLIENT_CB_DATA with the extra data of the callback.
//
// Only the fields listed next to the type are valid.
type GATTCCallback struct {
	// Type is one of the ClientCB constants.
	Type uint8
	// State is valid for ClientCBDiscoveryState, one of the DiscState constants.
	State uint8
	// Discovery is valid for ClientCBDiscoveryResult.
	Discovery DiscoveryResult
	// Status and Handle are valid for ClientCBReadResult and ClientCBWriteResult,
	// Handle also for ClientCBNotifInd.
	Status uint16
	Handle uint16
	// WriteType is valid for ClientCBWriteResult.
	WriteType WriteType
	// Notify is valid for ClientCBNotifInd, false means an indication.
	Notify bool
	// ConnID is valid for ClientCBDisconnect.
	ConnID uint8
	// Value is valid for ClientCBReadResult and ClientCBNotifInd. It aliases the
	// receive buffer, so it is only valid until the handler returns.
	Value []byte
}
