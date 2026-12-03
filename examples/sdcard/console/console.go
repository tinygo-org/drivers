package main

import (
	"machine"
	"strconv"
	"strings"
	"time"

	"tinygo.org/x/drivers/sdcard"
)

const consoleBufLen = 64
const storageBufLen = 1024

var (
	debug = false

	input [consoleBufLen]byte
	store [storageBufLen]byte

	console = machine.Serial

	dev *sdcard.Device

	commands map[string]cmdfunc = map[string]cmdfunc{
		"":      cmdfunc(noop),
		"help":  cmdfunc(help),
		"dbg":   cmdfunc(dbg),
		"erase": cmdfunc(erase),
		"lsblk": cmdfunc(lsblk),
		"write": cmdfunc(write),
		"xxd":   cmdfunc(xxd),
	}

	his history
)

type history struct {
	buf [32]string
	wp  int
	idx int
}

func (h *history) Add(cmd string) {
	if len(cmd) == 0 {
		h.idx = h.wp
		return
	}

	if h.wp == len(h.buf)-1 {
		for i := 1; i < len(h.buf); i++ {
			h.buf[i-1] = h.buf[i]
		}
		h.wp--
	}

	h.buf[h.wp] = cmd
	h.wp++
	h.idx = h.wp
}

func (h *history) PeekPrev() string {
	if h.idx > 0 {
		h.idx--
	}
	return h.buf[h.idx]
}

func (h *history) PeekNext() string {
	if h.idx < h.wp {
		h.idx++
	}
	return h.buf[h.idx]
}

type cmdfunc func(argv []string)

const (
	StateInput = iota
	StateEscape
	StateEscBrc
	StateCSI
)

func RunFor(device *sdcard.Device) {

	dev = device

	prompt()

	var state = StateInput

	for i := 0; ; {
		if console.Buffered() > 0 {
			data, _ := console.ReadByte()
			if debug {
				print("\rdata: ")
				printHex(uint32(data), 2)
				print(", his.idx: ", his.idx, "\r\n\r")
				prompt()
				console.Write(input[:i])
			}
			switch state {
			case StateInput:
				switch data {
				case 0x8:
					fallthrough
				case 0x7f: // this is probably wrong... works on my machine tho :)
					// backspace
					if i > 0 {
						i -= 1
						console.Write([]byte{0x8, 0x20, 0x8})
					}
				case 13:
					// return key
					console.Write([]byte("\r\n"))
					runCommand(string(input[:i]))
					his.Add(string(input[:i]))
					prompt()

					i = 0
					continue
				case 27:
					// escape
					state = StateEscape
				default:
					// anything else, just echo the character if it is printable
					if strconv.IsPrint(rune(data)) {
						if i < (consoleBufLen - 1) {
							console.WriteByte(data)
							input[i] = data
							i++
						}
					}
				}
			case StateEscape:
				switch data {
				case 0x5b:
					state = StateEscBrc
				default:
					state = StateInput
				}
			case StateEscBrc:
				switch data {
				case 0x41:
					// up
					println()
					prompt()
					cmd := his.PeekPrev()
					i = len(cmd)
					copy(input[:i], []byte(cmd))
					console.Write(input[:i])
					state = StateInput
				case 0x42:
					//down
					println()
					prompt()
					cmd := his.PeekNext()
					i = len(cmd)
					copy(input[:i], []byte(cmd))
					console.Write(input[:i])
					state = StateInput
				default:
					// TODO: handle escape sequences
					state = StateInput
				}
			default:
				// TODO: handle escape sequences
				state = StateInput
			}
		} else {
			time.Sleep(1 * time.Millisecond)
		}
	}
}

func runCommand(line string) {
	argv := strings.SplitN(strings.TrimSpace(line), " ", -1)
	cmd := argv[0]

	cmdfn, ok := commands[cmd]
	if !ok {
		println("unknown command: " + line)
		return
	}
	cmdfn(argv)
}

func noop(argv []string) {}

func help(argv []string) {
	println("help")
	println("dbg")
	println("erase")
	println("lsblk")
	println("write <hex offset> <bytes>")
	println("xxd <start address> <length>")
}

func dbg(argv []string) {
	if debug {
		debug = false
		println("Console debbuging off")
	} else {
		debug = true
		println("Console debbuging on")
	}
}

