//go:build macropad_rp2040

// This example uses the keys, encoder, NeoPixels, OLED, speaker and STEMMA QT
// port of the Adafruit MacroPad RP2040.
//
// It is a translation of Adafruit's MIT licensed Arduino demo for the MacroPad.
// See https://learn.adafruit.com/adafruit-macropad-rp2040/arduino and
// https://github.com/adafruit/Adafruit_CircuitPython_MacroPad
package main

import (
	"image/color"
	"machine"
	"strconv"
	"time"

	"tinygo.org/x/drivers/encoders"
	"tinygo.org/x/drivers/sh1106"
	"tinygo.org/x/drivers/tone"
	"tinygo.org/x/drivers/ws2812"
	"tinygo.org/x/tinyfont"
	"tinygo.org/x/tinyfont/proggy"
)

// frameDelay sets the speed of the color wheel, which has 256 steps.
const frameDelay = 20 * time.Millisecond

var (
	white = color.RGBA{R: 255, G: 255, B: 255, A: 255}

	display = sh1106.NewSPI(machine.SPI1, machine.OLED_DC, machine.OLED_RST, machine.OLED_CS)

	encoder = encoders.NewQuadratureViaInterrupt(machine.ROT_B, machine.ROT_A)

	keys = [machine.NeopixelCount]machine.Pin{
		machine.KEY1, machine.KEY2, machine.KEY3,
		machine.KEY4, machine.KEY5, machine.KEY6,
		machine.KEY7, machine.KEY8, machine.KEY9,
		machine.KEY10, machine.KEY11, machine.KEY12,
	}

	colors   [machine.NeopixelCount]color.RGBA
	i2cFound [128]bool
)

func main() {
	time.Sleep(100 * time.Millisecond)
	println("Adafruit Macropad with RP2040")

	machine.NEOPIXEL.Configure(machine.PinConfig{Mode: machine.PinOutput})
	pixels := ws2812.NewWS2812(machine.NEOPIXEL)
	pixels.WriteColors(colors[:])

	check("SPI1", machine.SPI1.Configure(machine.SPIConfig{Frequency: 8_000_000}))
	display.Configure(sh1106.Config{Width: 128, Height: 64})
	display.ClearDisplay()

	machine.SWITCH.Configure(machine.PinConfig{Mode: machine.PinInputPullup})
	for _, key := range keys {
		key.Configure(machine.PinConfig{Mode: machine.PinInputPullup})
	}

	check("encoder", encoder.Configure(encoders.QuadratureConfig{Precision: 4}))
	check("I2C0", machine.I2C0.Configure(machine.I2CConfig{}))

	playTones()

	position := 0
	for j := uint8(0); ; j++ {
		display.ClearBuffer()
		print8(0, 0, "* Adafruit Macropad *")

		if p := encoder.Position(); p != position {
			direction := 1
			if p < position {
				direction = -1
			}
			println("Encoder:", p, "Direction:", direction)
			position = p
		}
		print8(0, 8, "Rotary encoder: "+strconv.Itoa(position))

		if j&0x3f == 0 {
			scanI2C()
		}
		line := "I2C Scan: "
		for address, found := range i2cFound {
			if found {
				line += hex(address) + " "
			}
		}
		print8(0, 16, line)

		if !machine.SWITCH.Get() {
			println("Encoder button")
			print8(0, 24, "Encoder pressed")
			pixels.SetBrightness(255)
		} else {
			pixels.SetBrightness(80)
		}

		for i := range colors {
			colors[i] = wheel(uint8(i*256/len(colors)) + j)
		}
		for i, key := range keys {
			if !key.Get() {
				println("Switch", i+1)
				colors[i] = white
				print8(int16(i%3)*48, 32+int16(i/3)*8, "KEY"+strconv.Itoa(i+1))
			}
		}

		pixels.WriteColors(colors[:])
		display.Display()
		time.Sleep(frameDelay)
	}
}

// playTones enables the speaker and plays B5 and then E6.
func playTones() {
	machine.SPEAKER_ENABLE.Configure(machine.PinConfig{Mode: machine.PinOutput})
	machine.SPEAKER_ENABLE.High()

	speaker, err := tone.New(machine.PWM0, machine.SPEAKER)
	check("speaker", err)
	if err != nil {
		return
	}
	speaker.SetPeriod(1_000_000_000 / 988)
	time.Sleep(100 * time.Millisecond)
	speaker.SetPeriod(1_000_000_000 / 1319)
	time.Sleep(200 * time.Millisecond)
	speaker.Stop()
}

// scanI2C records which addresses respond on the STEMMA QT port.
func scanI2C() {
	print("Scanning I2C:")
	// A zero length Tx does not touch the bus, so probe with a 1 byte read.
	var buf [1]byte
	for address := range i2cFound {
		i2cFound[address] = machine.I2C0.Tx(uint16(address), nil, buf[:]) == nil
		if i2cFound[address] {
			print(" ", hex(address))
		}
	}
	println()
}

// print8 draws s with the top left corner of its first 6x8 cell at x, y.
func print8(x, y int16, s string) {
	tinyfont.WriteLine(&display, &proggy.TinySZ8pt7b, x, y+7, s, white)
}

func hex(v int) string {
	return "0x" + strconv.FormatInt(int64(v), 16)
}

// wheel maps 0 to 255 to a color that goes from red to blue to green to red.
func wheel(pos uint8) color.RGBA {
	switch {
	case pos < 85:
		return color.RGBA{R: 255 - pos*3, B: pos * 3, A: 255}
	case pos < 170:
		pos -= 85
		return color.RGBA{G: pos * 3, B: 255 - pos*3, A: 255}
	default:
		pos -= 170
		return color.RGBA{R: pos * 3, G: 255 - pos*3, A: 255}
	}
}

func check(name string, err error) {
	if err != nil {
		println(name, "error:", err.Error())
	}
}
