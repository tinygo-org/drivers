// Package espat implements TCP/UDP wireless communication over serial
// with a separate ESP8266 or ESP32 board using the Espressif AT command set
// across a UART interface.
//
// In order to use this driver, the ESP8266/ESP32 must be flashed with firmware
// supporting the AT command set. Many ESP8266/ESP32 chips already have this firmware
// installed by default. You will need to install this firmware if you have an
// ESP8266 that has been flashed with NodeMCU (Lua) or Arduino firmware.
//
// AT Command Core repository:
// https://github.com/espressif/esp32-at
//
// Datasheet:
// https://www.espressif.com/sites/default/files/documentation/0a-esp8266ex_datasheet_en.pdf
//
// AT command set:
// https://www.espressif.com/sites/default/files/documentation/4a-esp8266_at_instruction_set_en.pdf
//
// 02/2023    sfeldma@gmail.com    Heavily modified to use netdev interface

package espat // import "tinygo.org/x/drivers/espat"

import (
	"io"
	"machine"
	"net"
	"net/netip"
	"sync"
	"time"

	"tinygo.org/x/drivers/internal/ascii"
	"tinygo.org/x/drivers/netdev"
	"tinygo.org/x/drivers/netlink"
)

type Config struct {
	// UART config
	Uart *machine.UART
	Tx   machine.Pin
	Rx   machine.Pin
	// BaudRate of the AT firmware UART. Zero means 115200.
	BaudRate uint32

	// Quiet turns off progress messages, for when the console shares the UART
	// with the ESP8266/ESP32 as on a micro:bit.
	Quiet bool
}

type socket struct {
	inUse    bool
	closed   bool
	reset    bool
	protocol int
	laddr    netip.AddrPort
}

type Device struct {
	cfg  *Config
	uart *machine.UART
	// command responses that come back from the ESP8266/ESP32
	response []byte
	// data received from a TCP/UDP connection forwarded by the ESP8266/ESP32
	data []byte
	// queued UDP datagram lengths in data
	dgramLens []int
	// bytes kept in response after a socket read returned early
	pending int
	// outgoing command bytes, flushed to the UART when full
	wbuf   [32]byte
	wn     int
	werr   error
	socket socket
	mu     sync.Mutex
	// the firmware restarted with echo on, turn it off before the next command
	echoReset bool
}

func NewDevice(cfg *Config) *Device {
	return &Device{
		cfg:       cfg,
		response:  make([]byte, 1500),
		data:      make([]byte, 0, 1500),
		dgramLens: make([]int, 0, 16),
	}
}

// say prints a progress message unless Config.Quiet is set.
func (d *Device) say(msgs ...string) {
	if d.cfg.Quiet {
		return
	}
	for _, m := range msgs {
		print(m)
	}
}

func (d *Device) NetConnect(params *netlink.ConnectParams) error {

	if len(params.Ssid) == 0 {
		return netlink.ErrMissingSSID
	}

	d.uart = d.cfg.Uart
	baud := d.cfg.BaudRate
	if baud == 0 {
		baud = 115200
	}
	d.uart.Configure(machine.UARTConfig{BaudRate: baud, TX: d.cfg.Tx, RX: d.cfg.Rx})

	// Connect to ESP8266/ESP32
	d.say("Connecting to device...")

	for i := 0; i < 5; i++ {
		if d.Connected() {
			break
		}
		time.Sleep(1 * time.Second)
	}

	if !d.Connected() {
		d.say("FAILED\r\n")
		return netlink.ErrConnectFailed
	}

	d.say("CONNECTED\r\n")

	// The echoed command can hold the passphrase, so keep it out of responses.
	d.Echo(false)

	// Connect to Wifi AP
	d.say("Connecting to Wifi SSID '", params.Ssid, "'...")

	err := d.SetWifiMode(WifiModeClient)
	if err != nil {
		d.say("FAILED\r\n")
		return err
	}

	// The firmware gives up after 15 s by default, see ESP-AT v4.1.1.0 User Guide 3.2.6 AT+CWJAP.
	err = d.ConnectToAP(params.Ssid, params.Passphrase, 20 /* secs */)
	if err != nil {
		d.say("FAILED\r\n")
		return err
	}

	d.say("CONNECTED\r\n")

	ip, err := d.Addr()
	if err != nil {
		return err
	}
	if !d.cfg.Quiet {
		d.say("DHCP-assigned IP: ", ip.String(), "\r\n\r\n")
	}

	return nil
}

