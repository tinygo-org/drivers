// Package axs5106 implements a driver for the AXS5106 capacitive touch
// controller, as used on the Waveshare ESP32-S3-Touch-LCD-1.47.
//
// Datasheet: https://files.waveshare.com/wiki/common/AXS5106_DataSheet_EN.pdf
// It describes the AXS5106S, the Waveshare board has the AXS5106L.
package axs5106 // import "tinygo.org/x/drivers/axs5106"

import (
	"errors"
	"sync/atomic"
	"time"

	"tinygo.org/x/drivers"
	"tinygo.org/x/drivers/internal/pin"
	"tinygo.org/x/drivers/touch"
)

// ErrBadReport is returned for a report with a point outside the panel.
var ErrBadReport = errors.New("axs5106: point outside the panel")

// sleep is time.Sleep, tests replace it to check the waits.
var sleep = time.Sleep

// Device is an AXS5106 on an I2C bus.
type Device struct {
	bus    drivers.I2C
	reset  pin.Output // nil if not connected
	width  int
	height int
	buf    [reportLen]byte

	// With an interrupt, Read only reads the controller after a report
	// pulse and otherwise returns the last point.
	useInt  bool
	pending atomic.Bool
	last    point
}

type point struct {
	x, y    int
	touched bool
}

// Config is the panel configuration.
type Config struct {
	// Width and Height are the ranges of the raw X and Y coordinates. Values
	// below 2 select the 172x320 panel of the Waveshare ESP32-S3-Touch-LCD-1.47.
	Width  int
	Height int
}

// New returns a Device. The bus must already be configured at up to 400 kHz
// and reset as an output. reset may be nil.
func New(bus drivers.I2C, reset pin.Output) *Device {
	return &Device{bus: bus, reset: reset}
}

// Configure resets the controller and checks that it answers.
func (d *Device) Configure(cfg Config) error {
	d.width, d.height = defaultWidth, defaultHeight
	if cfg.Width >= 2 {
		d.width = cfg.Width
	}
	if cfg.Height >= 2 {
		d.height = cfg.Height
	}
	if d.reset != nil {
		d.reset.Set(false)
		sleep(resetTime)
		d.reset.Set(true)
		sleep(resetTime)
	}
	return d.readReport()
}

// UseInterrupt makes Read talk to the controller only after the INT pin
// signals a new report. A callback on both edges just reads twice per report.
func (d *Device) UseInterrupt(irq pin.InterruptFunc) error {
	d.pending.Store(true)
	if err := irq(func() { d.pending.Store(true) }); err != nil {
		return err
	}
	d.useInt = true
	return nil
}

// Read returns the touch point in raw panel coordinates and whether the
// panel is touched. A failed read should be skipped and retried.
func (d *Device) Read() (x, y int, touched bool, err error) {
	if d.useInt && !d.pending.Swap(false) {
		return d.last.x, d.last.y, d.last.touched, nil
	}
	p, err := d.readPoint()
	if err != nil {
		d.pending.Store(true)
		return 0, 0, false, err
	}
	d.last = p
	return p.x, p.y, p.touched, nil
}

// readPoint reads one report and decodes the first point as read_data in
// the Waveshare demo does. The high nibbles of the coordinates are not used.
func (d *Device) readPoint() (point, error) {
	if err := d.readReport(); err != nil {
		return point{}, err
	}
	if d.buf[1]&0x0F == 0 {
		return point{}, nil
	}
	x := int(d.buf[2]&0x0F)<<8 | int(d.buf[3])
	y := int(d.buf[4]&0x0F)<<8 | int(d.buf[5])
	if x >= d.width || y >= d.height {
		return point{}, ErrBadReport
	}
	return point{x, y, true}, nil
}

// readReport writes the register address and reads in a second transfer,
// with the wait from the datasheet chapter 3 in between.
func (d *Device) readReport() error {
	d.buf[0] = regReport
	if err := d.bus.Tx(Address, d.buf[:1], nil); err != nil {
		return err
	}
	sleep(registerWait)
	return d.bus.Tx(Address, nil, d.buf[:])
}

// ReadTouchPoint implements touch.Pointer. X and Y are scaled to 0 to 0xFFFF
// and Z is 0xFFFF while touched. A failed read returns no touch.
func (d *Device) ReadTouchPoint() touch.Point {
	x, y, touched, err := d.Read()
	if err != nil || !touched {
		return touch.Point{}
	}
	return touch.Point{
		X: x * 0xFFFF / (d.width - 1),
		Y: y * 0xFFFF / (d.height - 1),
		Z: 0xFFFF,
	}
}
