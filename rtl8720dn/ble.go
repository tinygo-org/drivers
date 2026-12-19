package rtl8720dn

// The methods of BLE send one RPC to the module each and block until it replies.
// The callbacks of the module are handed to the BLECallbackHandler while a call waits
// and in Poll. Call Poll regularly, the device blocks on every callback until the host answers.

const pollBatch = 8

// Parameter IDs of the GAP get_param and set_param RPCs.
const (
	gapParamBDAddr     RPC_T_GAP_PARAM_TYPE    = 0x200 // read only, 6 bytes
	gapParamDeviceName RPC_T_GAP_LE_PARAM_TYPE = 0x222
)

// BLE is the Bluetooth LE interface of the module. Get it from the driver with BLE.
type BLE struct {
	r *rtl8720dn
}

// BLE returns the BLE interface of the driver.
func (r *rtl8720dn) BLE() *BLE {
	r.ble.r = r
	return &r.ble
}

func (b *BLE) begin() {
	b.r.mu.Lock()
	b.r.track = true
}

func (b *BLE) end() {
	b.r.track = false
	b.r.mu.Unlock()
}

// ready fails when the UART is not set up. Callers hold the lock.
func (b *BLE) ready() error {
	if b.r.uart == nil {
		return ErrBLENotInitialized
	}
	return nil
}

// linkReady fails with ErrBLEMTUPending until the ATT MTU exchange of the link has finished.
// Callers hold the lock.
func (b *BLE) linkReady(connID uint8) error {
	if s := b.r.srv; s == nil || !s.mtuFinished(connID) {
		return ErrBLEMTUPending
	}
	return nil
}

func (b *BLE) cause(c RPC_T_GAP_CAUSE) error {
	if err := b.r.rpcErr; err != nil {
		return err
	}
	if c != RPC_T_GAP_CAUSE(GAPCauseSuccess) {
		return GAPCause(c)
	}
	return nil
}

func (b *BLE) succeeded(ok bool) error {
	if err := b.r.rpcErr; err != nil {
		return err
	}
	if !ok {
		return ErrBLEFailed
	}
	return nil
}

// PowerOn resets the module and sets up the UART, unless that has happened already.
// NetConnect resets the module too, so start WiFi first and call PowerOn afterwards.
func (b *BLE) PowerOn() error {
	b.begin()
	defer b.end()
	r := b.r
	if r.powered {
		return nil
	}
	if r.cfg == nil {
		return ErrBLENotInitialized
	}
	return r.powerOn()
}

// Init calls rpc_ble_init. The stack may be on already, which is not a failure.
func (b *BLE) Init() error {
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return err
	}
	b.r.rpc_ble_init()
	return b.r.rpcErr
}

// ServerInit calls rpc_ble_server_init for at most num GATT server apps, see MaxServerApps.
func (b *BLE) ServerInit(num uint8) error {
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return err
	}
	b.r.rpc_ble_server_init(num)
	return b.r.rpcErr
}

// ClientInit calls rpc_ble_client_init for at most num GATT client apps, see MaxClientApps.
func (b *BLE) ClientInit(num uint8) error {
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return err
	}
	b.r.rpc_ble_client_init(num)
	return b.r.rpcErr
}

// SetDeviceName sets the GAP device name, at most MaxDeviceNameLen bytes.
func (b *BLE) SetDeviceName(name string) error {
	if len(name) > MaxDeviceNameLen {
		return ErrBLEInvalidArgument
	}
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return err
	}
	var buf [deviceNameBufLen]byte
	copy(buf[:], name)
	return b.cause(b.r.rpc_le_set_gap_param(gapParamDeviceName, buf[:]))
}

// Address returns the BD address of the module, in the order of ScanReport.Addr.
func (b *BLE) Address() ([6]byte, error) {
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return [6]byte{}, err
	}
	var addr [6]byte
	if err := b.cause(b.r.rpc_gap_get_param(gapParamBDAddr, addr[:])); err != nil {
		return [6]byte{}, err
	}
	return addr, nil
}