func (d *Device) NetDisconnect() {
	d.DisconnectFromAP()
	d.say("\r\nDisconnected from Wifi\r\n\r\n")
}

func (d *Device) NetNotify(cb func(netlink.Event)) {
	d.say("\r\n", netlink.ErrNotSupported.Error(), "\r\n")
}

func (d *Device) GetHostByName(name string) (netip.Addr, error) {
	if ip, err := netip.ParseAddr(name); err == nil {
		return ip, nil
	}
	ip, err := d.lookupDNS(name)
	if err != nil {
		return netip.Addr{}, err
	}
	return netip.ParseAddr(string(ip))
}

func (d *Device) GetHardwareAddr() (net.HardwareAddr, error) {
	d.Query(SetStationMACAddress)
	resp, err := d.Response(1000)
	if err != nil {
		return nil, err
	}
	mac, ok := field(resp, "+CIPSTAMAC:")
	if !ok {
		return nil, errNoMAC
	}
	return net.ParseMAC(string(mac))
}

func (d *Device) Addr() (netip.Addr, error) {
	d.Query(SetStationIP)
	resp, err := d.Response(1000)
	if err != nil {
		return netip.Addr{}, err
	}
	ip, ok := field(resp, "+CIPSTA:ip:")
	if !ok {
		return netip.Addr{}, errNoAddr
	}
	return netip.ParseAddr(string(ip))
}

// field returns the text after prefix up to the end of its line, without quotes.
func field(resp []byte, prefix string) ([]byte, bool) {
	i := ascii.Index(resp, prefix)
	if i < 0 {
		return nil, false
	}
	s := resp[i+len(prefix):]
	if k := indexLineEnd(s); k >= 0 {
		s = s[:k]
	}
	return ascii.TrimByte(s, '"'), true
}

// indexLineEnd returns the index of the first CR or LF in b, or -1.
func indexLineEnd(b []byte) int {
	for i, c := range b {
		if c == '\r' || c == '\n' {
			return i
		}
	}
	return -1
}

func (d *Device) Socket(domain int, stype int, protocol int) (int, error) {

	switch domain {
	case netdev.AF_INET:
	default:
		return -1, netdev.ErrFamilyNotSupported
	}

	switch {
	case protocol == netdev.IPPROTO_TCP && stype == netdev.SOCK_STREAM:
	case protocol == netdev.IPPROTO_TLS && stype == netdev.SOCK_STREAM:
	case protocol == netdev.IPPROTO_UDP && stype == netdev.SOCK_DGRAM:
	default:
		return -1, netdev.ErrProtocolNotSupported
	}

	// Only supporting single connection mode, so only one socket at a time
	if d.socket.inUse {
		return -1, netdev.ErrNoMoreSockets
	}
	d.socket.inUse = true
	d.socket.protocol = protocol

	return 0, nil
}

func (d *Device) Bind(sockfd int, ip netip.AddrPort) error {
	d.socket.laddr = ip
	return nil
}

