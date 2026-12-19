package w5100

import (
	"errors"
	"io"
	"net/netip"
	"time"

	"tinygo.org/x/drivers/netdev"
)

const ephemeralPortFirst = 49152

var (
	errNotTCP      = errors.New("w5100: not a TCP socket")
	errSockState   = errors.New("w5100: socket in wrong state")
	errConnect     = errors.New("w5100: connection refused")
	errMsgTooLarge = errors.New("w5100: message too large")
	errTimeout     = errors.New("w5100: timeout")
	errClosed      = errors.New("w5100: socket closed")
)

type socket struct {
	sockn uint8
	mode  uint8
	port  uint16
}

func (s *socket) reset() {
	s.mode = 0
	s.port = 0
}

// GetHostByName resolves the given host name with the configured Resolver.
func (d *Device) GetHostByName(name string) (netip.Addr, error) {
	d.mu.Lock()
	dns := d.dns
	d.mu.Unlock()

	if dns == nil {
		return netip.Addr{}, netdev.ErrNotSupported
	}
	return dns(name)
}

// Socket allocates a TCP or UDP socket.
func (d *Device) Socket(domain int, stype int, protocol int) (int, error) {
	if domain != netdev.AF_INET {
		return -1, netdev.ErrFamilyNotSupported
	}
	var mode uint8
	switch {
	case stype == netdev.SOCK_STREAM && protocol == netdev.IPPROTO_TCP:
		mode = sockModeTCP
	case stype == netdev.SOCK_DGRAM && protocol == netdev.IPPROTO_UDP:
		mode = sockModeUDP
	default:
		return -1, netdev.ErrProtocolNotSupported
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	fd, sock, err := d.freeSocket()
	if err != nil {
		return -1, err
	}
	sock.mode = mode
	return fd, nil
}

// Bind opens the socket on the port of addr. The address part is ignored.
func (d *Device) Bind(sockfd int, addr netip.AddrPort) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	sock, err := d.socket(sockfd)
	if err != nil {
		return err
	}
	sock.port = addr.Port()
	return d.open(sock)
}

// Connect sets the destination of the socket. For TCP it blocks until the
// connection is established or fails.
func (d *Device) Connect(sockfd int, host string, addr netip.AddrPort) error {
	ip := addr.Addr()
	if host != "" {
		var err error
		ip, err = d.GetHostByName(host)
		if err != nil {
			return err
		}
	}
	if !ip.Is4() {
		return errInvalidIP
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	sock, err := d.socket(sockfd)
	if err != nil {
		return err
	}
	if d.sockStatus(sock.sockn) == sockStatusClosed {
		if err := d.open(sock); err != nil {
			return err
		}
	}

	b := ip.As4()
	d.write(sockReg(sock.sockn, sockDestIP), b[:])
	d.writeUint16(sockReg(sock.sockn, sockDestPort), addr.Port())
	if sock.mode != sockModeTCP {
		return nil
	}

	d.sendCmd(sock.sockn, sockCmdConnect)
	for {
		switch d.sockStatus(sock.sockn) {
		case sockStatusEstablished:
			return nil
		case sockStatusClosed:
			if d.takeInt(sock.sockn, sockIntTimeout) != 0 {
				return errTimeout
			}
			return errConnect
		}
		d.wait(time.Time{})
	}
}

// Listen puts a bound TCP socket in the listen state. The backlog is ignored.
func (d *Device) Listen(sockfd int, _ int) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	sock, err := d.socket(sockfd)
	if err != nil {
		return err
	}
	if sock.mode != sockModeTCP {
		return errNotTCP
	}
	return d.listen(sock)
}