// SetMTU sets the largest ATT MTU the device accepts. Call it before Start.
func (b *BLE) SetMTU(mtu uint16) error {
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return err
	}
	b.r.rpc_gap_config_max_mtu_size(mtu)
	return b.r.rpcErr
}

// Start starts the BLE task and blocks until the stack is ready.
func (b *BLE) Start() error {
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return err
	}
	b.r.rpc_ble_start()
	return b.r.rpcErr
}

// Deinit stops the BLE stack.
func (b *BLE) Deinit() error {
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return err
	}
	b.r.rpc_ble_deinit()
	b.r.resetLinks()
	return b.r.rpcErr
}

// SetAdvParam sets one advertising parameter, see the AdvParam constants for the IDs.
// The value is little endian and its size depends on the parameter.
func (b *BLE) SetAdvParam(param RPC_T_LE_ADV_PARAM_TYPE, value []byte) error {
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return err
	}
	return b.cause(b.r.rpc_le_adv_set_param(param, value))
}

// AdvStart starts advertising. Call Start first.
func (b *BLE) AdvStart() error {
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return err
	}
	return b.cause(b.r.rpc_le_adv_start())
}

// AdvStop stops advertising.
func (b *BLE) AdvStop() error {
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return err
	}
	return b.cause(b.r.rpc_le_adv_stop())
}

// SetScanParam sets one scan parameter, see the ScanParam constants for the IDs.
// The value is little endian and its size depends on the parameter.
func (b *BLE) SetScanParam(param RPC_T_LE_SCAN_PARAM_TYPE, value []byte) error {
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return err
	}
	return b.cause(b.r.rpc_le_scan_set_param(param, value))
}

// ScanStart starts scanning until ScanStop. Reports arrive in HandleGAPCallback as GAPCallbackScanInfo.
func (b *BLE) ScanStart() error {
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return err
	}
	return b.cause(b.r.rpc_le_scan_start())
}

// ScanStartTimed scans for ms milliseconds and then reports GAPCallbackScanComplete.
func (b *BLE) ScanStartTimed(ms uint32) error {
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return err
	}
	return b.cause(b.r.rpc_le_scan_timer_start(ms))
}

// ScanStop stops scanning.
func (b *BLE) ScanStop() error {
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return err
	}
	return b.cause(b.r.rpc_le_scan_stop())
}

// AddClient registers a GATT client and returns its client ID.
func (b *BLE) AddClient() (uint8, error) {
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return 0, err
	}
	id := b.r.rpc_ble_add_client(0, maxLinks)
	return id, b.r.rpcErr
}

// SetConnParams sets the parameters used by the next Connect. Intervals are in
// units of 1.25 ms, SupvTout in 10 ms and the scan fields and CeLen* in 0.625 ms.
func (b *BLE) SetConnParams(p RPC_T_GAP_LE_CONN_REQ_PARAM) error {
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return err
	}
	return b.cause(b.r.rpc_le_set_conn_param(0, p)) // 0 is GAP_CONN_PARAM_1M
}

// UpdateConnParams asks to change the parameters of an established connection.
// The outcome arrives as GAPMsgConnParamUpdate.
func (b *BLE) UpdateConnParams(connID uint8, p RPC_T_GAP_LE_CONN_REQ_PARAM) error {
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return err
	}
	return b.cause(b.r.rpc_le_update_conn_param(connID, p.ConnIntervalMin, p.ConnIntervalMax, p.ConnLatency, p.SupvTout, p.CeLenMin, p.CeLenMax))
}

// Connect starts a connection to addr. The result arrives as GAPMsgConnStateChange.
// addr is in the order reported by ScanReport.Addr and timeoutMs is the scan timeout.
func (b *BLE) Connect(addr [6]byte, t AddrType, timeoutMs uint16) error {
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return err
	}
	const localPublic = 0 // RPC_GAP_LOCAL_ADDR_LE_PUBLIC
	return b.cause(b.r.rpc_le_connect(0, addr[:], RPC_T_GAP_REMOTE_ADDR_TYPE(t), localPublic, timeoutMs))
}