func (d *Device) Connect(sockfd int, host string, ip netip.AddrPort) error {
	host, err := d.connectHost(host, ip.Addr())
	if err != nil {
		return err
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	// parse lines that arrived while idle, such as a restart's "ready",
	// so they don't apply to the new connection
	if d.uart.Buffered() > 0 {
		d.readResponse(0, true, false)
	}

	// discard any data left over from a previous connection
	d.data = d.data[:0]
	d.dgramLens = d.dgramLens[:0]
	d.pending = 0
	d.socket.closed = false
	d.socket.reset = false

	timeout := 3000
	switch d.socket.protocol {
	case netdev.IPPROTO_TCP:
		d.startConnect("TCP", "", ip.Addr())
		d.putByte(',')
		d.putInt(int(ip.Port()))
		d.put(",120")
	case netdev.IPPROTO_UDP:
		d.startConnect("UDP", "", ip.Addr())
		d.putByte(',')
		d.putInt(int(ip.Port()))
		d.putByte(',')
		d.putInt(int(d.socket.laddr.Port()))
		d.put(",0")
	case netdev.IPPROTO_TLS:
		d.setSNI(host)
		d.startConnect("SSL", host, ip.Addr())
		d.putByte(',')
		d.putInt(int(ip.Port()))
		d.put(",120")
		timeout = 6000
	}
	if err := d.end(); err != nil {
		return err
	}
	_, err = d.Response(timeout)
	return err
}

// connectHost returns the host name for AT+CIPSTART. TLS connects by host name
// when there is one, TCP and UDP need an IPv4 address.
func (d *Device) connectHost(host string, ip netip.Addr) (string, error) {
	if d.socket.protocol != netdev.IPPROTO_TLS {
		host = ""
	}
	if host == "" && !ip.Is4() {
		return "", netdev.ErrFamilyNotSupported
	}
	return host, nil
}

// startConnect writes AT+CIPSTART="proto","host" with ip as the host if host is empty.
func (d *Device) startConnect(proto, host string, ip netip.Addr) {
	d.begin(TCPConnect)
	d.putByte('"')
	d.put(proto)
	d.put(`",`)
	if host != "" {
		d.putQuoted(host)
		return
	}
	d.putByte('"')
	a := ip.As4()
	for i, b := range a {
		if i > 0 {
			d.putByte('.')
		}
		d.putInt(int(b))
	}
	d.putByte('"')
}

func (d *Device) Listen(sockfd int, backlog int) error {
	switch d.socket.protocol {
	case netdev.IPPROTO_UDP:
	default:
		return netdev.ErrProtocolNotSupported
	}
	return nil
}

func (d *Device) Accept(sockfd int) (int, netip.AddrPort, error) {
	return -1, netip.AddrPort{}, netdev.ErrNotSupported
}

func (d *Device) sendChunk(sockfd int, buf []byte, deadline time.Time) (int, error) {
	// Check if we've timed out
	if !deadline.IsZero() {
		if time.Now().After(deadline) {
			return -1, netdev.ErrTimeout
		}
	}
	err := d.StartSocketSend(len(buf))
	if err != nil {
		return -1, err
	}
	n, err := d.Write(buf)
	if err != nil {
		return -1, err
	}
	// wait for "SEND OK" (or "SEND FAIL")
	_, err = d.Response(5000)
	if err != nil {
		return -1, err
	}
	return n, nil
}

func (d *Device) Send(sockfd int, buf []byte, flags int, deadline time.Time) (int, error) {

	d.mu.Lock()
	defer d.mu.Unlock()

	if d.socket.reset {
		return -1, errReset
	}

	// Break large bufs into chunks so we don't overrun the hw queue

	chunkSize := 1436
	for i := 0; i < len(buf); i += chunkSize {
		end := i + chunkSize
		if end > len(buf) {
			end = len(buf)
		}
		_, err := d.sendChunk(sockfd, buf[i:end], deadline)
		if err != nil {
			return -1, err
		}
	}

	return len(buf), nil
}

func (d *Device) Recv(sockfd int, buf []byte, flags int, deadline time.Time) (int, error) {

	d.mu.Lock()
	defer d.mu.Unlock()

	var length = len(buf)

	// Limit length read size to chunk large read requests
	if length > 1436 {
		length = 1436
	}

	for {
		// Check if we've timed out
		if !deadline.IsZero() {
			if time.Now().After(deadline) {
				return -1, netdev.ErrTimeout
			}
		}

		n, err := d.ReadSocket(buf[:length])
		if err != nil {
			return -1, err
		}
		if n == 0 && d.socket.closed {
			if d.socket.reset {
				return -1, errReset
			}
			return 0, io.EOF
		}
		if n == 0 {
			d.mu.Unlock()
			time.Sleep(uartPollInterval)
			d.mu.Lock()
			continue
		}

		return n, nil
	}
}

func (d *Device) Close(sockfd int) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	// a CLOSED line from the peer may still be waiting
	if !d.socket.closed && d.uart.Buffered() > 0 {
		d.readResponse(0, true, false)
	}
	d.socket.inUse = false
	d.data = d.data[:0]
	d.dgramLens = d.dgramLens[:0]
	if d.socket.closed {
		return nil
	}
	err := d.DisconnectSocket()
	if err != nil && d.socket.closed {
		// the peer closed first, so AT+CIPCLOSE found no link
		return nil
	}
	return err
}

