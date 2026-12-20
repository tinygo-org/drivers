// Touch piano: GPIO1 to GPIO14 play C4 to B5 on a MAX98357A.
// Amp wiring: BCLK GPIO15, LRC GPIO16, DIN GPIO17.
package main

import (
	"image/color"
	"machine"
	"machine/touch"
	"math"

	"tinygo.org/x/drivers/ws2812"
)

const (
	sampleRate = 44100
	numPads    = 14
	frames     = 128
	// Scan the pads every 8 buffers, about 23 ms.
	scanEvery = 8
)

var notes = [numPads]float64{
	261.63, 293.66, 329.63, 349.23, 392.00, 440.00, 493.88,
	523.25, 587.33, 659.25, 698.46, 783.99, 880.00, 987.77,
}

var wave [1024]int16

func main() {
	for i := range wave {
		x := 2 * math.Pi * float64(i) / float64(len(wave))
		wave[i] = int16((math.Sin(x) + 0.3*math.Sin(2*x) + 0.1*math.Sin(3*x)) * 9000)
	}
	var step [numPads]uint32
	for i, f := range notes {
		step[i] = uint32(f * float64(len(wave)) * (1 << 22) / sampleRate)
	}

	var pads [numPads]touch.Pad
	for i := range pads {
		pads[i] = touch.Pad{Pin: machine.Pin(i + 1)}
		if err := pads[i].Configure(); err != nil {
			println("configure", i+1, err.Error())
		}
	}

	machine.WS2812.Configure(machine.PinConfig{Mode: machine.PinOutput})
	led := ws2812.NewWS2812(machine.WS2812)
	led.WriteColors([]color.RGBA{{}})

	err := machine.I2S0.Configure(machine.I2SConfig{
		SCK:            machine.GPIO15,
		WS:             machine.GPIO16,
		SDO:            machine.GPIO17,
		SDI:            machine.NoPin,
		Mode:           machine.I2SModeSource,
		AudioFrequency: sampleRate,
		Stereo:         true,
	})
	if err != nil {
		println("i2s:", err.Error())
		return
	}

	var (
		buf   [frames]uint32
		phase uint32
		inc   uint32
		amp   int32 // envelope, 1<<16 is full scale
		held  bool
		last  = -1
		tick  int
		base  [numPads]uint32
	)
	for {
		// Measure the untouched values with I2S running, after about 0.5 s.
		// Do not touch the pads until then.
		if scan := tick / scanEvery; tick%scanEvery == 0 && scan >= 20 && scan < 28 {
			for i := range pads {
				base[i] += pads[i].Get() / 8
			}
		} else if tick%scanEvery == 0 && scan >= 28 {
			best, bestRise := -1, uint32(0)
			for i := range pads {
				v := pads[i].Get()
				if base[i] == 0 || v <= base[i] {
					continue
				}
				// Touched when the count rises more than 5 percent.
				rise := (v - base[i]) * 1000 / base[i]
				if rise > 50 && rise > bestRise {
					best, bestRise = i, rise
				}
			}
			if best != last {
				c := color.RGBA{}
				if best >= 0 {
					inc = step[best]
					amp = 1 << 16
					held = true
					c = hue(best * 360 / numPads)
					println("note", best+1, "rise", bestRise)
				} else {
					held = false
					println("release")
				}
				led.WriteColors([]color.RGBA{c})
				last = best
			}
		}
		tick++

		for i := range buf {
			s := int32(wave[phase>>22]) * (amp >> 4) >> 12
			buf[i] = uint32(uint16(s)) | uint32(uint16(s))<<16
			phase += inc
			// Slow decay while held, fast decay after release.
			if held {
				amp -= amp >> 15
			} else if amp > 512 {
				amp -= amp >> 9
			} else {
				amp = 0
			}
		}
		machine.I2S0.WriteStereo(buf[:])
	}
}

// hue returns a dim colour for h in degrees.
func hue(h int) color.RGBA {
	const max = 40
	x := uint8((h % 60) * max / 60)
	switch h / 60 {
	case 0:
		return color.RGBA{max, x, 0, 255}
	case 1:
		return color.RGBA{max - x, max, 0, 255}
	case 2:
		return color.RGBA{0, max, x, 255}
	case 3:
		return color.RGBA{0, max - x, max, 255}
	case 4:
		return color.RGBA{x, 0, max, 255}
	default:
		return color.RGBA{max, 0, max - x, 255}
	}
}
