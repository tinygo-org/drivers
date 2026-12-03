package main

import (
	"machine"
	"time"

	"tinygo.org/x/drivers/mcp2515"
)

var (
	spi   = machine.SPI0
	csPin = machine.D5
)

func main() {
	spi.Configure(machine.SPIConfig{
		Frequency: 115200,
		SCK:       machine.SPI0_SCK_PIN,
		SDO:       machine.SPI0_SDO_PIN,
		SDI:       machine.SPI0_SDI_PIN,
		Mode:      0})
	can := mcp2515.New(spi, csPin)
	can.Configure(mcp2515.Configuration{})
	err := can.Begin(mcp2515.CAN500kBps, mcp2515.Clock8MHz)
	if err != nil {
		failMessage(err.Error())
	}

	for {
		err := can.Tx(0x111, 8, []byte{0x00, 0xAA, 0x55, 0xAA, 0x55, 0xAA, 0x55, 0xAA})
		if err != nil {
			failMessage(err.Error())
		}
		if can.Received() {
			msg, err := can.Rx()
			if err != nil {
				failMessage(err.Error())
			}
			print("CAN-ID: ")
			printHex(msg.ID, 3)
			print(" dlc: ", msg.Dlc, " data: ")
			for _, b := range msg.Data {
				printHex(uint32(b), 2)
				print(" ")
			}
			println()
		}
		time.Sleep(time.Millisecond * 500)
	}
}

func failMessage(msg string) {
	for {
		println(msg)
		time.Sleep(1 * time.Second)
	}
}

// printHex prints the lowest digits of v in uppercase hexadecimal.
func printHex(v uint32, digits int) {
	const hex = "0123456789ABCDEF"
	for i := digits - 1; i >= 0; i-- {
		n := v >> (4 * i) & 0xF
		print(hex[n : n+1])
	}
}
