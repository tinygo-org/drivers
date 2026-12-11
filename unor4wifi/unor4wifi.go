// Package unor4wifi implements a WiFi network driver for the Arduino UNO R4
// WiFi. The on-board ESP32-S3 runs the Arduino "uno-r4-wifi-usb-bridge"
// firmware. This driver talks to that firmware over UART with the same AT
// style protocol that the Arduino WiFiS3 library uses.
//
// Supported: STA and AP mode, TCP client, TCP server, TLS client, UDP, DNS lookup.
// Not supported: TLS server, socket options.
// TLS runs on the ESP32-S3 and ignores tls.Config, see README.md.
//
// References:
// https://github.com/arduino/uno-r4-wifi-usb-bridge/blob/main/UNOR4USBBridge/commands.h
// https://github.com/arduino/ArduinoCore-renesas/tree/main/libraries/WiFiS3/src
package unor4wifi // import "tinygo.org/x/drivers/unor4wifi"

import (
	"io"
	"machine"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"tinygo.org/x/drivers"
	"tinygo.org/x/drivers/netdev"
	"tinygo.org/x/drivers/netlink"
)

var _debug debug = debugBasic

//var _debug debug = debugBasic | debugNetdev
//var _debug debug = debugBasic | debugNetdev | debugCmd

var (
	driverName = "TinyGo UNO R4 WiFi (ESP32-S3 bridge) network device driver (unor4wifi)"
)

const (
	defaultBaudRate = 115200
	defaultTimeout  = 10 * time.Second
	maxSockets      = 8
	// Firmware UDP and server pools, see at_handler.h.
	maxUDP     = 4
	maxServers = 4
	// The bridge RX path is a UART, so keep transfers small.
	maxChunk = 1024
	// Poll interval while a Recv or Accept waits for data.
	pollInterval = 5 * time.Millisecond
	// TCP connect timeout passed to the firmware.
	connectTimeout = 10 * time.Second
	// Fixed TLS handshake limit in the bridge's arduino-esp32 2.0.9 core,
	// see WiFiClientSecure.cpp handshake_timeout.
	tlsHandshakeTimeout = 120 * time.Second
	// mbedTLS error codes in arduino-esp32 2.0.9 (ssl.h, net_sockets.h).
	mbedtlsPeerCloseNotify = -0x7880
	mbedtlsConnReset       = -0x50
	// Interval between +BEGINSTA status probes while a connect is pending.
	probeInterval = 4 * time.Second

	// WiFi status values, see WiFiS3/src/WiFiTypes.h.
	wlIdleStatus     = 0
	wlNoSSIDAvail    = 1
	wlConnected      = 3
	wlConnectFailed  = 4
	wlConnectionLost = 5
	wlDisconnected   = 6

	// ip_type values, see commands.h.
	ipAddr      = 0
	gatewayAddr = 1
	netmaskAddr = 2
	dns1Addr    = 3

	modeSTA = 1
	modeAP  = 2
)

type Config struct {
	Uart     *machine.UART
	Tx       machine.Pin
	Rx       machine.Pin
	BaudRate uint32
	// Timeout for one modem transaction. Default 10 s.
	Timeout time.Duration
	// Optional PEM root CA certificate for TLS connections.
	RootCA []byte
}

type clientCmds struct {
	begin     string
	connect   string
	send      string
	receive   string
	connected string
	close     string
}

var (
	tcpCmds = clientCmds{
		begin:     "AT+BEGINCLIENT",
		connect:   "AT+CLIENTCONNECT=",
		send:      "AT+CLIENTSEND=",
		receive:   "AT+CLIENTRECEIVE=",
		connected: "AT+CLIENTCONNECTED=",
		close:     "AT+CLIENTCLOSE=",
	}
	tlsCmds = clientCmds{
		begin:     "AT+SSLBEGINCLIENT",
		connect:   "AT+SSLCLIENTCONNECT=",
		send:      "AT+SSLCLIENTSEND=",
		receive:   "AT+SSLCLIENTRECEIVE=",
		connected: "AT+SSLCLIENTCONNECTED=",
		close:     "AT+SSLCLIENTCLOSE=",
	}
)

type socket struct {
	protocol int
	// Socket number inside the ESP32 firmware, -1 when not yet allocated.
	modemSock int
	server    bool
	laddr     netip.AddrPort
	raddr     netip.AddrPort
}

