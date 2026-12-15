package jd9853

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image/color"
	"testing"
	"time"

	qt "github.com/frankban/quicktest"
	"tinygo.org/x/drivers"
	"tinygo.org/x/drivers/pixel"
)

// Command codes in the expectations are from the datasheet command list,
// 9.1.1, p. 88 to 90.

var errBus = errors.New("bus error")

// frame is one command with the data bytes after it and the wait after both.
type frame struct {
	Cmd  byte
	Data []byte
	Wait time.Duration
}

// fakeBus records the bytes sent while cs is low, split by the dc pin.
type fakeBus struct {
	c       *qt.C
	csLow   bool
	selects int // falling edges of cs
	cmdSel  int // selects at the last command
	dc      bool
	frames  []frame
	failAt  int   // fail the Nth transfer when non-zero
	failEr  error // error for failAt, errBus if nil
	ops     int
	bl      []bool
	reset   []any // reset pin levels and waits before the first command
}

// newFake returns a fakeBus that also records the driver's waits.
func newFake(c *qt.C) *fakeBus {
	f := &fakeBus{c: c}
	sleep = f.sleep
	c.Cleanup(func() { sleep = time.Sleep })
	return f
}

func (f *fakeBus) sleep(d time.Duration) {
	if len(f.frames) == 0 {
		f.reset = append(f.reset, d)
		return
	}
	f.frames[len(f.frames)-1].Wait += d
}

func (f *fakeBus) setCS(level bool) {
	if !level && !f.csLow {
		f.selects++
	}
	f.csLow = !level
}

func (f *fakeBus) fail() error {
	f.ops++
	if f.failAt != 0 && f.ops == f.failAt {
		if f.failEr != nil {
			return f.failEr
		}
		return errBus
	}
	return nil
}

func (f *fakeBus) Transfer(b byte) (byte, error) {
	f.c.Assert(f.csLow, qt.IsTrue, qt.Commentf("transfer with cs high"))
	f.c.Assert(f.dc, qt.IsFalse, qt.Commentf("command with dc high"))
	if err := f.fail(); err != nil {
		return 0, err
	}
	f.frames = append(f.frames, frame{Cmd: b})
	f.cmdSel = f.selects
	return 0, nil
}

func (f *fakeBus) Tx(w, r []byte) error {
	f.c.Assert(f.csLow, qt.IsTrue, qt.Commentf("tx with cs high"))
	f.c.Assert(f.dc, qt.IsTrue, qt.Commentf("data with dc low"))
	f.c.Assert(f.frames, qt.Not(qt.HasLen), 0)
	f.c.Assert(f.selects, qt.Equals, f.cmdSel, qt.Commentf("data in another cs frame than its command"))
	if err := f.fail(); err != nil {
		return err
	}
	last := &f.frames[len(f.frames)-1]
	last.Data = append(last.Data, w...)
	return nil
}

type pinFunc func(bool)

func (p pinFunc) Set(level bool) { p(level) }

func newDevice(c *qt.C) (*Device, *fakeBus) {
	f := newFake(c)
	d := New(f,
		pinFunc(func(v bool) { f.reset = append(f.reset, v) }),
		pinFunc(func(v bool) { f.dc = v }),
		pinFunc(f.setCS),
		pinFunc(func(v bool) { f.bl = append(f.bl, v) }))
	return d, f
}

