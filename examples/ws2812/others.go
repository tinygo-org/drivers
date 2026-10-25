//go:build !digispark && !arduino && !arduino_uno && !xiao_esp32c3 && !teensy36 && !xiao_esp32s3 && !esp32_coreboard_v2 && !arduino_due

package main

import "machine"

func init() {
	// Replace neo in the code below to match the pin
	// that you are using if different.
	neo = machine.WS2812
}
