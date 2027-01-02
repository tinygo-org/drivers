package rtl8720dn

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"machine"
	"runtime"
	"time"
)

var (
	headerBuf            [4]byte
	readBuf              [4]byte
	startWriteMessageBuf [1024]byte
	payload              [2048]byte
)

const (
	xVersion = 1
)

// defaultReplyTimeout bounds how long the BLE API waits for the module before it fails the call.
const defaultReplyTimeout = 5 * time.Second

type blockingUARTReader struct {
	uart *machine.UART
	// deadline ends the wait for data when it is not the zero time.
	deadline time.Time
}

func (r blockingUARTReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for {
		n, err := r.uart.Read(p)
		if n != 0 || err != nil {
			return n, err
		}
		if !r.deadline.IsZero() && time.Now().After(r.deadline) {
			return 0, ErrBLETimeout
		}
		runtime.Gosched()
	}
}

func startWriteMessage(msgType, service, requestNumber, sequence uint32) []byte {
	startWriteMessageBuf[0] = byte(msgType)
	startWriteMessageBuf[1] = byte(requestNumber)
	startWriteMessageBuf[2] = byte(service)
	startWriteMessageBuf[3] = byte(xVersion)

	startWriteMessageBuf[4] = byte(sequence)
	startWriteMessageBuf[5] = byte(sequence >> 8)
	startWriteMessageBuf[6] = byte(sequence >> 16)
	startWriteMessageBuf[7] = byte(sequence >> 24)

	return startWriteMessageBuf[:8]
}

func (r *rtl8720dn) performRequest(msg []byte) {
	r.rpcErr = nil
	crc := computeCRC16(msg)
	headerBuf[0] = byte(len(msg))
	headerBuf[1] = byte(len(msg) >> 8)
	headerBuf[2] = byte(crc)
	headerBuf[3] = byte(crc >> 8)

	for _, b := range [2][]byte{headerBuf[:], msg} {
		if r.debug {
			fmt.Printf("tx : %2d : ", len(b))
			dumpHex(b)
			fmt.Printf("\r\n")
		}
		n, err := r.uart.Write(b)
		if (r.captureRPCErr || r.track) && (err != nil || n != len(b)) {
			if err == nil {
				err = io.ErrShortWrite
			}
			r.rpcErr = err
			return
		}
	}
}

func dumpHex(b []byte) {
	for i := range b {
		if i == 0 {
			fmt.Printf("%02X", b[i])
		} else {
			fmt.Printf(" %02X", b[i])
		}
	}
}

func (r *rtl8720dn) dumpRead(b []byte) {
	if r.debug {
		fmt.Printf("rx : %2d : ", len(b))
		dumpHex(b)
		fmt.Printf("\r\n")
	}
}

var (
	errInvalidCRC            = errors.New("invalid RPC response CRC")
	errInvalidHeader         = errors.New("invalid RPC response header")
	errUnsupportedInvocation = errors.New("unsupported incoming RPC invocation")
)

// read waits for the reply to the call just sent. Invocations and oneway
// messages that arrive in the meantime are served, so a device callback never
// gets mistaken for the reply.
func (r *rtl8720dn) read() {
	strict := r.captureRPCErr
	if strict || r.track {
		defer func() {
			if r.rpcErr != nil {
				clear(payload[:12])
			}
		}()
	}
	if (strict || r.track) && r.rpcErr != nil {
		return
	}
	// Snapshot the pending call so nothing served meanwhile can change what a reply must match.
	fid, service, seq := startWriteMessageBuf[1], startWriteMessageBuf[2], uint32(r.seq)
	for {
		reply, err := r.receive(true, fid, service, seq)
		if err != nil {
			r.rpcErr = err
			return
		}
		if reply {
			return
		}
	}
}

// poll serves up to max inbound messages that are already buffered and returns how many it read.
func (r *rtl8720dn) poll(max int) (int, error) {
	n := 0
	for n < max && r.uart.Buffered() > 0 {
		if _, err := r.receive(false, 0, 0, 0); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// receive reads and routes one frame. It reports true when the frame is the
// reply to the pending call, which is then left in payload.
//
// Replies go to payload, callbacks to the server buffers and the rest is drained.
// With captureRPCErr set protocol violations are errors, otherwise frames are skipped.
func (r *rtl8720dn) receive(pending bool, fid, service byte, seq uint32) (bool, error) {
	strict := r.captureRPCErr
	reader := blockingUARTReader{uart: r.uart}
	if r.track {
		// The Wi-Fi calls can take longer, so only the BLE API gives up on the module.
		d := r.replyTimeout
		if d == 0 {
			d = defaultReplyTimeout
		}
		reader.deadline = time.Now().Add(d)
	}

	n, err := io.ReadFull(reader, readBuf[:])
	r.dumpRead(readBuf[:n])
	if err != nil {
		return false, err
	}
	length := int(binary.LittleEndian.Uint16(readBuf[:2]))
	want := binary.LittleEndian.Uint16(readBuf[2:])
	if length < messageHeaderLen || length > len(payload) {
		return false, fmt.Errorf("invalid RPC frame length %d", length)
	}

	// The first 8 bytes tell the message type and service, which pick the destination buffer.
	n, err = io.ReadFull(reader, r.hdr[:])
	r.dumpRead(r.hdr[:n])
	if err != nil {
		return false, err
	}
	typ := r.hdr[0]
	crc := updateCRC16(crcStart, r.hdr[:])

	var dst []byte
	if typ == msgReply {
		dst = payload[:]
	} else if wantsServer(typ, r.hdr[2]) {
		if s := r.server(); length <= len(s.rx) {
			dst = s.rx[:]
		}
	}
	kept := dst != nil
	if kept {
		copy(dst, r.hdr[:])
		body := dst[messageHeaderLen:length]
		n, err = io.ReadFull(reader, body)
		r.dumpRead(body[:n])
		if err != nil {
			return false, err
		}
		crc = updateCRC16(crc, body)
	} else {
		// Drained frames still get their CRC checked. payload is free scratch here
		// because no reply is waiting to be decoded.
		body := payload[:length-messageHeaderLen]
		n, err = io.ReadFull(reader, body)
		r.dumpRead(body[:n])
		if err != nil {
			return false, err
		}
		crc = updateCRC16(crc, body)
	}

	if crc != want {
		if strict {
			return false, errInvalidCRC
		}
		fmt.Printf("err CRC16: got %04X want %04X\r\n", crc, want)
		if typ != msgReply {
			return false, nil
		}
	}
	if r.hdr[3] != xVersion {
		if strict {
			return false, errInvalidHeader
		}
		return false, nil
	}

	switch typ {
	case msgReply:
		gotSeq := binary.LittleEndian.Uint32(payload[4:8])
		if strict {
			if length != 12 {
				return false, fmt.Errorf("invalid RPC response length %d", length)
			}
			if payload[1] != fid || payload[2] != service || gotSeq != seq {
				return false, errInvalidHeader
			}
			return true, nil
		}
		if pending && payload[1] == fid && payload[2] == service && gotSeq == seq {
			return true, nil
		}
		return false, nil
	case msgInvocation, msgOneway:
		return false, r.dispatch(typ, length, kept)
	case msgNotification:
		return false, nil
	}
	if strict {
		return false, fmt.Errorf("invalid RPC message type %d", typ)
	}
	return false, nil
}