// Accept waits for a connection on a listening socket. The connection moves
// to a new socket and the listening socket listens again on a free hardware socket.
func (d *Device) Accept(sockfd int) (int, netip.AddrPort, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	lsock, err := d.socket(sockfd)
	if err != nil {
		return -1, netip.AddrPort{}, err
	}
	if lsock.mode != sockModeTCP {
		return -1, netip.AddrPort{}, errNotTCP
	}

	for {
		st := d.sockStatus(lsock.sockn)
		if st == sockStatusEstablished || st == sockStatusCloseWait {
			break
		}
		if st != sockStatusListen && st != sockStatusSynRecv {
			if err := d.relisten(lsock); err != nil {
				return -1, netip.AddrPort{}, err
			}
		}
		d.wait(time.Time{})
	}

	cfd, csock, err := d.freeSocket()
	if err != nil {
		return -1, netip.AddrPort{}, err
	}
	lsock.sockn, csock.sockn = csock.sockn, lsock.sockn
	csock.mode = sockModeTCP
	csock.port = lsock.port

	raddr := d.remoteAddr(csock.sockn)
	if err := d.relisten(lsock); err != nil {
		return -1, netip.AddrPort{}, err
	}
	return cfd, raddr, nil
}

// Send writes buf to the socket. It blocks until all data is sent or the deadline passes.
// A UDP datagram must fit in the 2 KB socket buffer.
func (d *Device) Send(sockfd int, buf []byte, _ int, deadline time.Time) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	sock, err := d.socket(sockfd)
	if err != nil {
		return 0, err
	}
	if sock.mode == sockModeUDP && len(buf) > sockBufSize {
		return 0, errMsgTooLarge
	}

	n := 0
	for n < len(buf) {
		free, err := d.waitTXFree(sock, len(buf)-n, deadline)
		if err != nil {
			return n, err
		}
		chunk := min(free, len(buf)-n)

		ptr := d.readUint16(sockReg(sock.sockn, sockTXWritePtr))
		d.writeTXBuf(sock.sockn, ptr, buf[n:n+chunk])
		d.writeUint16(sockReg(sock.sockn, sockTXWritePtr), ptr+uint16(chunk))
		d.sendCmd(sock.sockn, sockCmdSend)

		if err := d.waitSendOK(sock, deadline); err != nil {
			return n, err
		}
		n += chunk
	}
	return n, nil
}

// waitTXFree waits for TX buffer space. UDP waits for want bytes, TCP for any space.
func (d *Device) waitTXFree(sock *socket, want int, deadline time.Time) (int, error) {
	for {
		if sock.mode == sockModeTCP {
			st := d.sockStatus(sock.sockn)
			if st != sockStatusEstablished && st != sockStatusCloseWait {
				return 0, errClosed
			}
		}
		free := int(d.readUint16Stable(sockReg(sock.sockn, sockTXFreeSize)))
		if free >= want || (sock.mode == sockModeTCP && free > 0) {
			return free, nil
		}
		if !d.wait(deadline) {
			return 0, errTimeout
		}
	}
}

func (d *Device) waitSendOK(sock *socket, deadline time.Time) error {
	for {
		irq := d.takeInt(sock.sockn, sockIntSendOK|sockIntTimeout)
		switch {
		case irq&sockIntSendOK != 0:
			return nil
		case irq&sockIntTimeout != 0:
			return errTimeout
		}
		if sock.mode == sockModeTCP && d.sockStatus(sock.sockn) == sockStatusClosed {
			return errClosed
		}
		if !d.wait(deadline) {
			return errTimeout
		}
	}
}

