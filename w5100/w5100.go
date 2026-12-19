// Package w5100 implements a driver for the WIZnet W5100 Ethernet controller.
//
// The driver supports TCP and UDP sockets through netdev. It uses 4 sockets
// with 2 KB of TX and RX buffer each. It does not use the interrupt pin.
// The W5100 has no PHY status register, so the driver cannot report the link state.
//
// Datasheet: https://www.sparkfun.com/datasheets/DevTools/Arduino/W5100_Datasheet_v1_1_6.pdf
// Product Page: https://wiznet.io/products/ethernet-chips/w5100
package w5100

import (
	"errors"
	"net/netip"
	"sync"

	"tinygo.org/x/drivers"
	"tinygo.org/x/drivers/internal/pin"
	"tinygo.org/x/drivers/netdev"
)

var _ netdev.Netdever = &Device{}

var (
	errNotFound  = errors.New("w5100: chip not found")
	errBadMAC    = errors.New("w5100: MAC address must be 6 bytes")
	errInvalidIP = errors.New("w5100: invalid IPv4 address")
)

// Resolver is a function that resolves a hostname to an IP address.
type Resolver func(host string) (netip.Addr, error)

// Device is a driver for the W5100 Ethernet controller.
type Device struct {
	mu  sync.Mutex
	bus drivers.SPI
	cs  pin.OutputFunc
	dns Resolver

	sockets  [numSockets]socket
	nextPort uint16

	tx [4]byte
	rx [4]byte
}

// New returns a new W5100 driver.
//
// The SPI bus must use mode 0 or 3, at 14 MHz or less.
func New(bus drivers.SPI, csPin pin.Output) *Device {
	d := &Device{
		bus:      bus,
		cs:       csPin.Set,
		nextPort: ephemeralPortFirst,
	}
	for i := range d.sockets {
		d.sockets[i].sockn = uint8(i)
	}
	return d
}

// Config is the configuration for the device.
type Config struct {
	DNS Resolver

	MAC        []byte
	IP         netip.Addr
	SubnetMask netip.Addr
	Gateway    netip.Addr
}

// Configure resets the device and sets the network configuration.
//
// MAC address must be provided. The other fields are optional.
//
// cfg is a pointer because LLVM 23 misreads large stack arguments on atmega2560.
// See https://github.com/llvm/llvm-project/issues/240184.
func (d *Device) Configure(cfg *Config) error {
	if len(cfg.MAC) != 6 {
		return errBadMAC
	}

	d.cs(true)

	d.mu.Lock()
	defer d.mu.Unlock()

	d.dns = cfg.DNS
	d.reset()

	d.writeByte(regIntMask, 0)
	d.writeByte(regRXMemSize, memSize2K)
	d.writeByte(regTXMemSize, memSize2K)

	d.write(regMAC, cfg.MAC)
	var mac [6]byte
	d.read(regMAC, mac[:])
	if string(mac[:]) != string(cfg.MAC) {
		return errNotFound
	}

	d.writeAddr(regIPAddr, cfg.IP)
	d.writeAddr(regSubnetMask, cfg.SubnetMask)
	d.writeAddr(regGatewayAddr, cfg.Gateway)
	return nil
}

// Reset performs a soft reset. All sockets close and the network configuration is lost.
func (d *Device) Reset() {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.reset()
}

func (d *Device) reset() {
	d.writeByte(regMode, 0x80)
	for d.readByte(regMode)&0x80 != 0 {
	}
	for i := range d.sockets {
		d.sockets[i].reset()
	}
}

// GetHardwareAddr returns the hardware address of the device.
func (d *Device) GetHardwareAddr() ([]byte, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	mac := make([]byte, 6)
	d.read(regMAC, mac)
	return mac, nil
}

// Addr returns the IP address of the device.
func (d *Device) Addr() (netip.Addr, error) {
	return d.readAddr(regIPAddr), nil
}

// SetAddr sets the IP address of the device.
func (d *Device) SetAddr(ip netip.Addr) error {
	return d.setAddr(regIPAddr, ip)
}

// SetSubnetMask sets the subnet mask of the device.
func (d *Device) SetSubnetMask(mask netip.Addr) error {
	return d.setAddr(regSubnetMask, mask)
}

// SetGateway sets the gateway address of the device.
func (d *Device) SetGateway(gateway netip.Addr) error {
	return d.setAddr(regGatewayAddr, gateway)
}

func (d *Device) setAddr(reg uint16, ip netip.Addr) error {
	if !ip.Is4() {
		return errInvalidIP
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	d.writeAddr(reg, ip)
	return nil
}

func (d *Device) readAddr(reg uint16) netip.Addr {
	d.mu.Lock()
	defer d.mu.Unlock()

	var ip [4]byte
	d.read(reg, ip[:])
	return netip.AddrFrom4(ip)
}

func (d *Device) writeAddr(reg uint16, ip netip.Addr) {
	if !ip.Is4() {
		return
	}
	b := ip.As4()
	d.write(reg, b[:])
}
