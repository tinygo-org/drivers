//go:build tinygo

package espat

import (
	"bytes"
	"net/netip"
	"testing"

	"tinygo.org/x/drivers/netdev"
)

func TestUDPDatagramBoundaries(t *testing.T) {
	d := NewDevice(&Config{})
	d.socket.protocol = netdev.IPPROTO_UDP

	raw := []byte("+IPD,4:ABCD+IPD,6:123456+IPD,3:xyz")
	n := copy(d.response, raw)
	end, got, partial, err := d.parseIPD(n)
	if err != nil || !got || partial || end != 0 {
		t.Fatalf("parseIPD: end=%d got=%v partial=%v err=%v", end, got, partial, err)
	}

	var buf [16]byte

	// First datagram arrives intact without merging the second.
	r, err := d.ReadSocket(buf[:])
	if err != nil || r != 4 || !bytes.Equal(buf[:r], []byte("ABCD")) {
		t.Fatalf("pkt 1: r=%d data=%q err=%v", r, buf[:r], err)
	}

	// Short read truncates datagram 2 and discards its remainder.
	r, err = d.ReadSocket(buf[:2])
	if err != nil || r != 2 || !bytes.Equal(buf[:r], []byte("12")) {
		t.Fatalf("pkt 2: r=%d data=%q err=%v", r, buf[:r], err)
	}

	// Third datagram starts cleanly at its own boundary.
	r, err = d.ReadSocket(buf[:])
	if err != nil || r != 3 || !bytes.Equal(buf[:r], []byte("xyz")) {
		t.Fatalf("pkt 3: r=%d data=%q err=%v", r, buf[:r], err)
	}
	if len(d.data) != 0 || len(d.dgramLens) != 0 {
		t.Fatalf("expected empty queues, got data=%d dgramLens=%d", len(d.data), len(d.dgramLens))
	}
}

func TestTCPStreamConcatenation(t *testing.T) {
	d := NewDevice(&Config{})
	d.socket.protocol = netdev.IPPROTO_TCP

	raw := []byte("+IPD,4:ABCD+IPD,3:123")
	n := copy(d.response, raw)
	if _, _, _, err := d.parseIPD(n); err != nil {
		t.Fatal(err)
	}

	var buf [16]byte
	r, err := d.ReadSocket(buf[:])
	if err != nil || r != 7 || !bytes.Equal(buf[:r], []byte("ABCD123")) {
		t.Fatalf("tcp read: r=%d data=%q err=%v", r, buf[:r], err)
	}
}

func TestConnectHost(t *testing.T) {
	d := NewDevice(&Config{})
	none := netip.Addr{}
	ip := netip.MustParseAddr("10.0.0.2")
	for _, tc := range []struct {
		proto    int
		host     string
		ip       netip.Addr
		wantHost string
		wantErr  error
	}{
		// tls.Dial passes a host name and no address.
		{netdev.IPPROTO_TLS, "tinygo.org", none, "tinygo.org", nil},
		{netdev.IPPROTO_TLS, "", ip, "", nil},
		{netdev.IPPROTO_TLS, "", none, "", netdev.ErrFamilyNotSupported},
		{netdev.IPPROTO_TCP, "tinygo.org", ip, "", nil},
		{netdev.IPPROTO_TCP, "tinygo.org", none, "", netdev.ErrFamilyNotSupported},
		{netdev.IPPROTO_UDP, "", netip.MustParseAddr("::1"), "", netdev.ErrFamilyNotSupported},
	} {
		d.socket.protocol = tc.proto
		host, err := d.connectHost(tc.host, tc.ip)
		if host != tc.wantHost || err != tc.wantErr {
			t.Errorf("proto %d host %q ip %v: got %q, %v want %q, %v", tc.proto, tc.host, tc.ip, host, err, tc.wantHost, tc.wantErr)
		}
	}
}
