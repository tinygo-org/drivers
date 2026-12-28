//go:build arduino_mkrwifi1010

package main

import "machine"

// UART1 is SERCOM5, which can also use the NINA pins.
var uart = machine.UART1

const resetIsHigh = true
