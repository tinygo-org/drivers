//go:build ninafw && !arduino_mkrwifi1010 && !matrixportal_m4

package main

import "machine"

var uart = machine.UART_NINA

const resetIsHigh = false