func TestConfigure(t *testing.T) {
	c := qt.New(t)
	d, f := newDevice(c)
	c.Assert(d.Configure(Config{InvertColors: true, Rotation: drivers.Rotation90}), qt.IsNil)

	// Reset pulse over 10 us, then up to 120 ms reset time (datasheet 10.3.6, p. 163).
	c.Assert(f.reset, qt.DeepEquals, []any{false, 20 * time.Microsecond, true, 120 * time.Millisecond})
	c.Assert(f.csLow, qt.IsFalse)
	c.Assert(f.bl, qt.DeepEquals, []bool{true})
	c.Assert(f.frames, qt.HasLen, 32+2)
	c.Assert(initHash(f.frames[:32]), qt.Equals, initSHA256)
	// INVON, MADCTL with MV and MX.
	c.Assert(f.frames[32:], qt.DeepEquals, []frame{{Cmd: 0x21}, {Cmd: 0x36, Data: []byte{0x60}}})
	w, h := d.Size()
	c.Assert([]int16{w, h}, qt.DeepEquals, []int16{320, 172})
	c.Assert(d.Rotation(), qt.Equals, drivers.Rotation(drivers.Rotation90))
}

// initSHA256 is over the 32 entries of vendor_specific_init_default, computed
// from esp_lcd_jd9853.c lines 241 to 274 (link in init.go).
const initSHA256 = "7a26ba29ab73eb56bd05e7b0e82e209a27cd6c0e17e5ecdd354693ecc529e388"