func (d *Device) SetSockOpt(sockfd int, level int, opt int, value interface{}) error {
	return netdev.ErrNotSupported
}

// Connected checks if there is communication with the ESP8266/ESP32.
func (d *Device) Connected() bool {
	d.Execute(Test)

	// handle response here, should include "OK"
	_, err := d.Response(1000)
	if err != nil {
		return false
	}
	return true
}

// Write raw bytes to the UART.
func (d *Device) Write(b []byte) (n int, err error) {
	return d.uart.Write(b)
}

// Read raw bytes from the UART.
func (d *Device) Read(b []byte) (n int, err error) {
	return d.uart.Read(b)
}

// how long in milliseconds to pause after sending AT commands
const pause = 300

// Execute sends an AT command to the ESP8266/ESP32.
func (d *Device) Execute(cmd string) error {
	d.startCmd()
	d.put(cmd)
	return d.end()
}

// Query sends an AT command to the ESP8266/ESP32 that returns the
// current value for some configuration parameter.
func (d *Device) Query(cmd string) (string, error) {
	d.startCmd()
	d.put(cmd)
	d.putByte('?')
	return "", d.end()
}

// Set sends an AT command with params to the ESP8266/ESP32 for a
// configuration value to be set.
func (d *Device) Set(cmd, params string) error {
	d.begin(cmd)
	d.put(params)
	return d.end()
}

// setInt sends AT<cmd>=<v>.
func (d *Device) setInt(cmd string, v int) error {
	d.begin(cmd)
	d.putInt(v)
	return d.end()
}

// begin starts an AT<cmd>= command. Finish it with end.
func (d *Device) begin(cmd string) {
	d.startCmd()
	d.put(cmd)
	d.putByte('=')
}

// startCmd writes "AT", first turning echo back off if the firmware restarted.
func (d *Device) startCmd() {
	if d.echoReset {
		d.echoReset = false
		d.put("AT")
		d.put(EchoConfigOff)
		if d.end() == nil {
			d.Response(100)
		}
	}
	d.put("AT")
}

func (d *Device) put(s string) {
	for len(s) > 0 {
		if d.wn == len(d.wbuf) {
			d.flush()
		}
		n := copy(d.wbuf[d.wn:], s)
		d.wn += n
		s = s[n:]
	}
}

func (d *Device) putByte(c byte) {
	if d.wn == len(d.wbuf) {
		d.flush()
	}
	d.wbuf[d.wn] = c
	d.wn++
}

func (d *Device) putInt(v int) {
	var tmp [20]byte
	for _, c := range ascii.AppendInt(tmp[:0], v) {
		d.putByte(c)
	}
}

// putQuoted writes s as a quoted AT string parameter. The AT command set
// needs double quote, comma and backslash escaped with a backslash.
func (d *Device) putQuoted(s string) {
	d.putByte('"')
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"', ',', '\\':
			d.putByte('\\')
		}
		d.putByte(s[i])
	}
	d.putByte('"')
}

func (d *Device) flush() {
	if d.wn > 0 && d.werr == nil {
		_, d.werr = d.uart.Write(d.wbuf[:d.wn])
	}
	d.wn = 0
}

// end writes the line ending, flushes the command and returns the first write error.
func (d *Device) end() error {
	d.put("\r\n")
	d.flush()
	err := d.werr
	d.werr = nil
	return err
}

// Version returns the ESP8266/ESP32 firmware version info.
func (d *Device) Version() []byte {
	d.Execute(Version)
	r, err := d.Response(2000)
	if err != nil {
		//return []byte("unknown")
		return []byte(err.Error())
	}
	return r
}

