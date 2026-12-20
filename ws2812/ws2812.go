//go:build tinygo

package ws2812

import (
	"errors"
	"image/color"
	"machine"
	"runtime/interrupt"
)

var errUnknownClockSpeed = errors.New("ws2812: unknown CPU clock speed")

// Device wraps a pin object for an easy driver interface.
type Device struct {
	Pin            machine.Pin
	brightness     uint8
	writeColorFunc func(Device, []color.RGBA, uint8) error
}

// deprecated, use NewWS2812 or NewSK6812 depending on which device you want.
// calls NewWS2812() to avoid breaking everyone's existing code.
func New(pin machine.Pin) Device {
	return NewWS2812(pin)
}

// NewWS2812 returns a new WS2812(RGB) driver.
// On RP2040/RP2350, it uses PIO for hardware-timed control.
// On ESP32 chips with an RMT driver in TinyGo, it uses an RMT channel.
// On other platforms, you must configure the pin as output before calling this.
func NewWS2812(pin machine.Pin) Device {
	return newWS2812Device(pin)
}

// NewSK6812 returns a new SK6812W/RGBW driver (4 channels, GRBW order, 32-bit protocol), for the 3 channels version use NewWS2812
// Use this for SK6812W strips that have a dedicated white channel controlled via color.A.
// It does not touch the pin object: you have to configure it as an output pin before
// calling this.
func NewSK6812(pin machine.Pin) Device {
	return Device{
		Pin:            pin,
		brightness:     255,
		writeColorFunc: writeColorsRGBA,
	}
}

// SetBrightness sets the global brightness (0-255).
func (d *Device) SetBrightness(b uint8) {
	d.brightness = b
}

// Write the raw bitstring out using the WS2812 protocol.
func (d Device) Write(buf []byte) (n int, err error) {
	// An interrupt between bytes can latch the strip mid-frame, see
	// https://github.com/tinygo-org/drivers/issues/923
	mask := interrupt.Disable()
	for _, c := range buf {
		d.WriteByte(c)
	}
	interrupt.Restore(mask)
	return len(buf), nil
}

// Write the given color slice out using the WS2812 protocol.
// Colors are sent out in the usual GRB(A) format.
func (d Device) WriteColors(buf []color.RGBA) (err error) {
	return d.writeColorFunc(d, buf, d.brightness)
}

func writeColorsRGB(d Device, buf []color.RGBA, brightness uint8) (err error) {
	mask := interrupt.Disable()
	for _, color := range buf {
		r, g, b := applyBrightness(color, brightness)
		d.WriteByte(g)       // green
		d.WriteByte(r)       // red
		err = d.WriteByte(b) // blue
	}
	interrupt.Restore(mask)
	return
}

func writeColorsRGBA(d Device, buf []color.RGBA, brightness uint8) (err error) {
	mask := interrupt.Disable()
	for _, color := range buf {
		r, g, b := applyBrightness(color, brightness)

		d.WriteByte(g)             // green
		d.WriteByte(r)             // red
		d.WriteByte(b)             // blue
		err = d.WriteByte(color.A) // alpha
	}
	interrupt.Restore(mask)
	return
}
