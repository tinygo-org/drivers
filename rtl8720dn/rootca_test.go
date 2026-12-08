//go:build rtl8720dn_hosttest

package rtl8720dn

import (
	"bytes"
	"encoding/binary"
	"machine"
	"net/netip"
	"strings"
	"testing"

	"tinygo.org/x/drivers/netdev"
)

const (
	rpcTLSClientCreate byte = 0x01
	rpcTLSInit         byte = 0x03
	rpcTLSSetTimeout   byte = 0x05
	rpcTLSGetSocket    byte = 0x06
	rpcTLSSetRootCA    byte = 0x08
	rpcTLSStartClient  byte = 0x12
)

type tlsRPCReply struct {
	method byte
	result uint32
}

func newDeviceWithTLSReplies(replies ...tlsRPCReply) (*rtl8720dn, *bytes.Buffer) {
	var input bytes.Buffer
	for seq, reply := range replies {
		msg := make([]byte, 8)
		copy(msg, []byte{0, reply.method, 0x11, 1})
		binary.LittleEndian.PutUint32(msg[4:], uint32(seq))
		input.Write(tlsReply(msg, int32(reply.result)))
	}
	output := new(bytes.Buffer)
	r := New(&Config{})
	r.uart = &machine.UART{Reader: &input, Writer: output}
	return r, output
}

func readTLSRequests(t *testing.T, output *bytes.Buffer) [][]byte {
	t.Helper()
	var requests [][]byte
	data := output.Bytes()
	for len(data) != 0 {
		if len(data) < 4 {
			t.Fatal("Short request header")
		}
		n := int(binary.LittleEndian.Uint16(data))
		if n < 8 || len(data) < n+4 {
			t.Fatal("Invalid request length")
		}
		msg := data[4 : n+4]
		if computeCRC16(msg) != binary.LittleEndian.Uint16(data[2:]) {
			t.Fatal("Invalid request CRC")
		}
		if msg[0] != 0 || msg[2] != 0x11 || msg[3] != 1 || binary.LittleEndian.Uint32(msg[4:]) != uint32(len(requests)) {
			t.Fatal("Invalid request header")
		}
		requests = append(requests, msg)
		data = data[n+4:]
	}
	return requests
}

func requireTLSSocket(t *testing.T, r *rtl8720dn, want int) {
	t.Helper()
	fd, err := r.Socket(netdev.AF_INET, netdev.SOCK_STREAM, netdev.IPPROTO_TLS)
	if err != nil || fd != want {
		t.Fatalf("Socket = %d, %v; want %d", fd, err, want)
	}
}

func checkTLSRPCMethods(t *testing.T, requests [][]byte, want []byte) {
	t.Helper()
	var got []byte
	for _, request := range requests {
		got = append(got, request[1])
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("Methods = %v; want %v", got, want)
	}
}

func checkRootCAPayload(t *testing.T, request []byte, client uint32, pem string) {
	t.Helper()
	if len(request) != 16+len(pem) || binary.LittleEndian.Uint32(request[8:]) != client ||
		binary.LittleEndian.Uint32(request[12:]) != uint32(len(pem)) || string(request[16:]) != pem {
		t.Fatal("CA request does not match the client and PEM data")
	}
}

func TestRootCAOrderingAndEncoding(t *testing.T) {
	for _, result := range []uint32{0, 0xffffffff} {
		r, output := newDeviceWithTLSReplies(
			tlsRPCReply{rpcTLSClientCreate, 100},
			tlsRPCReply{rpcTLSInit, 0},
			tlsRPCReply{rpcTLSSetTimeout, 0},
			tlsRPCReply{rpcTLSSetRootCA, result},
			tlsRPCReply{rpcTLSStartClient, 7},
			tlsRPCReply{rpcTLSGetSocket, 7},
		)
		pem := "-----BEGIN CERTIFICATE-----\nfirst\n-----END CERTIFICATE-----\n" +
			"-----BEGIN CERTIFICATE-----\nsecond\n-----END CERTIFICATE-----\n"
		if err := r.SetRootCA(pem); err != nil {
			t.Fatal(err)
		}
		if output.Len() != 0 {
			t.Fatal("Configuration sent an RPC request")
		}
		requireTLSSocket(t, r, 100)
		if err := r.Connect(100, "test.example", netip.MustParseAddrPort("192.0.2.1:443")); err != nil {
			t.Fatal(err)
		}
		requests := readTLSRequests(t, output)
		checkTLSRPCMethods(t, requests, []byte{
			rpcTLSClientCreate, rpcTLSInit, rpcTLSSetTimeout, rpcTLSSetRootCA,
			rpcTLSStartClient, rpcTLSGetSocket,
		})
		checkRootCAPayload(t, requests[3], 100, pem)
		for _, request := range requests[1:] {
			if binary.LittleEndian.Uint32(request[8:]) != 100 {
				t.Fatal("Request uses the wrong client")
			}
		}
	}
}

