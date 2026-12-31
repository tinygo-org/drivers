package espat

import (
	"net/netip"

	"tinygo.org/x/drivers/netdev"
)

const (
	TCPMuxSingle   = 0
	TCPMuxMultiple = 1

	TCPTransferModeNormal      = 0
	TCPTransferModeUnvarnished = 1
)

// GetDNS returns the IP address for a domain name.
func (d *Device) GetDNS(domain string) (string, error) {
	ip, err := d.lookupDNS(domain)
	return string(ip), err
}

func (d *Device) lookupDNS(domain string) ([]byte, error) {
	d.begin(TCPDNSLookup)
	d.putQuoted(domain)
	if err := d.end(); err != nil {
		return nil, err
	}
	resp, err := d.Response(1000)
	if err != nil {
		return nil, err
	}
	// +CIPDOMAIN:"1.2.3.4"  (some firmware omits the quotes)
	ip, ok := field(resp, "+CIPDOMAIN:")
	if !ok {
		return nil, withResp(errDNS, resp)
	}
	return ip, nil
}

// setSNI sends AT+CIPSSLCSNI so the next SSL connect carries the server name.
// ESP-AT clears it when a connection closes, so set it before each connect.
func (d *Device) setSNI(host string) {
	if host == "" {
		return
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return
	}
	d.begin(TCPSSLSNI)
	d.putQuoted(host)
	if d.end() == nil {
		// firmware without SNI support answers ERROR, connect anyway
		d.Response(1000)
	}
}

// ConnectTCPSocket creates a new TCP socket connection for the ESP8266/ESP32.
// Currently only supports single connection mode.
func (d *Device) ConnectTCPSocket(addr, port string) error {
	d.socket.protocol = netdev.IPPROTO_TCP
	d.startConnect("TCP", addr, netip.Addr{})
	d.putByte(',')
	d.put(port)
	d.put(",120")
	return d.finishConnect(3000)
}

// ConnectUDPSocket creates a new UDP connection for the ESP8266/ESP32.
func (d *Device) ConnectUDPSocket(addr, sendport, listenport string) error {
	d.socket.protocol = netdev.IPPROTO_UDP
	d.startConnect("UDP", addr, netip.Addr{})
	d.putByte(',')
	d.put(sendport)
	d.putByte(',')
	d.put(listenport)
	d.put(",0")
	return d.finishConnect(3000)
}

// ConnectSSLSocket creates a new SSL socket connection for the ESP8266/ESP32.
// Currently only supports single connection mode.
func (d *Device) ConnectSSLSocket(addr, port string) error {
	d.socket.protocol = netdev.IPPROTO_TLS
	d.setSNI(addr)
	d.startConnect("SSL", addr, netip.Addr{})
	d.putByte(',')
	d.put(port)
	d.put(",120")
	// this operation takes longer, so wait up to 6 seconds to complete.
	return d.finishConnect(6000)
}

func (d *Device) finishConnect(timeout int) error {
	d.data = d.data[:0]
	d.dgramLens = d.dgramLens[:0]
	if err := d.end(); err != nil {
		return err
	}
	_, err := d.Response(timeout)
	return err
}

// DisconnectSocket disconnects the ESP8266/ESP32 from the current TCP/UDP connection.
func (d *Device) DisconnectSocket() error {
	err := d.Execute(TCPClose)
	if err != nil {
		return err
	}
	_, e := d.Response(pause)
	if e != nil {
		return e
	}
	return nil
}

// SetMux sets the ESP8266/ESP32 current client TCP/UDP configuration for concurrent connections
// either single TCPMuxSingle or multiple TCPMuxMultiple (up to 4).
func (d *Device) SetMux(mode int) error {
	d.setInt(TCPMultiple, mode)
	_, err := d.Response(pause)
	return err
}

// GetMux returns the ESP8266/ESP32 current client TCP/UDP configuration for concurrent connections.
func (d *Device) GetMux() ([]byte, error) {
	d.Query(TCPMultiple)
	return d.Response(pause)
}

// SetTCPTransferMode sets the ESP8266/ESP32 current client TCP/UDP transfer mode.
// Either TCPTransferModeNormal or TCPTransferModeUnvarnished.
func (d *Device) SetTCPTransferMode(mode int) error {
	d.setInt(TransmissionMode, mode)
	_, err := d.Response(pause)
	return err
}

// GetTCPTransferMode returns the ESP8266/ESP32 current client TCP/UDP transfer mode.
func (d *Device) GetTCPTransferMode() ([]byte, error) {
	d.Query(TransmissionMode)
	return d.Response(pause)
}

// StartSocketSend gets the ESP8266/ESP32 ready to receive TCP/UDP socket data.
func (d *Device) StartSocketSend(size int) error {
	err := d.setInt(TCPSend, size)
	if err != nil {
		return err
	}

	// when ">" is received, it indicates
	// ready to receive data
	_, err = d.readResponse(2000, false, true)
	return err
}

// EndSocketSend tell the ESP8266/ESP32 the TCP/UDP socket data sending is complete,
// and to return to command mode. This is only used in "unvarnished" raw mode.
func (d *Device) EndSocketSend() error {
	d.put("+++")
	d.flush()
	if err := d.werr; err != nil {
		d.werr = nil
		return err
	}

	_, err := d.Response(pause)
	return err
}
