//go:build tinygo && (rp2040 || rp2350 || stm32 || k210 || esp32 || esp32c3 || esp32s3 || esp32c6 || nrf || sam || (avr && (atmega328p || atmega328pb)))

// Implementation based on:
// https://gist.github.com/aykevl/3fc1683ed77bb0a9c07559dfe857304a

// Note: build constraints in this file list targets that define machine.PinToggle.
// If this is supported for additional targets in the future, they can be added above.

package encoders

import (
	"machine"
)

// NewQuadratureViaInterrupt returns a rotary encoder device that uses GPIO
// interrupts and a lookup table to keep track of quadrature state changes.
//
// This constructur is only available for TinyGo targets for which machine.PinToggle
// is defined as a valid interrupt type.
func NewQuadratureViaInterrupt(pinA, pinB machine.Pin) *QuadratureDevice {
	qd := NewQuadrature(
		pinA,
		pinB,
		func(cb func()) error {
			pinA.Configure(machine.PinConfig{Mode: machine.PinInputPullup})
			return pinA.SetInterrupt(machine.PinToggle, func(machine.Pin) { cb() })
		},
		func(cb func()) error {
			pinB.Configure(machine.PinConfig{Mode: machine.PinInputPullup})
			return pinB.SetInterrupt(machine.PinToggle, func(machine.Pin) { cb() })
		},
	}
