// Passthrough puts the ESP32 on a ninafw board into its bootloader and relays
// data between USB and the ESP32 UART, so that its firmware can be updated.
// See wifinina/README.md for how to use it.
package main

import (
	"machine"
	"time"
)

func main() {
	err := uart.Configure(machine.UARTConfig{
		BaudRate: 115200,
		TX:       machine.NINA_TX,
		RX:       machine.NINA_RX,
	})
	if err != nil {
		for {
			println("could not configure UART:", err.Error())
			time.Sleep(time.Second)
		}
	}

	startBootloader()

	var buf [64]byte
	for {
		n := 0
		for n < len(buf) && machine.Serial.Buffered() > 0 {
			buf[n], _ = machine.Serial.ReadByte()
			n++
		}
		if n > 0 {
			uart.Write(buf[:n])
		}
		if uart.Buffered() > 0 {
			n, _ := uart.Read(buf[:])
			machine.Serial.Write(buf[:n])
		}
	}
}

// startBootloader resets the ESP32 with GPIO0 low, which selects the serial bootloader.
// https://docs.espressif.com/projects/esptool/en/latest/esp32/advanced-topics/boot-mode-selection.html
func startBootloader() {
	machine.NINA_GPIO0.Configure(machine.PinConfig{Mode: machine.PinOutput})
	machine.NINA_RESETN.Configure(machine.PinConfig{Mode: machine.PinOutput})

	machine.NINA_GPIO0.Low()
	machine.NINA_RESETN.Set(resetIsHigh)
	time.Sleep(100 * time.Millisecond)
	machine.NINA_RESETN.Set(!resetIsHigh)
	time.Sleep(100 * time.Millisecond)
}