// ConnID looks up the connection ID of a connected peer.
func (b *BLE) ConnID(addr [6]byte, t AddrType) (uint8, error) {
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return 0, err
	}
	var id uint8
	ok := b.r.rpc_le_get_conn_id(addr[:], uint8(t), &id)
	return id, b.succeeded(ok)
}

// ConnAddr returns the address of the peer of a connection, in the order of ScanReport.Addr.
// GAPMsgConnStateChange carries only the connection ID, so look the address up after the event.
func (b *BLE) ConnAddr(connID uint8) ([6]byte, AddrType, error) {
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return [6]byte{}, 0, err
	}
	var addr [6]byte
	var t uint8
	ok := b.r.rpc_le_get_conn_addr(connID, addr[:], &t)
	if err := b.succeeded(ok); err != nil {
		return [6]byte{}, 0, err
	}
	return addr, AddrType(t), nil
}

// Disconnect terminates a connection.
func (b *BLE) Disconnect(connID uint8) error {
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return err
	}
	return b.cause(b.r.rpc_le_disconnect(connID))
}

// DiscoverPrimaryServices starts discovery of all primary services. Results arrive as ClientCBDiscoveryResult.
// Like the other discovery calls, ReadAttr and WriteAttr with a request it returns ErrBLEMTUPending
// until the ATT MTU exchange of the link has finished.
func (b *BLE) DiscoverPrimaryServices(connID, clientID uint8) error {
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return err
	}
	if err := b.linkReady(connID); err != nil {
		return err
	}
	return b.cause(b.r.rpc_client_all_primary_srv_discovery(connID, clientID))
}

// DiscoverServiceByUUID16 starts discovery of the primary service with a 16-bit UUID.
func (b *BLE) DiscoverServiceByUUID16(connID, clientID uint8, uuid uint16) error {
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return err
	}
	if err := b.linkReady(connID); err != nil {
		return err
	}
	return b.cause(b.r.rpc_client_by_uuid_srv_discovery(connID, clientID, uuid))
}

// DiscoverServiceByUUID128 starts discovery of the primary service with a 128-bit UUID in ATT wire order.
func (b *BLE) DiscoverServiceByUUID128(connID, clientID uint8, uuid [16]byte) error {
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return err
	}
	if err := b.linkReady(connID); err != nil {
		return err
	}
	return b.cause(b.r.rpc_client_by_uuid128_srv_discovery(connID, clientID, uuid[:]))
}

// DiscoverCharacteristics starts discovery of the characteristics in a handle range.
func (b *BLE) DiscoverCharacteristics(connID, clientID uint8, start, end uint16) error {
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return err
	}
	if err := b.linkReady(connID); err != nil {
		return err
	}
	return b.cause(b.r.rpc_client_all_char_discovery(connID, clientID, start, end))
}

// DiscoverDescriptors starts discovery of the descriptors in a handle range.
func (b *BLE) DiscoverDescriptors(connID, clientID uint8, start, end uint16) error {
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return err
	}
	if err := b.linkReady(connID); err != nil {
		return err
	}
	return b.cause(b.r.rpc_client_all_char_descriptor_discovery(connID, clientID, start, end))
}

// ReadAttr requests an attribute value. The value arrives as ClientCBReadResult.
func (b *BLE) ReadAttr(connID, clientID uint8, handle uint16) error {
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return err
	}
	if err := b.linkReady(connID); err != nil {
		return err
	}
	return b.cause(b.r.rpc_client_attr_read(connID, clientID, handle))
}

