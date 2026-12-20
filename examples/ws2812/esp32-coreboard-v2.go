//go:build esp32_coreboard_v2

package main

import "machine"

func init() {
	// Replace neo in the code below to match the pin
	// that you are using if different.
	neo = machine.IO4
}