func lsblk(argv []string) {
	csd := dev.CSD
	sectors, err := csd.Sectors()
	if err != nil {
		println(err.Error())
		return
	}
	cid := dev.CID

	print("\r\n-------------------------------------\r\n",
		" Device Information:  \r\n",
		"-------------------------------------\r\n",
		" JEDEC ID: attrs.JedecID\r\n",
		" Serial:   ", cid.ProductSerialNumber, "\r\n",
		" Status 1: 00\r\n",
		" Status 2: 00\r\n",
		" \r\n",
		" Max clock speed (MHz): ", csd.TRAN_SPEED, "\r\n",
		" Has Sector Protection: false\r\n",
		" Supports Fast Reads:   false\r\n",
		" Supports QSPI Reads:   false\r\n",
		" Supports QSPI Write:   false\r\n",
		" Write Status Split:    false\r\n",
		" Single Status Byte:    false\r\n",
		"-Sectors:               ", sectors, "\r\n",
		"-Bytes (Sectors * 512)  ", csd.Size(), "\r\n",
		"-ManufacturerID         ")
	printHex(uint32(cid.ManufacturerID), 2)
	print("\r\n-OEMApplicationID       ")
	printHex(uint32(cid.OEMApplicationID), 4)
	print("\r\n-ProductName            ", cid.ProductName, "\r\n",
		"-ProductVersion         ", cid.ProductVersion, "\r\n",
		"-ProductSerialNumber    ")
	printHex(cid.ProductSerialNumber, 8)
	print("\r\n-ManufacturingYear      ")
	printHex(uint32(cid.ManufacturingYear), 2)
	print("\r\n-ManufacturingMonth     ")
	printHex(uint32(cid.ManufacturingMonth), 2)
	print("\r\n-Always1                ", cid.Always1, "\r\n",
		"-CRC                    ")
	printHex(uint32(cid.CRC), 2)
	print("\r\n-------------------------------------\r\n\r\n")
}

func erase(argv []string) {
	println("erase - not impl")
}

var writeBuf [256]byte

func write(argv []string) {
	if len(argv) < 3 {
		println("usage: write <hex offset> <bytes>")
		return
	}
	var err error
	var addr uint64 = 0x0
	if addr, err = strconv.ParseUint(argv[1], 16, 32); err != nil {
		println("Invalid address: " + err.Error() + "\r\n")
		return
	}
	buf := writeBuf[:0]
	for i := 0; i < len(argv[2]); i += 2 {
		var b uint64
		if b, err = strconv.ParseUint(argv[2][i:i+2], 16, 8); err != nil {
			println("Invalid bytes: " + err.Error() + "\r\n")
			return
		}
		buf = append(buf, byte(b))
	}

	if _, err = dev.WriteAt(buf, int64(addr)); err != nil {
		println("Write error: " + err.Error() + "\r\n")
	}
}

func xxd(argv []string) {
	var err error
	var addr uint64 = 0x0
	var size int = 64
	switch len(argv) {
	case 3:
		if size, err = strconv.Atoi(argv[2]); err != nil {
			println("Invalid size argument: " + err.Error() + "\r\n")
			return
		}
		if size > storageBufLen || size < 1 {
			println("Size of hexdump must be greater than 0 and less than", storageBufLen)
			return
		}
		fallthrough
	case 2:
		if addr, err = strconv.ParseUint(argv[1], 16, 32); err != nil {
			println("Invalid address: " + err.Error() + "\r\n")
			return
		}
		fallthrough
	case 1:
		// no args supplied, so nothing to do here, just use the defaults
	default:
		println("usage: xxd <hex address, ex: 0xA0> <size of hexdump in bytes>\r\n")
		return
	}
	buf := store[0:size]
	_, err = dev.ReadAt(buf, int64(addr))
	if err != nil {
		println("xxd err :", err.Error())
	}
	xxdprint(uint32(addr), buf)
}

func xxdprint(offset uint32, b []byte) {
	var l int
	var buf16 = make([]byte, 16)
	for i, c := 0, len(b); i < c; i += 16 {
		l = i + 16
		if l >= c {
			l = c
		}
		printHex(offset+uint32(i), 8)
		print(":")
		for _, v := range b[i:l] {
			print(" ")
			printHex(uint32(v), 2)
		}
		print("    ")
		for j, n := 0, l-i; j < 16; j++ {
			if j >= n || !strconv.IsPrint(rune(b[i+j])) || b[i+j] >= 0x80 {
				buf16[j] = '.'
			} else {
				buf16[j] = b[i+j]
			}
		}
		console.Write(buf16)
		println()
	}
}

func prompt() {
	print("==> ")
}

// printHex prints the lowest digits of v in uppercase hexadecimal.
func printHex(v uint32, digits int) {
	const hex = "0123456789ABCDEF"
	for i := digits - 1; i >= 0; i-- {
		n := v >> (4 * i) & 0xF
		print(hex[n : n+1])
	}
}
