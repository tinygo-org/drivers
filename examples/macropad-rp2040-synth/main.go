//go:build macropad_rp2040

// This example turns the Adafruit MacroPad RP2040 into a small synthesizer.
// Each key plays a note, the encoder selects the octave, and a press of the
// encoder turns the sound on or off.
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
	"tinygo.org/x/tinyfont/freesans"
	"tinygo.org/x/tinyfont/proggy"
)

const (
	numKeys   = 12
	minOctave = 1
	maxOctave = 7
	idleGlow  = 16
	noKey     = -1
)

var (
	on = color.RGBA{R: 255, G: 255, B: 255, A: 255}

	noteNames = [numKeys]string{"C", "C#", "D", "D#", "E", "F", "F#", "G", "G#", "A", "A#", "B"}

	screen = sh1106.NewSPI(machine.SPI1, machine.OLED_DC, machine.OLED_RST, machine.OLED_CS)
	knob   = encoders.NewQuadratureViaInterrupt(machine.ROT_B, machine.ROT_A)
)

type synth struct {
	speaker tone.Speaker
	held    [numKeys]bool
	glow    [numKeys]uint8
	active  int
	octave  int
	muted   bool
	playing tone.Note
}

func main() {
	machine.SPI1.Configure(machine.SPIConfig{Frequency: 8_000_000})
	screen.Configure(sh1106.Config{Width: 128, Height: 64})

	for i := 0; i < numKeys; i++ {
		keyPin(i).Configure(machine.PinConfig{Mode: machine.PinInputPullup})
	}
	machine.BUTTON.Configure(machine.PinConfig{Mode: machine.PinInputPullup})
	knob.Configure(encoders.QuadratureConfig{Precision: 4})

	machine.NEOPIXEL.Configure(machine.PinConfig{Mode: machine.PinOutput})
	leds := ws2812.NewWS2812(machine.NEOPIXEL)

	machine.SPEAKER_ENABLE.Configure(machine.PinConfig{Mode: machine.PinOutput})
	machine.SPEAKER_ENABLE.High()
	speaker, err := tone.New(machine.PWM0, machine.SPEAKER)
	if err != nil {
		println("could not configure the speaker:", err.Error())
		return
	}

	machine.I2C0.Configure(machine.I2CConfig{})
	devices := countI2C()
	println("I2C devices:", devices)

	s := synth{speaker: speaker, active: noKey, octave: 4}
	knob.SetPosition(s.octave)

	var frame [numKeys]color.RGBA
	wasPressed := false
	for {
		pressed := !machine.BUTTON.Get()
		if pressed && !wasPressed {
			s.muted = !s.muted
		}
		wasPressed = pressed

		s.readKnob()
		s.readKeys()
		s.play()

		for i := range frame {
			frame[i] = scale(hue(i*768/numKeys), s.glow[i])
		}
		leds.WriteColors(frame[:])
		s.draw(devices)

		time.Sleep(10 * time.Millisecond)
	}
}

func keyPin(i int) machine.Pin {
	return machine.KEY1 + machine.Pin(i)
}

func (s *synth) readKnob() {
	position := knob.Position()
	s.octave = min(max(position, minOctave), maxOctave)
	if s.octave != position {
		knob.SetPosition(s.octave)
	}
}

// readKeys makes the most recently pressed key the active one.
func (s *synth) readKeys() {
	for i := range s.held {
		down := !keyPin(i).Get()
		if down && !s.held[i] {
			s.active = i
		}
		s.held[i] = down

		if down {
			s.glow[i] = 255
		} else if s.glow[i] > idleGlow {
			s.glow[i] -= (s.glow[i]-idleGlow)/16 + 1
		} else {
			s.glow[i] = idleGlow
		}
	}

	if s.active != noKey && !s.held[s.active] {
		s.active = noKey
		for i, down := range s.held {
			if down {
				s.active = i
			}
		}
	}
}

func (s *synth) play() {
	var note tone.Note
	if s.active != noKey && !s.muted {
		note = tone.C1 + tone.Note((s.octave-1)*12+s.active)
	}
	if note != s.playing {
		s.speaker.SetNote(note)
		s.playing = note
	}
}

func (s *synth) draw(devices int) {
	screen.ClearBuffer()

	name := "--"
	if s.active != noKey {
		name = noteNames[s.active] + strconv.Itoa(s.octave)
	}
	tinyfont.WriteLine(&screen, &freesans.Bold18pt7b, 0, 28, name, on)

	sound := "Sound on"
	if s.muted {
		sound = "Sound off"
	}
	tinyfont.WriteLine(&screen, &proggy.TinySZ8pt7b, 0, 42, "Octave "+strconv.Itoa(s.octave), on)
	tinyfont.WriteLine(&screen, &proggy.TinySZ8pt7b, 0, 52, sound, on)
	tinyfont.WriteLine(&screen, &proggy.TinySZ8pt7b, 0, 62, "I2C devices "+strconv.Itoa(devices), on)

	for i, down := range s.held {
		drawKey(int16(82+i%3*16), int16(i/3*16), down)
	}
	screen.Display()
}

// drawKey draws a 14 pixel square, filled when the key is down.
func drawKey(left, top int16, down bool) {
	const last = 13
	for y := int16(0); y <= last; y++ {
		for x := int16(0); x <= last; x++ {
			if down || x == 0 || y == 0 || x == last || y == last {
				screen.SetPixel(left+x, top+y, on)
			}
		}
	}
}

// countI2C counts the devices that answer a one byte read on the STEMMA QT port.
func countI2C() int {
	count := 0
	var data [1]byte
	for addr := uint16(0x08); addr < 0x78; addr++ {
		if machine.I2C0.Tx(addr, nil, data[:]) == nil {
			count++
		}
	}
	return count
}

// hue returns a saturated color for an angle from 0 to 767.
func hue(angle int) color.RGBA {
	return color.RGBA{
		R: ramp(angle),
		G: ramp((angle + 512) % 768),
		B: ramp((angle + 256) % 768),
		A: 255,
	}
}

// ramp is brightest at 0 and falls to zero 256 steps away.
func ramp(angle int) uint8 {
	return uint8(max(255-min(angle, 768-angle), 0))
}

func scale(c color.RGBA, level uint8) color.RGBA {
	c.R = uint8(uint16(c.R) * uint16(level) / 255)
	c.G = uint8(uint16(c.G) * uint16(level) / 255)
	c.B = uint8(uint16(c.B) * uint16(level) / 255)
	return c
}