// Echo sets the ESP8266/ESP32 echo setting.
func (d *Device) Echo(set bool) {
	if set {
		d.Execute(EchoConfigOn)
	} else {
		d.Execute(EchoConfigOff)
	}
	// TODO: check for success
	d.Response(100)
}

// Reset restarts the ESP8266/ESP32 firmware. Due to how the baud rate changes,
// this messes up communication with the ESP8266/ESP32 module. So make sure you know
// what you are doing when you call this.
func (d *Device) Reset() {
	d.Execute(Restart)
	d.Response(100)
}

// ReadSocket returns the data that has already been read in from the responses.
// For UDP sockets, each call returns at most one datagram and discards any
// unread remainder of that datagram.
func (d *Device) ReadSocket(b []byte) (n int, err error) {
	if d.socket.protocol == netdev.IPPROTO_UDP {
		if len(d.dgramLens) == 0 {
			d.readResponse(300, true, false)
		}
		if len(d.dgramLens) == 0 {
			return 0, nil
		}
		pktLen := d.dgramLens[0]
		copy(d.dgramLens, d.dgramLens[1:])
		d.dgramLens = d.dgramLens[:len(d.dgramLens)-1]

		count := pktLen
		if len(b) < count {
			count = len(b)
		}
		copy(b, d.data[:count])
		if pktLen >= len(d.data) {
			d.data = d.data[:0]
		} else {
			copy(d.data, d.data[pktLen:])
			d.data = d.data[:len(d.data)-pktLen]
		}
		return count, nil
	}

	// make sure no data in buffer
	if len(d.data) == 0 {
		d.readResponse(300, true, false)
	}

	count := len(b)
	if len(b) >= len(d.data) {
		// copy it all, then clear socket data
		count = len(d.data)
		copy(b, d.data[:count])
		d.data = d.data[:0]
	} else {
		// copy all we can, then keep the remaining socket data around
		copy(b, d.data[:count])
		copy(d.data, d.data[count:])
		d.data = d.data[:len(d.data)-count]
	}

	return count, nil
}

// uartPollInterval keeps reads within the 11 ms that 128 bytes at 115200
// baud take to fill the machine UART buffer.
const uartPollInterval = time.Millisecond

// maxResponse is the largest amount of response text (including an
// unprocessed +IPD frame, up to 2920 bytes) that will be buffered.
const maxResponse = 8192

// Response gets the next response bytes from the ESP8266/ESP32.
// The call will retry for up to timeout milliseconds before returning nothing.
// Any "+IPD" socket data that arrives is stripped out and stored for ReadSocket.
func (d *Device) Response(timeout int) ([]byte, error) {
	return d.readResponse(timeout, false, false)
}

// readResponse reads until OK, ERROR or FAIL, or timeout ms. stopOnData returns
// once socket data arrives. prompt waits for the AT+CIPSEND ">" instead of OK.
func (d *Device) readResponse(timeout int, stopOnData, prompt bool) ([]byte, error) {
	start := time.Now()
	limit := time.Duration(timeout) * time.Millisecond
	end := d.pending
	d.pending = 0
	recheck := end > 0

	for {
		if size := d.uart.Buffered(); size > 0 || recheck {
			recheck = false
			if end+size > len(d.response) {
				if end+size > maxResponse {
					return nil, errOverflow
				}
				nb := make([]byte, end+size)
				copy(nb, d.response[:end])
				d.response = nb
			}
			if size > 0 {
				n, _ := d.uart.Read(d.response[end : end+size])
				end += n
			}

			// pull out any "+IPD" socket data
			var got, partial bool
			var err error
			end, got, partial, err = d.parseIPD(end)
			if err != nil {
				return nil, err
			}
			if !partial && d.parseClosed(end) {
				end -= len("CLOSED\r\n")
				got = true
			}
			if !partial && d.parseReady(end) {
				end -= len("ready\r\n")
				got = got || d.socket.reset
			}

			// a +IPD frame is still arriving; its payload may contain
			// anything, so don't look for a result yet.
			if !partial {
				if got && stopOnData {
					// keep the rest, it can hold the start of a CLOSED line
					d.pending = end
					return nil, nil
				}

				resp := d.response[:end]
				line := lastLine(resp)

				switch {
				case prompt && ascii.HasSuffix(ascii.TrimByte(resp, ' '), ">"):
					return resp, nil
				case isResult(line, "ERROR"), isResult(line, "FAIL"):
					return resp, withResp(errResponse, resp)
				case !prompt && isResult(line, "OK"):
					return resp, nil
				}
			}
		}

		if time.Since(start) >= limit {
			if stopOnData {
				d.pending = end
			}
			return nil, withResp(errTimeout, d.response[:end])
		}

		time.Sleep(uartPollInterval)
	}
}

