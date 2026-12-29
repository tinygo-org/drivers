package axs5106

import (
	"errors"
	"testing"
	"time"

	qt "github.com/frankban/quicktest"
	"tinygo.org/x/drivers/touch"
)

var errBus = errors.New("bus error")

// fakeBus answers register reads with report.
type fakeBus struct {
	c       *qt.C
	report  [6]byte       // count and first point, read_data in the Waveshare demo
	reg     int           // register written last, -1 after a read
	waited  time.Duration // wait since the register write
	reads   int
	failAt  map[int]bool // fail these transfers, counted from 1
	ops     int
	resets  []any // reset pin levels and waits outside a register read
	handler func()
}

// newFake returns a fakeBus that also records the driver's waits.
func newFake(c *qt.C) *fakeBus {
	f := &fakeBus{c: c, reg: -1, failAt: map[int]bool{}}
	sleep = f.sleep
	c.Cleanup(func() { sleep = time.Sleep })
	return f
}

func (f *fakeBus) sleep(d time.Duration) {
	if f.reg == -1 {
		f.resets = append(f.resets, d)
		return
	}
	f.waited += d
}

func (f *fakeBus) Tx(addr uint16, w, r []byte) error {
	// Address from esp_lcd_touch_axs5106.h line 38 in the Waveshare demo.
	f.c.Assert(addr, qt.Equals, uint16(0x63))
	f.ops++
	if f.failAt[f.ops] {
		f.reg = -1
		return errBus
	}
	// The report starts at register 0x01, esp_lcd_touch_axs5106.c lines 17 and 130.
	if len(w) > 0 {
		f.c.Assert(r, qt.HasLen, 0, qt.Commentf("combined write and read"))
		f.c.Assert(w, qt.DeepEquals, []byte{0x01})
		f.reg, f.waited = int(w[0]), 0
		return nil
	}
	f.c.Assert(f.reg, qt.Equals, 0x01, qt.Commentf("read without register"))
	// Twr over 45 us (AXS5106S datasheet chapter 3, p. 9), the driver waits 100 us.
	f.c.Assert(f.waited, qt.Equals, 100*time.Microsecond)
	f.c.Assert(r, qt.HasLen, 6)
	copy(r, f.report[:])
	f.reg = -1
	f.reads++
	return nil
}

func (f *fakeBus) touch(x, y int) {
	f.report = [6]byte{0, 1, 0x80 | byte(x>>8), byte(x), byte(y >> 8), byte(y)}
}

type pinFunc func(bool)

func (p pinFunc) Set(level bool) { p(level) }

func configured(c *qt.C) (*Device, *fakeBus) {
	f := newFake(c)
	d := New(f, pinFunc(func(v bool) { f.resets = append(f.resets, v) }))
	c.Assert(d.Configure(Config{}), qt.IsNil)
	f.ops, f.reads = 0, 0
	return d, f
}

func TestConfigure(t *testing.T) {
	c := qt.New(t)
	d, f := configured(c)
	// 10 ms low and 10 ms after, touch_axs5106_reset in esp_lcd_touch_axs5106.c lines 254 to 257.
	c.Assert(f.resets, qt.DeepEquals, []any{false, 10 * time.Millisecond, true, 10 * time.Millisecond})
	c.Assert([]int{d.width, d.height}, qt.DeepEquals, []int{172, 320})
}

func TestMaxBaudrate(t *testing.T) {
	// Up to 400 kHz, AXS5106S datasheet 2.1.2, p. 6.
	qt.New(t).Assert(MaxBaudrate, qt.Equals, 400_000)
}

func TestConfigureCheckRead(t *testing.T) {
	c := qt.New(t)
	f := newFake(c)
	c.Assert(New(f, nil).Configure(Config{}), qt.IsNil)
	c.Assert(f.reads, qt.Equals, 1)

	f = newFake(c)
	f.failAt = map[int]bool{2: true}
	c.Assert(New(f, nil).Configure(Config{}), qt.Equals, errBus)
	c.Assert(f.ops, qt.Equals, 2)
}

func TestConfigSize(t *testing.T) {
	c := qt.New(t)
	for _, tt := range []struct{ cfg, want Config }{
		{Config{}, Config{172, 320}},
		{Config{Width: 1, Height: 1}, Config{172, 320}},
		{Config{Width: 100}, Config{100, 320}},
		{Config{Width: 100, Height: 200}, Config{100, 200}},
	} {
		d := New(newFake(c), nil)
		c.Assert(d.Configure(tt.cfg), qt.IsNil)
		c.Assert(Config{d.width, d.height}, qt.Equals, tt.want, qt.Commentf("%+v", tt.cfg))
	}
}

