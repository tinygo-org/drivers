package main

import (
	"machine"
	"strconv"
	"time"

	"tinygo.org/x/drivers/rc522"
)

var led = machine.LED

func init() {
	led.Configure(machine.PinConfig{Mode: machine.PinOutput})
}

func blink1() {
	led.Low()
	time.Sleep(time.Millisecond * 500)

	led.High()
	time.Sleep(time.Millisecond * 500)
}

func blink(n int) {
	for range n {
		blink1()
	}
}

var DefaultKey = [6]byte{0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF}

// MIFARE Classic 1K: 16 sectors of 4 blocks, the last block of each sector
// holds the keys and access bits.
const (
	sectors         = 16
	blocksPerSector = 4
)

const hexDigits = "0123456789abcdef"

func hexdump(offset uint, data []byte) {
	for len(data) > 0 {
		chunk := data
		if len(chunk) > 16 {
			chunk = chunk[:16]
		}
		var buf [76]byte
		buf[0] = hexDigits[(offset>>12)&0x0f]
		buf[1] = hexDigits[(offset>>8)&0x0f]
		buf[2] = hexDigits[(offset>>4)&0x0f]
		buf[3] = hexDigits[offset&0x0f]
		buf[4] = ':'
		n := 5
		for i, b := range chunk {
			if i == 8 {
				buf[n] = ' '
				n++
			}
			buf[n] = ' '
			buf[n+1] = hexDigits[b>>4]
			buf[n+2] = hexDigits[b&0x0f]
			n += 3
		}
		buf[n] = ' '
		buf[n+1] = ' '
		buf[n+2] = '|'
		n += 3
		for _, b := range chunk {
			if b >= 0x20 && b <= 0x7e {
				buf[n] = b
			} else {
				buf[n] = '.'
			}
			n++
		}
		buf[n] = '|'
		n++
		println(string(buf[:n]))
		offset += uint(len(chunk))
		data = data[len(chunk):]
	}
}

func printUID(uid []byte) {
	print("uid:")
	for _, b := range uid {
		print(" ")
		if b < 0x10 {
			print("0")
		}
		print(strconv.FormatUint(uint64(b), 16))
	}
	println()
}

// selectCard wakes a card in range and returns its UID.
func selectCard(rfid *rc522.Device) ([]byte, error) {
	ok, err := rfid.Wakeup()
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, rc522.ErrNoTag
	}
	return rfid.ReadUID()
}

// dumpSector authenticates a sector with key A and dumps its blocks.
// A failed authentication leaves the card unselected, so the caller
// must select it again.
func dumpSector(rfid *rc522.Device, sector int, uid []byte) error {
	first := byte(sector * blocksPerSector)

	err := rfid.Authenticate(rc522.AuthKeyA, first, DefaultKey[:], uid)
	if err != nil {
		return err
	}

	for block := first; block < first+blocksPerSector; block++ {
		data, err := rfid.ReadBlock(block)
		if err != nil {
			return err
		}
		hexdump(uint(block)*16, data)
	}
	return nil
}

func dumpCard(rfid *rc522.Device, uid []byte) {
	failed := 0
	for sector := 0; sector < sectors; sector++ {
		err := dumpSector(rfid, sector, uid)
		if err == nil {
			continue
		}
		failed++
		println("sector", sector, "error:", err.Error())

		// The card drops out of the selected state; pick it up again.
		_ = rfid.StopCrypto()
		if sector+1 >= sectors {
			break
		}
		var serr error
		uid, serr = selectCard(rfid)
		if serr != nil {
			println("lost card:", serr.Error())
			return
		}
	}
	if failed > 0 {
		println(failed, "of", sectors, "sectors unreadable with the default key")
	}
}

func main() {
	println("startup..")
	blink(3)

	machine.SPI0.Configure(machine.SPIConfig{
		Frequency: 4000000, // 4MHz
		Mode:      0,
	})

	csPin := machine.D7
	csPin.Configure(machine.PinConfig{Mode: machine.PinOutput})
	rstPin := machine.D6
	rstPin.Configure(machine.PinConfig{Mode: machine.PinOutput})

	rfid := rc522.New(machine.SPI0, csPin, rstPin)
	if err := rfid.Configure(rc522.Config{}); err != nil {
		println("failed to configure:", err.Error())
		for {
			blink1()
		}
	}

	ver, err := rfid.GetVersion()
	if err != nil {
		println("failed to read version:", err.Error())
	} else {
		println("chip version:", strconv.FormatUint(uint64(ver), 16))
	}
	println("place tag")

	for {
		ok, err := rfid.Request()
		if err != nil {
			println("request error:", err.Error())
		}
		if !ok {
			time.Sleep(100 * time.Millisecond)
			continue
		}
		println("card detected")
		uid, err := rfid.ReadUID()
		if err != nil {
			println("error during read uid:", err.Error())
			time.Sleep(100 * time.Millisecond)
			continue
		}
		printUID(uid)

		dumpCard(rfid, uid)

		_ = rfid.HaltA()
		_ = rfid.StopCrypto()
		println("done, remove tag")
	}
}