// initHash hashes per frame the command, data length, data and the wait in
// ms as 2 bytes big endian.
func initHash(frames []frame) string {
	h := sha256.New()
	for _, fr := range frames {
		ms := fr.Wait / time.Millisecond
		h.Write([]byte{fr.Cmd, byte(len(fr.Data))})
		h.Write(fr.Data)
		h.Write([]byte{byte(ms >> 8), byte(ms)})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func TestConfigureWithoutResetPin(t *testing.T) {
	c := qt.New(t)
	f := newFake(c)
	d := New(f, nil, pinFunc(func(v bool) { f.dc = v }), pinFunc(f.setCS), nil)
	c.Assert(d.Configure(Config{}), qt.IsNil)
	// SWRESET only in sleep, entered 120 ms after SLPIN (9.2.2, p. 94, 9.2.11, p. 112).
	// After SWRESET in sleep 120 ms before SLPOUT (9.2.2, p. 94).
	c.Assert(f.frames[:2], qt.DeepEquals, []frame{
		{Cmd: 0x10, Wait: 120 * time.Millisecond},
		{Cmd: 0x01, Wait: 120 * time.Millisecond},
	})
	c.Assert(f.frames[2].Cmd, qt.Equals, byte(0x11))
	c.Assert(f.frames, qt.HasLen, 2+32+2)
	c.Assert(initHash(f.frames[2:34]), qt.Equals, initSHA256)
	// INVOFF, MADCTL 0.
	c.Assert(f.frames[34:], qt.DeepEquals, []frame{{Cmd: 0x20}, {Cmd: 0x36, Data: []byte{0x00}}})
	c.Assert(f.reset, qt.HasLen, 0)
}

func TestConfigureBusError(t *testing.T) {
	for _, n := range []int{1, 5, 60} {
		c := qt.New(t)
		d, f := newDevice(c)
		f.failAt = n
		c.Assert(d.Configure(Config{}), qt.Equals, errBus)
		c.Assert(f.csLow, qt.IsFalse, qt.Commentf("cs left low after error"))
		c.Assert(f.bl, qt.HasLen, 0)
	}
}

func TestConfigurePanelSize(t *testing.T) {
	c := qt.New(t)
	for _, cfg := range []Config{
		{Width: 240, Height: 320, ColumnOffset: 1},
		{Width: 240, Height: 320, RowOffset: 1},
		{Width: 0x7FFF, Height: 320, ColumnOffset: 1},
		{Width: 200, Height: 320, ColumnOffset: -100},
		{Width: 1},
		{Height: 1},
	} {
		d, f := newDevice(c)
		c.Assert(d.Configure(cfg), qt.Equals, ErrPanelSize, qt.Commentf("%+v", cfg))
		c.Assert(f.frames, qt.HasLen, 0)
	}
	d, _ := newDevice(c)
	c.Assert(d.Configure(Config{Width: 240, Height: 320}), qt.IsNil)
}

func TestGeometry(t *testing.T) {
	c := qt.New(t)
	// Asymmetric panel, so a swapped or unmirrored offset shows.
	p := Config{Width: 170, Height: 300, ColumnOffset: 10, RowOffset: 4}
	tests := []struct {
		r                      drivers.Rotation
		w, h, colOffs, rowOffs int16
	}{
		{drivers.Rotation0, 170, 300, 10, 4},
		{drivers.Rotation90, 300, 170, 4, 60},
		{drivers.Rotation180, 170, 300, 60, 16},
		{drivers.Rotation270, 300, 170, 16, 10},
	}
	for _, tt := range tests {
		w, h, co, ro := geometry(p, tt.r)
		c.Assert([]int16{w, h, co, ro}, qt.DeepEquals, []int16{tt.w, tt.h, tt.colOffs, tt.rowOffs}, qt.Commentf("rotation %d", tt.r))
	}
}

func TestDefaultPanelOffsets(t *testing.T) {
	c := qt.New(t)
	for r := drivers.Rotation(0); r <= drivers.Rotation270; r++ {
		_, _, co, ro := geometry(withDefaults(Config{}), r)
		c.Assert(co+ro, qt.Equals, int16(34), qt.Commentf("rotation %d", r))
	}
}

func TestSetRotationMADCTL(t *testing.T) {
	c := qt.New(t)
	// MY 0x80, MX 0x40, MV 0x20 (9.2.26, p. 136), directions from table 8.2, p. 64.
	for _, tt := range []struct {
		r      drivers.Rotation
		madctl byte
	}{
		{drivers.Rotation0, 0x00},
		{drivers.Rotation90, 0x60},  // x down the 320 axis, y from column 239
		{drivers.Rotation180, 0xC0}, // both axes mirrored
		{drivers.Rotation270, 0xA0}, // x up from page 319, y along the columns
	} {
		d, f := configured(c, drivers.Rotation0)
		c.Assert(d.SetRotation(tt.r), qt.IsNil)
		c.Assert(f.frames, qt.DeepEquals, []frame{{Cmd: 0x36, Data: []byte{tt.madctl}}}, qt.Commentf("rotation %d", tt.r))
	}
}

func TestInvertColors(t *testing.T) {
	c := qt.New(t)
	d, f := configured(c, drivers.Rotation0)
	c.Assert(d.InvertColors(true), qt.IsNil)
	c.Assert(d.InvertColors(false), qt.IsNil)
	c.Assert(f.frames, qt.DeepEquals, []frame{{Cmd: 0x21}, {Cmd: 0x20}})
}

func TestMaxBaudrate(t *testing.T) {
	// 16 ns write cycle, datasheet 10.3.3, p. 160.
	qt.New(t).Assert(MaxBaudrate, qt.Equals, 62_500_000)
}

func TestSetRotationUnsupported(t *testing.T) {
	c := qt.New(t)
	d, f := newDevice(c)
	c.Assert(d.Configure(Config{}), qt.IsNil)
	n := len(f.frames)
	c.Assert(d.SetRotation(drivers.Rotation0Mirror), qt.Equals, ErrUnsupportedRotation)
	c.Assert(f.frames, qt.HasLen, n)
	c.Assert(d.Rotation(), qt.Equals, drivers.Rotation(drivers.Rotation0))
}

func configured(c *qt.C, r drivers.Rotation) (*Device, *fakeBus) {
	d, f := newDevice(c)
	c.Assert(d.Configure(Config{Rotation: r}), qt.IsNil)
	f.frames, f.ops, f.selects = nil, 0, 0
	return d, f
}

func TestFillRectangle(t *testing.T) {
	c := qt.New(t)
	d, f := configured(c, drivers.Rotation0)
	c.Assert(d.FillRectangle(1, 2, 3, 2, color.RGBA{R: 0xFF, G: 0x00, B: 0x08, A: 0xFF}), qt.IsNil)
	c.Assert(f.frames, qt.DeepEquals, []frame{
		{Cmd: 0x2A, Data: []byte{0, 35, 0, 37}},
		{Cmd: 0x2B, Data: []byte{0, 2, 0, 3}},
		{Cmd: 0x2C, Data: []byte{0xF8, 0x01, 0xF8, 0x01, 0xF8, 0x01, 0xF8, 0x01, 0xF8, 0x01, 0xF8, 0x01}},
	})
	c.Assert(f.selects, qt.Equals, 1, qt.Commentf("window and pixels in one cs frame"))
	c.Assert(f.csLow, qt.IsFalse)
}

func TestFillScreenChunks(t *testing.T) {
	c := qt.New(t)
	d, f := configured(c, drivers.Rotation90)
	c.Assert(d.FillScreen(color.RGBA{}), qt.IsNil)
	c.Assert(f.frames[0], qt.DeepEquals, frame{Cmd: 0x2A, Data: []byte{0, 0, 0x01, 0x3F}})
	c.Assert(f.frames[1], qt.DeepEquals, frame{Cmd: 0x2B, Data: []byte{0, 34, 0, 205}})
	c.Assert(f.frames[2].Cmd, qt.Equals, byte(0x2C))
	c.Assert(f.frames[2].Data, qt.HasLen, 320*172*2)
	c.Assert(f.selects, qt.Equals, 1)
	// CASET and RASET take 2 transfers each, RAMWR 1, then one per row.
	c.Assert(f.ops, qt.Equals, 2+2+1+172)
}

func TestBounds(t *testing.T) {
	c := qt.New(t)
	d, f := configured(c, drivers.Rotation0)
	black := color.RGBA{}
	for _, r := range [][4]int16{{-1, 0, 1, 1}, {0, 0, 0, 1}, {171, 0, 2, 1}, {0, 319, 1, 2}, {1, 0, 0x7FFF, 1}} {
		c.Assert(d.FillRectangle(r[0], r[1], r[2], r[3], black), qt.Equals, ErrOutOfBounds, qt.Commentf("%v", r))
	}
	c.Assert(d.FillRectangle(171, 319, 1, 1, black), qt.IsNil)
	f.frames = nil
	d.SetPixel(172, 0, black)
	d.SetPixel(0, -1, black)
	c.Assert(f.frames, qt.HasLen, 0)
}

func TestSetPixelErrorForDisplay(t *testing.T) {
	c := qt.New(t)
	d, f := configured(c, drivers.Rotation0)
	f.failAt = 1
	d.SetPixel(0, 0, color.RGBA{})
	f.failAt, f.failEr = f.ops+1, errors.New("second error")
	d.SetPixel(1, 0, color.RGBA{})
	c.Assert(d.Display(), qt.Equals, errBus)
	c.Assert(d.Display(), qt.IsNil)
	c.Assert(f.csLow, qt.IsFalse)
}

func TestDrawBitmap(t *testing.T) {
	c := qt.New(t)
	d, f := configured(c, drivers.Rotation180)
	img := pixel.NewImage[pixel.RGB565BE](2, 1)
	img.Set(0, 0, pixel.NewColor[pixel.RGB565BE](0xFF, 0, 0))
	img.Set(1, 0, pixel.NewColor[pixel.RGB565BE](0, 0, 0xFF))
	c.Assert(d.DrawBitmap(0, 0, img), qt.IsNil)
	c.Assert(f.frames, qt.DeepEquals, []frame{
		{Cmd: 0x2A, Data: []byte{0, 34, 0, 35}},
		{Cmd: 0x2B, Data: []byte{0, 0, 0, 0}},
		{Cmd: 0x2C, Data: []byte{0xF8, 0x00, 0x00, 0x1F}},
	})
	c.Assert(f.selects, qt.Equals, 1)
	c.Assert(d.DrawBitmap(171, 0, img), qt.Equals, ErrOutOfBounds)
}

func TestSleep(t *testing.T) {
	c := qt.New(t)
	d, f := configured(c, drivers.Rotation0)
	f.bl = nil
	c.Assert(d.Sleep(true), qt.IsNil)
	c.Assert(f.bl, qt.DeepEquals, []bool{false})
	c.Assert(d.Sleep(false), qt.IsNil)
	c.Assert(f.bl, qt.DeepEquals, []bool{false, true})
	// 120 ms after SLPIN and SLPOUT (9.2.11, p. 111 and 112, 9.2.12, p. 113 and 114).
	c.Assert(f.frames, qt.DeepEquals, []frame{
		{Cmd: 0x10, Wait: 120 * time.Millisecond},
		{Cmd: 0x11, Wait: 120 * time.Millisecond},
	})
}

func TestErrorPaths(t *testing.T) {
	c := qt.New(t)
	img := pixel.NewImage[pixel.RGB565BE](2, 2)
	calls := []func(*Device) error{
		func(d *Device) error { return d.Sleep(true) },
		func(d *Device) error { return d.Sleep(false) },
		func(d *Device) error { return d.SetRotation(drivers.Rotation90) },
		func(d *Device) error { return d.InvertColors(true) },
		func(d *Device) error { return d.DrawBitmap(0, 0, img) },
		func(d *Device) error { return d.FillScreen(color.RGBA{}) },
	}
	for i, call := range calls {
		d, f := configured(c, drivers.Rotation0)
		f.failAt = 1
		c.Assert(call(d), qt.Equals, errBus, qt.Commentf("call %d", i))
		c.Assert(f.csLow, qt.IsFalse)
	}
	d, f := configured(c, drivers.Rotation0)
	f.failAt = 1
	c.Assert(d.SetRotation(drivers.Rotation90), qt.Equals, errBus)
	c.Assert(d.Rotation(), qt.Equals, drivers.Rotation(drivers.Rotation0))
}

// memLine returns the frame memory line a write to display row r lands on,
// from the RASET the driver sends and MY (datasheet 8.2, p. 64).
func memLine(c *qt.C, d *Device, f *fakeBus, r int16) int {
	f.frames = nil
	c.Assert(d.FillRectangle(0, r, 1, 1, color.RGBA{}), qt.IsNil)
	page := int(f.frames[1].Data[0])<<8 | int(f.frames[1].Data[1])
	if d.rotation == drivers.Rotation180 {
		return 319 - page
	}
	return page
}

// shown returns the frame memory line on physical line k for the last
// VSCRDEF and VSCRSAD, as described in datasheet 9.2.23 and 9.2.27.
func shown(tfa, vsa, vsp, k int) int {
	if k < tfa || k >= tfa+vsa {
		return k
	}
	return tfa + (vsp-tfa+k-tfa)%vsa
}

func be16(b []byte) int { return int(b[0])<<8 | int(b[1]) }

func TestScroll(t *testing.T) {
	c := qt.New(t)
	panels := []Config{{}, {Width: 170, Height: 300, ColumnOffset: 10, RowOffset: 4}}
	for _, p := range panels {
		for _, r := range []drivers.Rotation{drivers.Rotation0, drivers.Rotation180} {
			for _, area := range [][2]int16{{0, 0}, {10, 20}} {
				d, f := newDevice(c)
				p.Rotation = r
				c.Assert(d.Configure(p), qt.IsNil)
				rows := map[int]int16{} // frame memory line to display row
				lines := make([]int, d.height)
				for y := int16(0); y < d.height; y++ {
					lines[y] = memLine(c, d, f, y)
					rows[lines[y]] = y
				}
				f.frames = nil
				c.Assert(d.SetScrollArea(area[0], area[1]), qt.IsNil)
				c.Assert(f.frames[0].Cmd, qt.Equals, byte(0x33)) // VSCRDEF
				def := f.frames[0].Data
				tfa, vsa, bfa := be16(def[0:]), be16(def[2:]), be16(def[4:])
				// 9.2.23, p. 129.
				c.Assert(tfa+vsa+bfa, qt.Equals, 320)
				top, h := area[0], d.height-area[0]-area[1]
				for _, line := range []int16{top, top + 1, top + h/2, top + h - 1} {
					f.frames = nil
					d.SetScroll(line)
					c.Assert(d.Display(), qt.IsNil)
					c.Assert(f.frames[0].Cmd, qt.Equals, byte(0x37)) // VSCRSADD
					vsp := be16(f.frames[0].Data)
					for y := int16(0); y < d.height; y++ {
						want := y
						if y >= top && y < top+h {
							want = top + (line-top+y-top)%h
						}
						got := rows[shown(tfa, vsa, vsp, lines[y])]
						c.Assert(got, qt.Equals, want, qt.Commentf("panel %+v line %d row %d", p, line, y))
					}
				}
			}
		}
	}
}

func TestScrollErrors(t *testing.T) {
	c := qt.New(t)
	d, f := configured(c, drivers.Rotation90)
	c.Assert(d.SetScrollArea(0, 0), qt.Equals, ErrUnsupportedRotation)
	d.SetScroll(1)
	c.Assert(d.Display(), qt.Equals, ErrUnsupportedRotation)
	c.Assert(f.frames, qt.HasLen, 0)

	d, f = configured(c, drivers.Rotation0)
	c.Assert(d.SetScrollArea(160, 160), qt.Equals, ErrOutOfBounds)
	c.Assert(d.SetScrollArea(-1, 0), qt.Equals, ErrOutOfBounds)
	c.Assert(d.SetScrollArea(32767, 1), qt.Equals, ErrOutOfBounds)
	c.Assert(d.SetScrollArea(200, 32700), qt.Equals, ErrOutOfBounds)
	c.Assert(d.SetScrollArea(10, 10), qt.IsNil)
	d.SetScroll(9)
	c.Assert(d.Display(), qt.Equals, ErrOutOfBounds)
	d.SetScroll(310)
	c.Assert(d.Display(), qt.Equals, ErrOutOfBounds)
	f.frames = nil
	c.Assert(d.StopScroll(), qt.IsNil)
	c.Assert(f.frames, qt.DeepEquals, []frame{{Cmd: 0x13}})

	// After StopScroll the next SetScroll defines the kept area again.
	f.frames = nil
	d.SetScroll(15)
	c.Assert(d.Display(), qt.IsNil)
	c.Assert(f.frames[0], qt.DeepEquals, frame{Cmd: 0x33, Data: []byte{0, 10, 1, 44, 0, 10}})

	// A new rotation ends scrolling and drops the area.
	f.frames = nil
	c.Assert(d.SetRotation(drivers.Rotation180), qt.IsNil)
	c.Assert(f.frames[0], qt.DeepEquals, frame{Cmd: 0x13})
	f.frames = nil
	d.SetScroll(5)
	c.Assert(d.Display(), qt.IsNil)
	c.Assert(f.frames[0], qt.DeepEquals, frame{Cmd: 0x33, Data: []byte{0, 0, 1, 64, 0, 0}})
	f.frames = nil
	c.Assert(d.SetRotation(drivers.Rotation0), qt.IsNil)
	c.Assert(d.SetRotation(drivers.Rotation90), qt.IsNil)
	c.Assert(f.frames[0].Cmd, qt.Equals, byte(0x13))
	c.Assert(f.frames[1:], qt.Not(qt.Any(qt.DeepEquals)), frame{Cmd: 0x13})
}

func TestRGB565(t *testing.T) {
	c := qt.New(t)
	c.Assert(rgb565(color.RGBA{R: 0xFF}), qt.Equals, uint16(0xF800))
	c.Assert(rgb565(color.RGBA{G: 0xFF}), qt.Equals, uint16(0x07E0))
	c.Assert(rgb565(color.RGBA{B: 0xFF}), qt.Equals, uint16(0x001F))
}
