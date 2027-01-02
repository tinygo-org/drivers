// This example uses the pins of the Waveshare ESP32-S3-Touch-LCD-1.47.
package main

import (
	"image/color"
	"machine"
	"time"

	"tinygo.org/x/drivers"
	"tinygo.org/x/drivers/jd9853"
)

const (
	sck   = machine.GPIO38
	sdo   = machine.GPIO39
	csPin = machine.GPIO21
	dcPin = machine.GPIO45
	rst   = machine.GPIO40
	bl    = machine.GPIO46
)

var colors = []color.RGBA{
	{R: 0xFF, A: 0xFF},
	{G: 0xFF, A: 0xFF},
	{B: 0xFF, A: 0xFF},
	{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF},
}

func main() {
	for _, p := range []machine.Pin{csPin, dcPin, rst, bl} {
		p.Configure(machine.PinConfig{Mode: machine.PinOutput})
	}
	csPin.High()
	// The ESP32-S3 rounds this to 40 MHz, its 80 MHz SPI clock divided by 2.
	machine.SPI0.Configure(machine.SPIConfig{
		Frequency: jd9853.MaxBaudrate,
		SCK:       sck,
		SDO:       sdo,
	})

	display := jd9853.New(machine.SPI0, rst, dcPin, csPin, bl)
	// The Waveshare demo also turns on inversion for this panel.
	err := display.Configure(jd9853.Config{InvertColors: true})
	if err != nil {
		for {
			println("Error configuring display:", err.Error())
			time.Sleep(time.Second)
		}
	}

	for r := drivers.Rotation(0); ; r = (r + 1) % 4 {
		if err := display.SetRotation(r); err != nil {
			println("Error setting rotation:", err.Error())
		}
		drawBars(display)
		time.Sleep(2 * time.Second)
	}
}

// drawBars draws one bar per color and a black square in the top left
// corner, so the rotation can be seen.
func drawBars(display *jd9853.Device) {
	w, h := display.Size()
	bar := h / int16(len(colors))
	for i, c := range colors {
		if err := display.FillRectangle(0, int16(i)*bar, w, bar, c); err != nil {
			println("Error drawing:", err.Error())
		}
	}
	display.FillRectangle(0, 0, 20, 20, color.RGBA{A: 0xFF})
}
