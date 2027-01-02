package rtl8720dn

import (
	"encoding/binary"
	"fmt"
	"io"
)

// eRPC message types (erpc_message_buffer / codec: kInvocationMessage and friends).
const (
	msgInvocation   = 0
	msgOneway       = 1
	msgReply        = 2
	msgNotification = 3
)

const (
	frameHeaderLen   = 4
	messageHeaderLen = 8

	// rxBufLen bounds an inbound message including its 8 byte header. Larger
	// callbacks are drained and answered with an error result.
	rxBufLen = 8 + 600

	// MaxReadReplyLen is the longest value the driver sends as the reply to a GATT read request.
	MaxReadReplyLen = 128

	// txBufLen holds a reply: frame header, message header, read_cb_data
	// (length prefix and value) and the int32 result.
	txBufLen = frameHeaderLen + messageHeaderLen + 4 + MaxReadReplyLen + 4
)

// callbackServer owns the buffers used to serve device-initiated calls.
// They are separate from payload and startWriteMessageBuf so a callback cannot disturb a pending call.
//
// It implements the generated rpc_ble_callback_handler and rpc_wifi_callback_handler.
type callbackServer struct {
	rx [rxBufLen]byte
	tx [txBufLen]byte
	// ble gets the BLE callbacks, see SetBLECallbackHandler.
	ble BLECallbackHandler
	// mtuDone has a bit per connection ID whose ATT MTU exchange has finished, see ErrBLEMTUPending.
	mtuDone uint32
}

// server returns the callback server, allocating it on first use.
func (r *rtl8720dn) server() *callbackServer {
	if r.srv == nil {
		r.srv = &callbackServer{}
	}
	return r.srv
}

// wantsServer reports whether an inbound message needs the callback server.
// Other inbound messages are drained and dropped without allocating.
func wantsServer(typ, service byte) bool {
	switch service {
	case krpc_ble_callback_service_id:
		return typ == msgInvocation || typ == msgOneway
	case krpc_wifi_callback_service_id:
		return typ == msgInvocation
	}
	return false
}

// dispatch serves one inbound invocation or oneway message that receive left in
// the server rx buffer. kept is false when the message was too large to store.
func (r *rtl8720dn) dispatch(typ byte, length int, kept bool) error {
	hdr := r.hdr[:]
	fid, service := hdr[1], hdr[2]
	seq := binary.LittleEndian.Uint32(hdr[4:8])

	if !wantsServer(typ, service) {
		if typ == msgInvocation && r.captureRPCErr {
			return errUnsupportedInvocation
		}
		return nil
	}
	s := r.server()
	reply := s.tx[frameHeaderLen:]
	if !kept {
		if typ == msgInvocation && service == krpc_ble_callback_service_id {
			w := serverWriter{b: reply}
			w.header(fid, service, seq)
			w.u32(uint32(AppResultInsufficientResources))
			return r.writeReply(w.n)
		}
		return nil
	}

	args := s.rx[messageHeaderLen:length]
	var n int
	var err error
	switch service {
	case krpc_ble_callback_service_id:
		n, err = serve_rpc_ble_callback(s, fid, seq, args, reply)
	case krpc_wifi_callback_service_id:
		n, err = serve_rpc_wifi_callback(s, fid, seq, args, reply)
	}
	if err != nil {
		// A request that cannot be decoded gets no reply.
		return nil
	}
	if typ != msgInvocation || n == 0 {
		return nil
	}
	return r.writeReply(n)
}

// writeReply sends the n byte reply message that the generated server left in tx after the frame header.
func (r *rtl8720dn) writeReply(n int) error {
	tx := r.server().tx[:]
	body := tx[frameHeaderLen : frameHeaderLen+n]
	binary.LittleEndian.PutUint16(tx[0:], uint16(len(body)))
	binary.LittleEndian.PutUint16(tx[2:], computeCRC16(body))
	frame := tx[:frameHeaderLen+len(body)]
	if r.debug {
		fmt.Printf("tx : %2d : ", len(frame))
		dumpHex(frame)
		fmt.Printf("\r\n")
	}
	w, err := r.uart.Write(frame)
	if err == nil && w != len(frame) {
		err = io.ErrShortWrite
	}
	return err
}

// The driver does not use lwIP raw callbacks, so rpc_wifi_callback only needs
// the minimal replies that let the device continue: ERR_OK for every call.

func (s *callbackServer) rpc_wifi_event_callback(event []byte) {}

func (s *callbackServer) rpc_wifi_dns_found(hostname string, ipaddr []byte, arg []byte) {}

func (s *callbackServer) rpc_tcpip_api_call_fn(fn uint32, call []byte) int32 { return 0 }

func (s *callbackServer) rpc_tcp_connected_fn(fn uint32, arg []byte, tpcb []byte, err_val int32) int32 {
	return 0
}

func (s *callbackServer) rpc_tcp_recv_fn(fn uint32, arg []byte, tpcb []byte, p_data []byte, p_addr []byte, err_val int32) int32 {
	return 0
}

func (s *callbackServer) rpc_tcp_accept_fn(fn uint32, arg []byte, newpcb []byte, err_val int32) int32 {
	return 0
}

func (s *callbackServer) rpc_tcp_err_fn(fn uint32, arg []byte, err_val int32) int32 { return 0 }

func (s *callbackServer) rpc_tcp_sent_fn(fn uint32, arg []byte, tpcb []byte, length uint16) int32 {
	return 0
}

func (s *callbackServer) rpc_tcp_poll_fn(fn uint32, arg []byte, tpcb []byte) int32 { return 0 }

// resetLinks forgets the state of every link, as after a reset of the module.
func (r *rtl8720dn) resetLinks() {
	if r.srv != nil {
		r.srv.mtuDone = 0
	}
}
