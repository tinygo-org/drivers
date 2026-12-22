// This example is a telnet monitor that reads and writes memory mapped
// registers. It uses the command set of the TinyGo serial REPL example.
// It uses the Arduino Ethernet shield pins, W5100 CS on D10 and SD card CS on D4.
//
//	telnet 10.0.0.177
//
// Commands:
//
//	[         set dr to 0
//	0-9 a-f   shift a hex digit into dr
//	@         copy dr to ar
//	s         store dr at ar
//	|         store the value at ar OR dr at ar
//	&         store the value at ar AND dr at ar
//	^         store the value at ar XOR dr at ar
//	l         load the value at ar into dr, then print it in hex
//	?         print the name of the device
//
// On the Arduino Mega 2560 the LED on D13 is PB7. Make it an output, then
// toggle it:
//
//	[24]@[80]|
//	[25]@[80]^
package main

import (
	"machine"
	"net/netip"
	"runtime/volatile"
	"time"
	"unsafe"

	"tinygo.org/x/drivers/netdev"
	"tinygo.org/x/drivers/w5100"
)

const (
	iac      = 255
	will     = 251
	optEcho  = 1
	optSGA   = 3
	hexChars = "0123456789abcdef"
)

var (
	eth *w5100.Device
	in  [32]byte
	out [64]byte
	n   int
	fd  int
)

func main() {
	machine.D4.Configure(machine.PinConfig{Mode: machine.PinOutput})
	machine.D4.High()
	machine.D10.Configure(machine.PinConfig{Mode: machine.PinOutput})

	machine.SPI0.Configure(machine.SPIConfig{Frequency: 8 * machine.MHz})

	eth = w5100.New(machine.SPI0, machine.D10)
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
		err = eth.Bind(l, netip.AddrPortFrom(netip.Addr{}, 23))
	}
	if err == nil {
		err = eth.Listen(l, 1)
	}
	if err != nil {
		println(err.Error())
		return
	}
	println("telnet 10.0.0.177")

	for {
		c, _, err := eth.Accept(l)
		if err != nil {
			println(err.Error())
			continue
		}
		println("accepted")
		fd = c
		session()
		eth.Close(c)
		println("closed")
	}
}

// session serves one telnet connection until the peer closes it.
func session() {
	var dr, ar uintptr
	skip := 0
	n = 0
	put(iac, will, optEcho, iac, will, optSGA)
	if !flush() {
		return
	}
	for {
		m, err := eth.Recv(fd, in[:], 0, time.Time{})
		if err != nil {
			return
		}
		for _, ch := range in[:m] {
			// Skip telnet commands such as IAC DO ECHO.
			if skip > 0 {
				skip--
				continue
			}
			if ch == iac {
				skip = 2
				continue
			}
			switch ch {
			case '[':
				dr = 0
			case '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
				dr = dr<<4 | uintptr(ch-'0')
			case 'a', 'b', 'c', 'd', 'e', 'f':
				dr = dr<<4 | uintptr(ch-'a'+10)
			case '@':
				ar = dr
			case 's':
				store(ar, dr)
			case '|':
				store(ar, load(ar)|dr)
			case '&':
				store(ar, load(ar)&dr)
			case '^':
				store(ar, load(ar)^dr)
			}
			put(ch)
			switch ch {
			case 'l':
				dr = load(ar)
				put('\r', '\n', hexChars[dr>>4&0xf], hexChars[dr&0xf], '\r', '\n')
			case '?':
				put('\r', '\n')
				for i := 0; i < len(machine.Device); i++ {
					put(machine.Device[i])
				}
				put('\r', '\n')
			}
		}
		if !flush() {
			return
		}
	}
}

// put adds bytes to the output buffer, and sends the buffer when it is full.
func put(b ...byte) {
	for _, c := range b {
		if n == len(out) {
			flush()
		}
		out[n] = c
		n++
	}
}

func flush() bool {
	if n == 0 {
		return true
	}
	_, err := eth.Send(fd, out[:n], 0, time.Time{})
	n = 0
	return err == nil
}

func load(addr uintptr) uintptr {
	return uintptr((*volatile.Register8)(unsafe.Pointer(addr)).Get())
}

func store(addr, v uintptr) {
	(*volatile.Register8)(unsafe.Pointer(addr)).Set(uint8(v))
}
