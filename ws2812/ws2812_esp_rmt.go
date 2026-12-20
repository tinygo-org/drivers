//go:build machine.rmt

package ws2812

import (
	"image/color"
	"machine"
	"machine/rmt"
)

// WS2812 bit timing at 100 ns per tick (WS2812B datasheet, "Data transfer time").
var (
	rmtBit0 = rmt.NewSymbol(true, 4, false, 9)
	rmtBit1 = rmt.NewSymbol(true, 8, false, 5)
)

var rmtFree = []*rmt.Channel{rmt.Channel0, rmt.Channel1}

// newWS2812Device creates a WS2812 device using an RMT channel for hardware-timed control.
// If no RMT channel is free, it falls back to the bit-bang driver.
func newWS2812Device(pin machine.Pin) Device {
	if len(rmtFree) == 0 {
		return Device{Pin: pin, brightness: 255, writeColorFunc: writeColorsRGB}
	}
	ch := rmtFree[0]
	err := ch.Configure(rmt.Config{Pin: pin, Resolution: 10_000_000})
	if err != nil {
		return Device{Pin: pin, brightness: 255, writeColorFunc: writeColorsRGB}
	}
	rmtFree = rmtFree[1:]

	var grb []byte
	return Device{
		Pin:        pin,
		brightness: 255,
		writeColorFunc: func(_ Device, buf []color.RGBA, brightness uint8) error {
			grb = grb[:0]
			for _, c := range buf {
				r, g, b := applyBrightness(c, brightness)
				grb = append(grb, g, r, b)
			}
			return ch.WriteBits(grb, rmtBit0, rmtBit1)
		},
	}
}