func TestRootCAEmpty(t *testing.T) {
	for _, clear := range []bool{false, true} {
		r, output := newDeviceWithTLSReplies(
			tlsRPCReply{rpcTLSClientCreate, 100},
			tlsRPCReply{rpcTLSInit, 0},
			tlsRPCReply{rpcTLSSetTimeout, 0},
			tlsRPCReply{rpcTLSStartClient, 7},
			tlsRPCReply{rpcTLSGetSocket, 7},
		)
		if clear {
			if err := r.SetRootCA("old"); err != nil {
				t.Fatal(err)
			}
			if err := r.SetRootCA(""); err != nil {
				t.Fatal(err)
			}
		}
		requireTLSSocket(t, r, 100)
		if err := r.Connect(100, "test.example", netip.MustParseAddrPort("192.0.2.1:443")); err != nil {
			t.Fatal(err)
		}
		checkTLSRPCMethods(t, readTLSRequests(t, output), []byte{
			rpcTLSClientCreate, rpcTLSInit, rpcTLSSetTimeout,
			rpcTLSStartClient, rpcTLSGetSocket,
		})
	}
}

func TestRootCASizeAndNUL(t *testing.T) {
	r, output := newDeviceWithTLSReplies(
		tlsRPCReply{rpcTLSClientCreate, 100},
		tlsRPCReply{rpcTLSInit, 0},
		tlsRPCReply{rpcTLSSetTimeout, 0},
		tlsRPCReply{rpcTLSSetRootCA, 0},
	)
	pem := strings.Repeat("x", 4080)
	if err := r.SetRootCA(pem); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{pem + "x", strings.Repeat("x", 65536), "before\x00after", strings.Repeat("é", 2041)} {
		if err := r.SetRootCA(invalid); err == nil {
			t.Fatal("Invalid configuration was accepted")
		}
		if r.rootCA != pem || output.Len() != 0 {
			t.Fatal("Invalid configuration changed or transmitted the CA data")
		}
	}
	requireTLSSocket(t, r, 100)
	requests := readTLSRequests(t, output)
	checkTLSRPCMethods(t, requests, []byte{rpcTLSClientCreate, rpcTLSInit, rpcTLSSetTimeout, rpcTLSSetRootCA})
	checkRootCAPayload(t, requests[3], 100, pem)
	if len(requests[3]) != 4096 {
		t.Fatal("Maximum CA request does not have 4096 bytes")
	}
}

func TestRootCAExistingAndNewClients(t *testing.T) {
	r, output := newDeviceWithTLSReplies(
		tlsRPCReply{rpcTLSClientCreate, 100}, tlsRPCReply{rpcTLSInit, 0},
		tlsRPCReply{rpcTLSSetTimeout, 0}, tlsRPCReply{rpcTLSSetRootCA, 0},
		tlsRPCReply{rpcTLSClientCreate, 200}, tlsRPCReply{rpcTLSInit, 0},
		tlsRPCReply{rpcTLSSetTimeout, 0}, tlsRPCReply{rpcTLSSetRootCA, 0},
		tlsRPCReply{rpcTLSStartClient, 7}, tlsRPCReply{rpcTLSGetSocket, 7},
		tlsRPCReply{rpcTLSStartClient, 8}, tlsRPCReply{rpcTLSGetSocket, 8},
		tlsRPCReply{rpcTLSClientCreate, 300}, tlsRPCReply{rpcTLSInit, 0},
		tlsRPCReply{rpcTLSSetTimeout, 0},
	)
	if err := r.SetRootCA("first"); err != nil {
		t.Fatal(err)
	}
	requireTLSSocket(t, r, 100)
	if err := r.SetRootCA("second"); err != nil {
		t.Fatal(err)
	}
	requireTLSSocket(t, r, 200)
	if err := r.SetRootCA(""); err != nil {
		t.Fatal(err)
	}
	for _, fd := range []int{100, 200} {
		if err := r.Connect(fd, "test.example", netip.MustParseAddrPort("192.0.2.1:443")); err != nil {
			t.Fatal(err)
		}
	}
	requireTLSSocket(t, r, 300)
	requests := readTLSRequests(t, output)
	checkTLSRPCMethods(t, requests, []byte{
		rpcTLSClientCreate, rpcTLSInit, rpcTLSSetTimeout, rpcTLSSetRootCA,
		rpcTLSClientCreate, rpcTLSInit, rpcTLSSetTimeout, rpcTLSSetRootCA,
		rpcTLSStartClient, rpcTLSGetSocket, rpcTLSStartClient, rpcTLSGetSocket,
		rpcTLSClientCreate, rpcTLSInit, rpcTLSSetTimeout,
	})
	checkRootCAPayload(t, requests[3], 100, "first")
	checkRootCAPayload(t, requests[7], 200, "second")
}