func (s *socket) cmds() *clientCmds {
	if s.protocol == netdev.IPPROTO_TLS {
		return &tlsCmds
	}
	return &tcpCmds
}

type device struct {
	cfg      *Config
	modem    modem
	mu       sync.Mutex
	notifyCb func(netlink.Event)

	params       *netlink.ConnectParams
	netConnected bool
	mac          net.HardwareAddr
	ip           netip.Addr
	gateway      netip.Addr
	netmask      netip.Addr
	dns          netip.Addr

	sockets [maxSockets]*socket
	// +SERVEREND keeps the slot until reset, see cmds_wifi_netif.h.
	serversBegun int
	watchdogDone chan struct{}
}

// New returns a new driver instance. The UART is configured in NetConnect.
func New(cfg *Config) *device {
	d := &device{cfg: cfg}
	d.modem.timeout = cfg.Timeout
	if d.modem.timeout == 0 {
		d.modem.timeout = defaultTimeout
	}
	return d
}

// escapeArg escapes the characters that the bridge argument parser treats
// as special. See uno-r4-wifi-usb-bridge/UNOR4USBBridge/parser.cpp,
// ATParser::parse, state Argument.
func escapeArg(s string) string {
	if !strings.ContainsAny(s, `\",`) {
		return s
	}
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '\\' || c == '"' || c == ',' {
			sb.WriteByte('\\')
		}
		sb.WriteByte(c)
	}
	return sb.String()
}

// checkArg rejects control characters. The bridge parser ends a command at
// LF before escape handling, see parser.cpp, ATParser::parse.
func checkArg(s string) error {
	for i := 0; i < len(s); i++ {
		if s[i] < ' ' || s[i] == 0x7f {
			return errInvalidArg
		}
	}
	return nil
}

func (d *device) setupUART() {
	baud := d.cfg.BaudRate
	if baud == 0 {
		baud = defaultBaudRate
	}
	d.modem.uart = d.cfg.Uart
	d.modem.uart.Configure(machine.UARTConfig{
		BaudRate: baud,
		TX:       d.cfg.Tx,
		RX:       d.cfg.Rx,
	})
}

// reset clears all firmware sockets and WiFi state. Retries until the
// firmware answers.
func (d *device) reset() error {
	d.sockets = [maxSockets]*socket{}
	d.serversBegun = 0
	var err error
	for i := 0; i < 10; i++ {
		_, err = d.modem.execTimeout("AT+SOFTRESETWIFI", 500*time.Millisecond)
		if err == nil {
			return nil
		}
	}
	return err
}

func (d *device) firmwareVersion() string {
	res, err := d.modem.exec("AT+FWVERSION?")
	if err != nil {
		return "unknown"
	}
	return res
}

func (d *device) readMAC(cmd string) {
	res, err := d.modem.exec(cmd)
	if err != nil {
		return
	}
	if mac, err := net.ParseMAC(res); err == nil {
		d.mac = mac
	}
}

func (d *device) readAddr(cmd string) netip.Addr {
	res, err := d.modem.exec(cmd)
	if err != nil {
		return netip.Addr{}
	}
	addr, _ := netip.ParseAddr(strings.TrimSpace(res))
	return addr
}

func (d *device) status() int {
	n, err := d.modem.execInt("AT+GETSTATUS?")
	if err != nil {
		return wlIdleStatus
	}
	return n
}