func TestRead(t *testing.T) {
	c := qt.New(t)
	d, f := configured(c)
	x, y, touched, err := d.Read()
	c.Assert(err, qt.IsNil)
	c.Assert(touched, qt.IsFalse)

	f.touch(171, 319)
	x, y, touched, err = d.Read()
	c.Assert(err, qt.IsNil)
	c.Assert([]int{x, y}, qt.DeepEquals, []int{171, 319})
	c.Assert(touched, qt.IsTrue)

	f.touch(172, 0)
	_, _, touched, err = d.Read()
	c.Assert(err, qt.Equals, ErrBadReport)
	c.Assert(touched, qt.IsFalse)
	f.touch(0, 320)
	_, _, _, err = d.Read()
	c.Assert(err, qt.Equals, ErrBadReport)

	f.failAt[f.ops+2] = true
	_, _, _, err = d.Read()
	c.Assert(err, qt.Equals, errBus)
}

func TestReadReport(t *testing.T) {
	c := qt.New(t)
	d, f := configured(c)
	// Reports read on the Waveshare board, press and release.
	f.report = [6]byte{0x00, 0x01, 0x80, 0x68, 0x00, 0x55}
	x, y, touched, err := d.Read()
	c.Assert(err, qt.IsNil)
	c.Assert([]any{x, y, touched}, qt.DeepEquals, []any{104, 85, true})
	f.report = [6]byte{0x00, 0x00, 0x40, 0x6b, 0x00, 0x55}
	_, _, touched, err = d.Read()
	c.Assert(err, qt.IsNil)
	c.Assert(touched, qt.IsFalse)

	// Only the low nibble of the count counts, so 0x10 is no touch.
	f.touch(10, 20)
	f.report[1] = 0x10
	_, _, touched, err = d.Read()
	c.Assert(err, qt.IsNil)
	c.Assert(touched, qt.IsFalse)
	for _, n := range []byte{2, 0x08} {
		f.report[1] = n
		x, y, touched, _ = d.Read()
		c.Assert([]any{x, y, touched}, qt.DeepEquals, []any{10, 20, true})
	}

	// The high nibbles of the coordinate bytes are not part of the value,
	// but bit 3 is.
	f.touch(1, 2)
	f.report[2] |= 0xF0
	f.report[4] |= 0xF0
	x, y, _, err = d.Read()
	c.Assert(err, qt.IsNil)
	c.Assert([]int{x, y}, qt.DeepEquals, []int{1, 2})
	for _, i := range []int{2, 4} {
		f.touch(1, 2)
		f.report[i] |= 0x08
		_, _, _, err = d.Read()
		c.Assert(err, qt.Equals, ErrBadReport, qt.Commentf("byte %d", i))
	}
}

func TestInterrupt(t *testing.T) {
	c := qt.New(t)
	d, f := configured(c)
	irq := func(cb func()) error { f.handler = cb; return nil }
	c.Assert(d.UseInterrupt(irq), qt.IsNil)

	f.touch(10, 20)
	x, y, touched, err := d.Read()
	c.Assert(err, qt.IsNil)
	c.Assert([]int{x, y}, qt.DeepEquals, []int{10, 20})
	c.Assert(touched, qt.IsTrue)
	c.Assert(f.reads, qt.Equals, 1)

	// No pulse, no bus traffic, the last point is returned.
	f.touch(30, 40)
	x, y, _, _ = d.Read()
	c.Assert([]int{x, y}, qt.DeepEquals, []int{10, 20})
	c.Assert(f.reads, qt.Equals, 1)

	// A failed read is retried on the next call without a new pulse.
	f.handler()
	f.failAt[f.ops+1] = true
	_, _, _, err = d.Read()
	c.Assert(err, qt.Equals, errBus)
	x, y, _, err = d.Read()
	c.Assert(err, qt.IsNil)
	c.Assert([]int{x, y}, qt.DeepEquals, []int{30, 40})
	c.Assert(f.reads, qt.Equals, 2)
}

func TestInterruptSetupError(t *testing.T) {
	c := qt.New(t)
	d, f := configured(c)
	c.Assert(d.UseInterrupt(func(func()) error { return errBus }), qt.Equals, errBus)
	f.touch(1, 2)
	d.Read()
	d.Read()
	c.Assert(f.reads, qt.Equals, 2)
}

func TestReadTouchPoint(t *testing.T) {
	c := qt.New(t)
	d, f := configured(c)
	c.Assert(d.ReadTouchPoint(), qt.Equals, touch.Point{})
	f.touch(171, 0)
	c.Assert(d.ReadTouchPoint(), qt.Equals, touch.Point{X: 0xFFFF, Y: 0, Z: 0xFFFF})
	f.touch(0, 319)
	c.Assert(d.ReadTouchPoint(), qt.Equals, touch.Point{X: 0, Y: 0xFFFF, Z: 0xFFFF})
	f.touch(200, 0)
	c.Assert(d.ReadTouchPoint(), qt.Equals, touch.Point{})
}