// WriteAttr writes an attribute. A WriteRequest is confirmed by ClientCBWriteResult.
// It returns ErrBLEMTUPending for a request until the ATT MTU exchange of the link has finished.
// A WriteCommand or WriteSignedCmd does not wait for it.
func (b *BLE) WriteAttr(connID, clientID uint8, t WriteType, handle uint16, data []byte) error {
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return err
	}
	if t != WriteCommand && t != WriteSignedCmd {
		if err := b.linkReady(connID); err != nil {
			return err
		}
	}
	return b.cause(b.r.rpc_client_attr_write(connID, clientID, RPC_T_GATT_WRITE_TYPE(t), handle, data))
}

// ConfirmIndication acknowledges an indication reported as ClientCBNotifInd with Notify false.
func (b *BLE) ConfirmIndication(connID uint8) error {
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return err
	}
	return b.cause(b.r.rpc_client_attr_ind_confirm(connID))
}

// validUUIDLen reports whether n is the size of a 16-bit or 128-bit UUID.
func validUUIDLen(n uint8) bool { return n == 2 || n == 16 }

// CreateService adds a GATT service and returns its app ID.
// uuid is in ATT wire order and uuidLen, 2 or 16, tells how much of it is used.
// Add the characteristics and descriptors, then call StartService.
func (b *BLE) CreateService(uuid [16]byte, uuidLen uint8, primary bool) (uint8, error) {
	if !validUUIDLen(uuidLen) {
		return 0, ErrBLEInvalidArgument
	}
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return 0, err
	}
	id := b.r.rpc_ble_create_service(uuid[:], uuidLen, primary)
	return id, b.r.rpcErr
}

// CreateChar adds a characteristic to a service and returns its attribute handle.
func (b *BLE) CreateChar(appID uint8, uuid [16]byte, uuidLen uint8, properties uint8, permissions uint32) (uint16, error) {
	if !validUUIDLen(uuidLen) {
		return 0, ErrBLEInvalidArgument
	}
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return 0, err
	}
	h := b.r.rpc_ble_create_char(appID, uuid[:], uuidLen, properties, permissions)
	return h, b.r.rpcErr
}

// CreateDesc adds a descriptor to a characteristic and returns its attribute handle.
// With the flag ATTRIB_FLAG_CCCD_APPL (0x10) CCCD changes are reported through
// HandleGATTSCallback as ServiceCBCCCD.
func (b *BLE) CreateDesc(appID uint8, charHandle uint16, uuid [16]byte, uuidLen uint8, flags uint8, permissions uint32, maxLen uint16, value []byte) (uint16, error) {
	if !validUUIDLen(uuidLen) {
		return 0, ErrBLEInvalidArgument
	}
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return 0, err
	}
	h := b.r.rpc_ble_create_desc(appID, charHandle, uuid[:], uuidLen, flags, permissions, maxLen, value)
	return h, b.r.rpcErr
}

// StartService publishes a service and returns the service ID used by server events.
func (b *BLE) StartService(appID uint8) (uint8, error) {
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return 0, err
	}
	id := b.r.rpc_ble_service_start(appID)
	return id, b.r.rpcErr
}

// DeleteService removes a service created with CreateService.
func (b *BLE) DeleteService(appID uint8) error {
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return err
	}
	return b.succeeded(b.r.rpc_ble_delete_service(appID))
}

// SendNotification sends a notification or indication for an attribute of a started service.
func (b *BLE) SendNotification(connID, serviceID uint8, attribIndex uint16, data []byte, t PDUType) error {
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return err
	}
	return b.succeeded(b.r.rpc_server_send_data(connID, serviceID, attribIndex, data, RPC_T_GATT_PDU_TYPE(t)))
}

// Poll serves the device callbacks that are already buffered and returns how many it handled.
// They are passed to the BLECallbackHandler. It does not wait when nothing is pending.
func (b *BLE) Poll() (int, error) {
	b.begin()
	defer b.end()
	if err := b.ready(); err != nil {
		return 0, err
	}
	b.r.rpcErr = nil
	n, err := b.r.poll(pollBatch)
	return n, err
}