// Recv reads data from the socket into buf. It blocks until data arrives or
// the deadline passes. It returns io.EOF when the peer closed a TCP connection.
// For UDP it returns one datagram and drops the bytes that do not fit in buf.
func (d *Device) Recv(sockfd int, buf []byte, _ int, deadline time.Time) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	sock, err := d.socket(sockfd)
	if err != nil {
		return 0, err
	}

	var size int
	for {
		size = int(d.readUint16Stable(sockReg(sock.sockn, sockRXReceivedSize)))
		if size > 0 {
			break
		}
		if sock.mode == sockModeTCP && d.sockStatus(sock.sockn) != sockStatusEstablished {
			return 0, io.EOF
		}
		if !d.wait(deadline) {
			return 0, errTimeout
		}
	}

	ptr := d.readUint16(sockReg(sock.sockn, sockRXReadPtr))
	var n int
	if sock.mode == sockModeUDP {
		// Each datagram has an 8 byte header, datasheet section 5.2.2.
		var hdr [8]byte
		d.readRXBuf(sock.sockn, ptr, hdr[:])
		size = int(hdr[6])<<8 | int(hdr[7])
		n = min(size, len(buf))
		d.readRXBuf(sock.sockn, ptr+8, buf[:n])
		ptr += 8 + uint16(size)
	} else {
		n = min(size, len(buf))
		d.readRXBuf(sock.sockn, ptr, buf[:n])
		ptr += uint16(n)
	}
	d.writeUint16(sockReg(sock.sockn, sockRXReadPtr), ptr)
	d.sendCmd(sock.sockn, sockCmdRecv)
	return n, nil
}

// Close closes the socket. A TCP connection is disconnected first.
func (d *Device) Close(sockfd int) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	sock, err := d.socket(sockfd)
	if err != nil {
		return err
	}
	if sock.mode == sockModeTCP {
		st := d.sockStatus(sock.sockn)
		if st == sockStatusEstablished || st == sockStatusCloseWait {
			d.sendCmd(sock.sockn, sockCmdDisconnect)
			deadline := time.Now().Add(time.Second)
			for d.sockStatus(sock.sockn) != sockStatusClosed && d.wait(deadline) {
			}
		}
	}
	d.close(sock.sockn)
	sock.reset()
	return nil
}

// SetSockOpt is not supported.
func (d *Device) SetSockOpt(int, int, int, any) error {
	return netdev.ErrNotSupported
}

func (d *Device) open(sock *socket) error {
	if sock.port == 0 {
		sock.port = d.ephemeralPort()
	}
	d.close(sock.sockn)
	d.writeByte(sockReg(sock.sockn, sockMode), sock.mode)
	d.writeUint16(sockReg(sock.sockn, sockSrcPort), sock.port)
	d.sendCmd(sock.sockn, sockCmdOpen)

	want := uint8(sockStatusInit)
	if sock.mode == sockModeUDP {
		want = sockStatusUDP
	}
	if d.sockStatus(sock.sockn) != want {
		d.close(sock.sockn)
		return errSockState
	}
	return nil
}

func (d *Device) listen(sock *socket) error {
	if d.sockStatus(sock.sockn) != sockStatusInit {
		return errSockState
	}
	d.sendCmd(sock.sockn, sockCmdListen)
	if d.sockStatus(sock.sockn) != sockStatusListen {
		return errSockState
	}
	return nil
}

func (d *Device) relisten(sock *socket) error {
	if err := d.open(sock); err != nil {
		return err
	}
	return d.listen(sock)
}

func (d *Device) close(sockn uint8) {
	d.sendCmd(sockn, sockCmdClose)
	d.writeByte(sockReg(sockn, sockInt), 0xFF)
}

func (d *Device) remoteAddr(sockn uint8) netip.AddrPort {
	var ip [4]byte
	d.read(sockReg(sockn, sockDestIP), ip[:])
	port := d.readUint16(sockReg(sockn, sockDestPort))
	return netip.AddrPortFrom(netip.AddrFrom4(ip), port)
}

func (d *Device) ephemeralPort() uint16 {
	p := d.nextPort
	d.nextPort++
	if d.nextPort == 0 {
		d.nextPort = ephemeralPortFirst
	}
	return p
}

func (d *Device) freeSocket() (int, *socket, error) {
	for i := range d.sockets {
		if d.sockets[i].mode == 0 {
			return i, &d.sockets[i], nil
		}
	}
	return -1, nil, netdev.ErrNoMoreSockets
}

func (d *Device) socket(sockfd int) (*socket, error) {
	if sockfd < 0 || sockfd >= len(d.sockets) || d.sockets[sockfd].mode == 0 {
		return nil, netdev.ErrInvalidSocketFd
	}
	return &d.sockets[sockfd], nil
}
