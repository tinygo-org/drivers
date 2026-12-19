// This example runs a TCP echo server on port 7.
// It uses the Arduino Ethernet shield pins, W5100 CS on D10 and SD card CS on D4.
// It calls the netdev methods directly, as the net package is too large for AVR.
package main

import (
	"machine"
	"net/netip"
	"time"

	"tinygo.org/x/drivers/netdev"
	"tinygo.org/x/drivers/w5100"
)

var buf [64]byte

func main() {
	machine.D4.Configure(machine.PinConfig{Mode: machine.PinOutput})
	machine.D4.High()
	machine.D10.Configure(machine.PinConfig{Mode: machine.PinOutput})

	machine.SPI0.Configure(machine.SPIConfig{Frequency: 8 * machine.MHz})

	eth := w5100.New(machine.SPI0, machine.D10)
	err := eth.Configure(&w5100.Config{
		MAC:        []byte{0xde, 0xad, 0xbe, 0xef, 0xfe, 0xed},
		IP:         netip.AddrFrom4([4]byte{10, 0, 0, 177}),
		SubnetMask: netip.AddrFrom4([4]byte{255, 255, 255, 0}),
		Gateway:    netip.AddrFrom4([4]byte{10, 0, 0, 1}),
	})
	if err != nil {
		println(err.Error())
		return
	}

	l, err := eth.Socket(netdev.AF_INET, netdev.SOCK_STREAM, netdev.IPPROTO_TCP)
	if err == nil {
		err = eth.Bind(l, netip.AddrPortFrom(netip.Addr{}, 7))
	}
	if err == nil {
		err = eth.Listen(l, 1)
	}
	if err != nil {
		println(err.Error())
		return
	}
	println("listening on 10.0.0.177:7")

	for {
		c, _, err := eth.Accept(l)
		if err != nil {
			println(err.Error())
			continue
		}
		println("accepted")
		for {
			n, err := eth.Recv(c, buf[:], 0, time.Time{})
			if err != nil {
				break
			}
			if _, err := eth.Send(c, buf[:n], 0, time.Time{}); err != nil {
				break
			}
		}
		eth.Close(c)
		println("closed")
	}
}