func (d *device) connectSTA() error {
	p := d.params
	timeout := p.ConnectTimeout
	if timeout == 0 {
		timeout = netlink.DefaultConnectTimeout
	}

	if _, err := d.modem.exec("AT+WIFIMODE=" + strconv.Itoa(modeSTA)); err != nil {
		return err
	}
	if p.Hostname != "" {
		d.modem.exec("AT+HOSTNAME=" + escapeArg(p.Hostname))
	}

	cmd := "AT+BEGINSTA=" + escapeArg(p.Ssid)
	if p.Passphrase != "" {
		cmd += "," + escapeArg(p.Passphrase)
	}

	before, err := d.modem.execInt(cmd)
	if err != nil {
		return netlink.ErrConnectFailed
	}

	deadline := time.Now().Add(timeout)
	probe := time.Now().Add(probeInterval)
	for time.Now().Before(deadline) {
		switch d.status() {
		case wlConnected:
			// The bridge reports WL_CONNECTED before DHCP completes.
			d.ip = d.readAddr("AT+IPSTA=" + strconv.Itoa(ipAddr))
			if !d.ip.IsValid() || d.ip.IsUnspecified() {
				break
			}
			d.gateway = d.readAddr("AT+IPSTA=" + strconv.Itoa(gatewayAddr))
			d.netmask = d.readAddr("AT+IPSTA=" + strconv.Itoa(netmaskAddr))
			d.dns = d.readAddr("AT+IPSTA=" + strconv.Itoa(dns1Addr))
			d.readMAC("AT+MACSTA?")
			return nil
		case wlIdleStatus:
			if time.Now().Before(probe) {
				break
			}
			probe = time.Now().Add(probeInterval)
			n, err := d.modem.execInt(cmd)
			if err == nil && n != before && (n == wlNoSSIDAvail || n == wlConnectFailed) {
				return netlink.ErrConnectFailed
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return netlink.ErrConnectTimeout
}

func (d *device) connectAP() error {
	p := d.params
	if _, err := d.modem.exec("AT+WIFIMODE=" + strconv.Itoa(modeAP)); err != nil {
		return err
	}
	// Channel 1 is the WiFiS3 default.
	cmd := "AT+BEGINSOFTAP=" + escapeArg(p.Ssid) + "," + escapeArg(p.Passphrase) + ",1"
	n, err := d.modem.execInt(cmd)
	if err != nil || n != 1 {
		return netlink.ErrConnectFailed
	}
	d.ip = d.readAddr("AT+IPSOFTAP")
	d.gateway = d.ip
	d.readMAC("AT+MACSOFTAP?")
	return nil
}

func checkParams(params *netlink.ConnectParams) error {
	if params.ConnectMode != netlink.ConnectModeSTA &&
		params.ConnectMode != netlink.ConnectModeAP {
		return netlink.ErrConnectModeNoGood
	}
	if len(params.Ssid) == 0 {
		return netlink.ErrMissingSSID
	}
	if err := checkArg(params.Ssid); err != nil {
		return err
	}
	if err := checkArg(params.Passphrase); err != nil {
		return err
	}
	if err := checkArg(params.Hostname); err != nil {
		return err
	}
	if params.ConnectMode == netlink.ConnectModeAP {
		// An empty passphrase starts an open AP, see WiFiAP.cpp, WiFiAPClass::softAP.
		if len(params.Passphrase) != 0 && len(params.Passphrase) < 8 {
			return netlink.ErrShortPassphrase
		}
	} else if params.AuthType != netlink.AuthTypeOpen && len(params.Passphrase) < 8 {
		return netlink.ErrShortPassphrase
	}
	return nil
}

// The bridge reports idle after link loss, see UNOR4USBBridge.ino, onWiFiEvent.
func (d *device) networkDown() bool {
	n, err := d.modem.execInt("AT+GETSTATUS?")
	return err == nil && n != wlConnected
}

func (d *device) watchdog(done chan struct{}, timeout time.Duration) {
	ticker := time.NewTicker(timeout)
	defer ticker.Stop()
	up := true
	for {
		select {
		case <-done:
			return
		case <-ticker.C:
			d.mu.Lock()
			select {
			case <-done:
				d.mu.Unlock()
				return
			default:
			}
			if up && d.networkDown() {
				up = false
				if debugging(debugBasic) {
					print("Watchdog: Wifi NOT CONNECTED, trying again...\r\n")
				}
				if d.notifyCb != nil {
					d.notifyCb(netlink.EventNetDown)
				}
			}
			if !up && d.connectSTA() == nil {
				up = true
				if debugging(debugBasic) {
					print("Watchdog: Wifi CONNECTED\r\n")
				}
				if d.notifyCb != nil {
					d.notifyCb(netlink.EventNetUp)
				}
			}
			d.mu.Unlock()
		}
	}
}

func (d *device) NetConnect(params *netlink.ConnectParams) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.netConnected {
		return netlink.ErrConnected
	}
	if err := checkParams(params); err != nil {
		return err
	}
	d.params = params

	d.setupUART()

	if debugging(debugBasic) {
		print("\r\n")
		print(driverName, "\r\n\r\n")
		print("Driver version           : ", drivers.Version, "\r\n")
	}

	if err := d.reset(); err != nil {
		return err
	}
	if debugging(debugBasic) {
		print("Bridge firmware version  : ", d.firmwareVersion(), "\r\n")
	}

	var err error
	switch params.ConnectMode {
	case netlink.ConnectModeSTA:
		if debugging(debugBasic) {
			print("Connecting to Wifi SSID '", params.Ssid, "'...")
		}
		err = d.connectSTA()
	case netlink.ConnectModeAP:
		if debugging(debugBasic) {
			print("Starting Wifi AP as SSID '", params.Ssid, "'...")
		}
		err = d.connectAP()
	}
	if err != nil {
		if debugging(debugBasic) {
			print("FAILED (", err.Error(), ")\r\n")
		}
		return err
	}
	if debugging(debugBasic) {
		print("CONNECTED\r\n")
		print("\r\n")
		print("MAC address              : ", d.mac.String(), "\r\n")
		print("IP address               : ", d.ip.String(), "\r\n")
		print("Gateway                  : ", d.gateway.String(), "\r\n")
		if d.dns.IsValid() {
			print("DNS server               : ", d.dns.String(), "\r\n")
		}
		print("\r\n")
	}

	d.netConnected = true
	if d.notifyCb != nil {
		d.notifyCb(netlink.EventNetUp)
	}

	if params.ConnectMode == netlink.ConnectModeSTA && params.WatchdogTimeout != 0 {
		d.watchdogDone = make(chan struct{})
		go d.watchdog(d.watchdogDone, params.WatchdogTimeout)
	}

	return nil
}

func (d *device) NetDisconnect() {
	d.mu.Lock()
	defer d.mu.Unlock()

	if !d.netConnected {
		return
	}

	if d.watchdogDone != nil {
		close(d.watchdogDone)
		d.watchdogDone = nil
	}
	if d.params.ConnectMode == netlink.ConnectModeAP {
		d.modem.exec("AT+DISCONNECTSOFTAP")
	} else {
		d.modem.exec("AT+DISCONNECT")
	}
	d.netConnected = false
	d.sockets = [maxSockets]*socket{}

	if debugging(debugBasic) {
		print("\r\nDisconnected from Wifi SSID '", d.params.Ssid, "'\r\n\r\n")
	}

	if d.notifyCb != nil {
		d.notifyCb(netlink.EventNetDown)
	}
}

func (d *device) NetNotify(cb func(netlink.Event)) {
	d.notifyCb = cb
}

func (d *device) GetHardwareAddr() (net.HardwareAddr, error) {
	if debugging(debugNetdev) {
		print("[GetHardwareAddr]\r\n")
	}

	return d.mac, nil
}

func (d *device) GetHostByName(name string) (netip.Addr, error) {
	if debugging(debugNetdev) {
		print("[GetHostByName] name: ", name, "\r\n")
	}

	if ip, err := netip.ParseAddr(name); err == nil {
		return ip, nil
	}
	if err := checkArg(name); err != nil {
		return netip.Addr{}, err
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	res, err := d.modem.exec("AT+HOSTBYNAME=" + escapeArg(name))
	if err != nil {
		return netip.Addr{}, netdev.ErrHostUnknown
	}
	ip, err := netip.ParseAddr(strings.TrimSpace(res))
	if err != nil {
		return netip.Addr{}, netdev.ErrHostUnknown
	}
	return ip, nil
}

func (d *device) Addr() (netip.Addr, error) {
	if debugging(debugNetdev) {
		print("[GetIPAddr]\r\n")
	}

	return d.ip, nil
}

func (d *device) getSocket(sockfd int) (*socket, error) {
	if sockfd < 0 || sockfd >= maxSockets || d.sockets[sockfd] == nil {
		return nil, netdev.ErrInvalidSocketFd
	}
	return d.sockets[sockfd], nil
}

func (d *device) newSocket(protocol int, modemSock int) (int, *socket, error) {
	for fd := range d.sockets {
		if d.sockets[fd] == nil {
			s := &socket{protocol: protocol, modemSock: modemSock}
			d.sockets[fd] = s
			return fd, s, nil
		}
	}
	return -1, nil, netdev.ErrNoMoreSockets
}

func (d *device) Socket(domain int, stype int, protocol int) (int, error) {
	if debugging(debugNetdev) {
		print("[Socket] domain: ", domain, ", type: ", stype, ", protocol: ", protocol, "\r\n")
	}

	if domain != netdev.AF_INET {
		return -1, netdev.ErrFamilyNotSupported
	}
	switch {
	case protocol == netdev.IPPROTO_TCP && stype == netdev.SOCK_STREAM:
	case protocol == netdev.IPPROTO_TLS && stype == netdev.SOCK_STREAM:
	case protocol == netdev.IPPROTO_UDP && stype == netdev.SOCK_DGRAM:
	default:
		return -1, netdev.ErrProtocolNotSupported
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	fd, _, err := d.newSocket(protocol, -1)
	return fd, err
}

// udpBegin opens the firmware UDP socket on the local port, once.
func (d *device) udpBegin(s *socket) error {
	if s.modemSock >= 0 {
		return nil
	}
	udp := 0
	for _, o := range d.sockets {
		if o != nil && o.protocol == netdev.IPPROTO_UDP && o.modemSock >= 0 {
			udp++
		}
	}
	if udp >= maxUDP {
		return netdev.ErrNoMoreSockets
	}
	n, err := d.modem.execInt("AT+UDPBEGIN=" + strconv.Itoa(int(s.laddr.Port())))
	if err != nil {
		return err
	}
	s.modemSock = n
	return nil
}

func (d *device) Bind(sockfd int, ip netip.AddrPort) error {
	if debugging(debugNetdev) {
		print("[Bind] sockfd: ", sockfd, ", addr: ", ip.Addr().String(), ":", ip.Port(), "\r\n")
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	s, err := d.getSocket(sockfd)
	if err != nil {
		return err
	}
	s.laddr = ip
	if s.protocol == netdev.IPPROTO_UDP {
		return d.udpBegin(s)
	}
	return nil
}

var nulByte = []byte{0}

func (d *device) setCARoot(sock int) error {
	s := strconv.Itoa(sock)
	if ca := d.cfg.RootCA; len(ca) > 0 {
		// _SETCAROOT passes clients_ca.data() to setCACert without adding NUL, see cmds_wifi_SSL.h.
		if ca[len(ca)-1] != 0 {
			cmd := "AT+SETCAROOT=" + s + "," + strconv.Itoa(len(ca)+1)
			return d.modem.execSend(cmd, ca, nulByte)
		}
		cmd := "AT+SETCAROOT=" + s + "," + strconv.Itoa(len(ca))
		return d.modem.execSend(cmd, ca)
	}
	_, err := d.modem.exec("AT+SETCAROOT=" + s)
	return err
}

func (d *device) Connect(sockfd int, host string, ip netip.AddrPort) error {
	if debugging(debugNetdev) {
		print("[Connect] sockfd: ", sockfd, ", host: ", host, ", addr: ", ip.String(), "\r\n")
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	s, err := d.getSocket(sockfd)
	if err != nil {
		return err
	}
	s.raddr = ip

	if s.protocol == netdev.IPPROTO_UDP {
		return d.udpBegin(s)
	}

	if s.protocol == netdev.IPPROTO_TLS {
		if host == "" {
			return netdev.ErrHostUnknown
		}
	} else if host == "" {
		host = ip.Addr().String()
	}
	if err := checkArg(host); err != nil {
		return err
	}

	cmds := s.cmds()
	if s.modemSock < 0 {
		n, err := d.modem.execInt(cmds.begin)
		if err != nil {
			if err == errModemError {
				return netdev.ErrNoMoreSockets
			}
			return netlink.ErrConnectFailed
		}
		s.modemSock = n
	}

	if s.protocol == netdev.IPPROTO_TLS {
		if err := d.setCARoot(s.modemSock); err != nil {
			return netlink.ErrConnectFailed
		}
	}

	// WiFiS3 uses +CLIENTCONNECT only with a timeout, else +CLIENTCONNECTNAME.
	// This driver always passes a timeout, which the firmware accepts for names too.
	cmd := cmds.connect + strconv.Itoa(s.modemSock) + "," + escapeArg(host) + "," +
		strconv.Itoa(int(ip.Port())) + "," + strconv.Itoa(int(connectTimeout/time.Millisecond))
	wait := connectTimeout + d.modem.timeout
	if s.protocol == netdev.IPPROTO_TLS {
		wait += tlsHandshakeTimeout
	}
	if _, err := d.modem.execTimeout(cmd, wait); err != nil {
		return netlink.ErrConnectFailed
	}
	return nil
}

func (d *device) Listen(sockfd int, backlog int) error {
	if debugging(debugNetdev) {
		print("[Listen] sockfd: ", sockfd, "\r\n")
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	s, err := d.getSocket(sockfd)
	if err != nil {
		return err
	}
	if s.protocol != netdev.IPPROTO_TCP {
		return netdev.ErrProtocolNotSupported
	}
	if d.serversBegun >= maxServers {
		return netdev.ErrNoMoreSockets
	}
	n, err := d.modem.execInt("AT+BEGINSERVER=" + strconv.Itoa(int(s.laddr.Port())))
	if err != nil {
		return err
	}
	d.serversBegun++
	s.modemSock = n
	s.server = true
	return nil
}

func (d *device) remoteAddr(sock string) netip.AddrPort {
	ipStr, err := d.modem.exec("AT+REMOTEIP=" + sock)
	if err != nil {
		return netip.AddrPort{}
	}
	port, err := d.modem.execInt("AT+REMOTEPORT=" + sock)
	if err != nil {
		return netip.AddrPort{}
	}
	ip, _ := netip.ParseAddr(strings.TrimSpace(ipStr))
	return netip.AddrPortFrom(ip, uint16(port))
}

func (d *device) Accept(sockfd int) (int, netip.AddrPort, error) {
	if debugging(debugNetdev) {
		print("[Accept] sockfd: ", sockfd, "\r\n")
	}

	for {
		d.mu.Lock()
		s, err := d.getSocket(sockfd)
		if err != nil {
			d.mu.Unlock()
			return -1, netip.AddrPort{}, err
		}
		if !s.server {
			d.mu.Unlock()
			return -1, netip.AddrPort{}, netdev.ErrNotSupported
		}
		n, err := d.modem.execInt("AT+SERVERACCEPT=" + strconv.Itoa(s.modemSock))
		if err != nil {
			d.mu.Unlock()
			return -1, netip.AddrPort{}, err
		}
		if n >= 0 {
			fd, cs, err := d.newSocket(netdev.IPPROTO_TCP, n)
			if err != nil {
				d.modem.exec("AT+CLIENTCLOSE=" + strconv.Itoa(n))
				d.mu.Unlock()
				return -1, netip.AddrPort{}, err
			}
			cs.laddr = s.laddr
			cs.raddr = d.remoteAddr(strconv.Itoa(n))
			d.mu.Unlock()
			return fd, cs.raddr, nil
		}
		d.mu.Unlock()
		time.Sleep(pollInterval)
	}
}

func (d *device) sendTCP(s *socket, buf []byte) (int, error) {
	cmds := s.cmds()
	sock := strconv.Itoa(s.modemSock)
	sent := 0
	for sent < len(buf) {
		end := sent + maxChunk
		if end > len(buf) {
			end = len(buf)
		}
		chunk := buf[sent:end]
		cmd := cmds.send + sock + "," + strconv.Itoa(len(chunk))
		if err := d.modem.execSend(cmd, chunk); err != nil {
			return sent, err
		}
		sent += len(chunk)
	}
	return sent, nil
}

func (d *device) sendUDP(s *socket, buf []byte) (int, error) {
	sock := strconv.Itoa(s.modemSock)
	cmd := "AT+UDPBEGINPACKETIP=" + sock + "," +
		strconv.Itoa(int(s.raddr.Port())) + "," + s.raddr.Addr().String()
	if _, err := d.modem.exec(cmd); err != nil {
		return 0, err
	}
	cmd = "AT+UDPWRITE=" + sock + "," + strconv.Itoa(len(buf))
	if err := d.modem.execSend(cmd, buf); err != nil {
		return 0, err
	}
	if _, err := d.modem.exec("AT+UDPENDPACKET=" + sock); err != nil {
		return 0, err
	}
	return len(buf), nil
}

func (d *device) Send(sockfd int, buf []byte, flags int, deadline time.Time) (int, error) {
	if debugging(debugNetdev) {
		print("[Send] sockfd: ", sockfd, ", len(buf): ", len(buf), ", flags: ", flags, "\r\n")
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	s, err := d.getSocket(sockfd)
	if err != nil {
		return 0, err
	}
	if s.modemSock < 0 {
		return 0, netdev.ErrInvalidSocketFd
	}
	if s.protocol == netdev.IPPROTO_UDP {
		return d.sendUDP(s, buf)
	}
	return d.sendTCP(s, buf)
}

// recvOnce performs one receive attempt. Returns 0, nil when no data is
// available yet, and io.EOF when the connection is closed.
func (d *device) recvOnce(s *socket, buf []byte) (int, error) {
	sock := strconv.Itoa(s.modemSock)
	want := len(buf)
	if want > maxChunk {
		want = maxChunk
	}

	if s.protocol == netdev.IPPROTO_UDP {
		n, err := d.modem.execInt("AT+UDPPARSE=" + sock)
		if err != nil {
			return 0, err
		}
		if n == 0 {
			return 0, nil
		}
		if n < want {
			want = n
		}
		return d.modem.execSized("AT+UDPREAD="+sock+","+strconv.Itoa(want), buf)
	}

	cmds := s.cmds()
	if s.protocol == netdev.IPPROTO_TLS {
		// _SSLCLIENTRECEIVE resizes a vector to negative available() on EOF, see cmds_wifi_SSL.h.
		avail, err := d.modem.execInt("AT+SSLAVAILABLE=" + sock)
		if err != nil {
			return 0, err
		}
		// A negative value is the mbedTLS error from WiFiClientSecure::available.
		if avail < 0 {
			switch avail {
			case mbedtlsPeerCloseNotify:
				return 0, io.EOF
			case mbedtlsConnReset:
				return 0, errConnReset
			default:
				return 0, errTLSRead
			}
		}
		if avail == 0 {
			connected, err := d.modem.execInt(cmds.connected + sock)
			if err != nil || connected == 0 {
				return 0, io.EOF
			}
			return 0, nil
		}
		if avail < want {
			want = avail
		}
	}
	n, err := d.modem.execSized(cmds.receive+sock+","+strconv.Itoa(want), buf)
	if err != nil {
		return 0, err
	}
	if n > 0 {
		return n, nil
	}
	connected, err := d.modem.execInt(cmds.connected + sock)
	if err != nil || connected == 0 {
		return 0, io.EOF
	}
	return 0, nil
}

func (d *device) Recv(sockfd int, buf []byte, flags int, deadline time.Time) (int, error) {
	if debugging(debugNetdev) {
		print("[Recv] sockfd: ", sockfd, ", len(buf): ", len(buf), ", flags: ", flags, "\r\n")
	}

	for {
		d.mu.Lock()
		s, err := d.getSocket(sockfd)
		if err != nil {
			d.mu.Unlock()
			return 0, err
		}
		if s.modemSock < 0 {
			d.mu.Unlock()
			return 0, netdev.ErrInvalidSocketFd
		}
		if len(buf) == 0 {
			d.mu.Unlock()
			return 0, nil
		}
		n, err := d.recvOnce(s, buf)
		d.mu.Unlock()
		if err != nil || n > 0 {
			return n, err
		}
		if !deadline.IsZero() && time.Now().After(deadline) {
			return 0, netdev.ErrTimeout
		}
		time.Sleep(pollInterval)
	}
}

func (d *device) Close(sockfd int) error {
	if debugging(debugNetdev) {
		print("[Close] sockfd: ", sockfd, "\r\n")
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	s, err := d.getSocket(sockfd)
	if err != nil {
		return err
	}
	if s.modemSock >= 0 {
		sock := strconv.Itoa(s.modemSock)
		switch {
		case s.protocol == netdev.IPPROTO_UDP:
			_, err = d.modem.exec("AT+UDPSTOP=" + sock)
		case s.server:
			_, err = d.modem.exec("AT+SERVEREND=" + sock)
		default:
			_, err = d.modem.exec(s.cmds().close + sock)
		}
	}
	d.sockets[sockfd] = nil
	if err != nil {
		return netdev.ErrClosingSocket
	}
	return nil
}

func (d *device) SetSockOpt(sockfd int, level int, opt int, value interface{}) error {
	if debugging(debugNetdev) {
		print("[SetSockOpt] sockfd: ", sockfd, "\r\n")
	}

	return netdev.ErrNotSupported
}