// lastLine returns the last complete line of resp without its line ending,
// or nil if resp does not end with a newline.
func lastLine(resp []byte) []byte {
	if len(resp) == 0 || resp[len(resp)-1] != '\n' {
		return nil
	}
	resp = ascii.TrimSpace(resp)
	for i := len(resp) - 1; i >= 0; i-- {
		if resp[i] == '\n' {
			return resp[i+1:]
		}
	}
	return resp
}

// isResult reports whether line is the result word, alone or after a space
// as in "SEND OK".
func isResult(line []byte, word string) bool {
	if !ascii.HasSuffix(line, word) {
		return false
	}
	n := len(line) - len(word)
	return n == 0 || line[n-1] == ' '
}

// parseIPD moves complete "+IPD,<len>:<data>" frames from d.response[:end] to
// d.data. partial reports a frame that has not fully arrived yet.
func (d *Device) parseIPD(end int) (newEnd int, got, partial bool, err error) {
	buf := d.response
	for {
		s := ascii.Index(buf[:end], "+IPD,")
		if s < 0 {
			return end, got, false, nil
		}

		// find the ":" that ends the header
		c := ascii.IndexByte(buf[s+5:end], ':')
		if c < 0 {
			return end, got, true, nil
		}
		c += s + 5

		v, ok := ascii.ParseInt(buf[s+5 : c])
		if !ok || v < 0 {
			return end, got, false, errMalformed
		}

		if c+1+v > end {
			return end, got, true, nil
		}

		// load up the socket data
		d.data = append(d.data, buf[c+1:c+1+v]...)
		if d.socket.protocol == netdev.IPPROTO_UDP {
			d.dgramLens = append(d.dgramLens, v)
		}

		// remove the frame from the response
		copy(buf[s:], buf[c+1+v:end])
		end -= c + 1 + v - s
		got = true
	}
}

// parseClosed removes a "CLOSED" line, sent when the remote end closes the
// connection, from d.response[:end] and marks the socket closed.
// parseReady removes a "ready" line, which the firmware prints after it
// restarts, and marks an open socket as lost.
func (d *Device) parseReady(end int) bool {
	const msg = "ready\r\n"
	buf := d.response[:end]
	for i := 0; ; {
		k := ascii.Index(buf[i:], msg)
		if k < 0 {
			return false
		}
		k += i
		if k == 0 || buf[k-1] == '\n' {
			copy(buf[k:], buf[k+len(msg):])
			d.echoReset = true
			if d.socket.inUse && !d.socket.closed {
				d.socket.closed = true
				d.socket.reset = true
			}
			return true
		}
		i = k + 1
	}
}

func (d *Device) parseClosed(end int) bool {
	const msg = "CLOSED\r\n"
	buf := d.response[:end]
	for i := 0; ; {
		k := ascii.Index(buf[i:], msg)
		if k < 0 {
			return false
		}
		k += i
		if k == 0 || buf[k-1] == '\n' {
			copy(buf[k:], buf[k+len(msg):])
			d.socket.closed = true
			return true
		}
		i = k + 1
	}
}

// IsSocketDataAvailable returns of there is socket data available
func (d *Device) IsSocketDataAvailable() bool {
	return len(d.data) > 0 || len(d.dgramLens) > 0 || d.uart.Buffered() > 0
}
