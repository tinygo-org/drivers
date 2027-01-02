// Package jd9853 implements a driver for the JD9853 TFT LCD controller over
// 4-line SPI, as used on the Waveshare ESP32-S3-Touch-LCD-1.47.
//
// Datasheet: https://files.waveshare.com/wiki/common/Jd9853_datasheet.pdf
package jd9853 // import "tinygo.org/x/drivers/jd9853"

import (
	"errors"
	"image/color"
	"time"

	"tinygo.org/x/drivers"
	"tinygo.org/x/drivers/internal/pin"
	"tinygo.org/x/drivers/pixel"
)

var (
	ErrOutOfBounds         = errors.New("jd9853: out of bounds")
	ErrUnsupportedRotation = errors.New("jd9853: unsupported rotation")
	ErrPanelSize           = errors.New("jd9853: panel does not fit the frame memory")
)

// sleep is time.Sleep, tests replace it to check the waits.
var sleep = time.Sleep

// Device is a JD9853 display on an SPI bus.
type Device struct {
	bus      drivers.SPI
	dc       pin.Output
	cs       pin.Output // nil if chip select is handled by the bus or tied low
	reset    pin.Output // nil if not connected
	bl       pin.Output // nil if not connected
	panel    Config
	rotation drivers.Rotation
	width    int16
	height   int16
	colOffs  int16
	rowOffs  int16
	err      error // first SetPixel or SetScroll error, returned by Display
	// Scroll area in display lines, valid if scrollSet.
	scrollTop    int16
	scrollBottom int16
	scrollSet    bool
	cmdBuf       [6]byte
	fillBuf      [fillChunkPixels * 2]byte
}

// Config is the panel configuration.
type Config struct {
	// Width and Height are the visible panel size in portrait orientation.
	// If both are 0, the 172x320 panel of the Waveshare ESP32-S3-Touch-LCD-1.47
	// at column 34 is used and the offsets are ignored.
	Width  int16
	Height int16
	// ColumnOffset and RowOffset are where the visible area starts in the
	// 240x320 frame memory.
	ColumnOffset int16
	RowOffset    int16
	Rotation     drivers.Rotation
	// InvertColors sends INVON instead of INVOFF.
	InvertColors bool
}

// New returns a Device. The bus and all pins must already be configured, the
// pins as outputs. cs, reset and bl may be nil.
func New(bus drivers.SPI, reset, dc, cs, bl pin.Output) *Device {
	return &Device{bus: bus, dc: dc, cs: cs, reset: reset, bl: bl}
}

// Configure resets the panel, sends the init sequence and turns on the
// backlight.
func (d *Device) Configure(cfg Config) error {
	d.err = nil
	cfg = withDefaults(cfg)
	if !fits(cfg.Width, cfg.ColumnOffset, ramWidth) || !fits(cfg.Height, cfg.RowOffset, ramHeight) {
		return ErrPanelSize
	}
	d.panel = cfg
	d.selectChip(false)
	if err := d.hardReset(); err != nil {
		return err
	}
	for _, c := range initSequence {
		if err := d.sendCommand(c.cmd, c.data); err != nil {
			return err
		}
		sleep(time.Duration(c.delayMs) * time.Millisecond)
	}
	if err := d.InvertColors(cfg.InvertColors); err != nil {
		return err
	}
	if err := d.SetRotation(cfg.Rotation); err != nil {
		return err
	}
	d.EnableBacklight(true)
	return nil
}

func withDefaults(cfg Config) Config {
	if cfg.Width == 0 && cfg.Height == 0 {
		cfg.Width, cfg.Height = defaultWidth, defaultHeight
		cfg.ColumnOffset, cfg.RowOffset = defaultColumnOffset, 0
	}
	return cfg
}

// fits reports whether size pixels starting at offset fit into ram.
func fits(size, offset int16, ram int) bool {
	return size > 0 && offset >= 0 && int(size)+int(offset) <= ram
}

// hardReset pulses the reset pin, or sends SWRESET without one. SWRESET is
// only allowed in sleep mode, so SLPIN goes first (datasheet 9.2.2, p. 94).
func (d *Device) hardReset() error {
	if d.reset == nil {
		if err := d.sendCommand(cmdSLPIN, nil); err != nil {
			return err
		}
		sleep(sleepWait)
		err := d.sendCommand(cmdSWRESET, nil)
		sleep(resetWait)
		return err
	}
	d.reset.Set(false)
	sleep(resetLow)
	d.reset.Set(true)
	sleep(resetWait)
	return nil
}

// sendCommand sends a command and its parameters in one chip select frame.
func (d *Device) sendCommand(cmd byte, data []byte) error {
	d.selectChip(true)
	defer d.selectChip(false)
	return d.writeCommand(cmd, data)
}

// writeCommand sends a command inside an open chip select frame.
func (d *Device) writeCommand(cmd byte, data []byte) error {
	d.dc.Set(false)
	if _, err := d.bus.Transfer(cmd); err != nil {
		return err
	}
	if len(data) == 0 {
		return nil
	}
	d.dc.Set(true)
	return d.bus.Tx(data, nil)
}

func (d *Device) selectChip(on bool) {
	if d.cs != nil {
		d.cs.Set(!on)
	}
}

// SetRotation sets the orientation. Rotation0 is portrait.
func (d *Device) SetRotation(r drivers.Rotation) error {
	madctl, ok := madctlFor(r)
	if !ok {
		return ErrUnsupportedRotation
	}
	if d.scrollSet {
		// The scroll area depends on the rotation, so scrolling ends here.
		if err := d.StopScroll(); err != nil {
			return err
		}
	}
	d.cmdBuf[0] = madctl
	if err := d.sendCommand(cmdMADCTL, d.cmdBuf[:1]); err != nil {
		return err
	}
	d.rotation = r
	d.width, d.height, d.colOffs, d.rowOffs = geometry(d.panel, r)
	d.scrollTop, d.scrollBottom = 0, 0
	return nil
}

func madctlFor(r drivers.Rotation) (byte, bool) {
	switch r {
	case drivers.Rotation0:
		return 0, true
	case drivers.Rotation90:
		return madctlMV | madctlMX, true
	case drivers.Rotation180:
		return madctlMX | madctlMY, true
	case drivers.Rotation270:
		return madctlMV | madctlMY, true
	}
	return 0, false
}

// geometry returns size and CASET/RASET offsets for a rotation. MX mirrors the
// 240 axis, MY the 320 axis, MV makes CASET address the 320 axis (8.2, p. 64).
func geometry(p Config, r drivers.Rotation) (w, h, colOffs, rowOffs int16) {
	mirCol := ramWidth - p.Width - p.ColumnOffset
	mirRow := ramHeight - p.Height - p.RowOffset
	switch r {
	case drivers.Rotation90:
		return p.Height, p.Width, p.RowOffset, mirCol
	case drivers.Rotation180:
		return p.Width, p.Height, mirCol, mirRow
	case drivers.Rotation270:
		return p.Height, p.Width, mirRow, p.ColumnOffset
	}
	return p.Width, p.Height, p.ColumnOffset, p.RowOffset
}

// Rotation returns the current rotation.
func (d *Device) Rotation() drivers.Rotation { return d.rotation }

// Size returns the current size of the display.
func (d *Device) Size() (w, h int16) { return d.width, d.height }

// EnableBacklight switches the backlight pin, if there is one.
func (d *Device) EnableBacklight(on bool) {
	if d.bl != nil {
		d.bl.Set(on)
	}
}

// Sleep puts the panel into sleep mode with the backlight off, or wakes it.
// The frame memory is kept. Each call takes 120 ms.
func (d *Device) Sleep(on bool) error {
	if on {
		d.EnableBacklight(false)
	}
	cmd := byte(cmdSLPOUT)
	if on {
		cmd = cmdSLPIN
	}
	if err := d.sendCommand(cmd, nil); err != nil {
		return err
	}
	sleep(sleepWait)
	if !on {
		d.EnableBacklight(true)
	}
	return nil
}

// InvertColors switches display inversion.
func (d *Device) InvertColors(invert bool) error {
	if invert {
		return d.sendCommand(cmdINVON, nil)
	}
	return d.sendCommand(cmdINVOFF, nil)
}

// Display returns and clears the first error of SetPixel or SetScroll. The
// driver has no buffer, everything is drawn directly.
func (d *Device) Display() error {
	err := d.err
	d.err = nil
	return err
}

// SetPixel draws one pixel. Pixels outside the display are ignored. A bus
// error is kept for Display.
func (d *Device) SetPixel(x, y int16, c color.RGBA) {
	if x < 0 || y < 0 || x >= d.width || y >= d.height {
		return
	}
	if err := d.FillRectangle(x, y, 1, 1, c); err != nil && d.err == nil {
		d.err = err
	}
}

// FillScreen fills the whole display with one color.
func (d *Device) FillScreen(c color.RGBA) error {
	return d.FillRectangle(0, 0, d.width, d.height, c)
}

// FillRectangle fills a rectangle with one color.
func (d *Device) FillRectangle(x, y, w, h int16, c color.RGBA) error {
	if !d.inBounds(x, y, w, h) {
		return ErrOutOfBounds
	}
	d.selectChip(true)
	defer d.selectChip(false)
	if err := d.setWindow(x, y, w, h); err != nil {
		return err
	}
	return d.writeRepeated(rgb565(c), int(w)*int(h))
}

// DrawBitmap copies an image to the display at the given position.
func (d *Device) DrawBitmap(x, y int16, img pixel.Image[pixel.RGB565BE]) error {
	w, h := img.Size()
	if !d.inBounds(x, y, int16(w), int16(h)) {
		return ErrOutOfBounds
	}
	d.selectChip(true)
	defer d.selectChip(false)
	if err := d.setWindow(x, y, int16(w), int16(h)); err != nil {
		return err
	}
	d.dc.Set(true)
	return d.bus.Tx(img.RawBuffer(), nil)
}

// inBounds compares as w > width-x, since x+w could overflow int16.
func (d *Device) inBounds(x, y, w, h int16) bool {
	return x >= 0 && y >= 0 && w > 0 && h > 0 && w <= d.width-x && h <= d.height-y
}

// setWindow sets the RAM window and starts a memory write. The caller holds
// chip select, so the pixel data follows RAMWR in the same frame.
func (d *Device) setWindow(x, y, w, h int16) error {
	x0, y0 := x+d.colOffs, y+d.rowOffs
	if err := d.writeCommand(cmdCASET, d.span(x0, x0+w-1)); err != nil {
		return err
	}
	if err := d.writeCommand(cmdPASET, d.span(y0, y0+h-1)); err != nil {
		return err
	}
	return d.writeCommand(cmdRAMWR, nil)
}

// span encodes a start and end address, big endian.
func (d *Device) span(start, end int16) []byte {
	d.cmdBuf = [6]byte{byte(start >> 8), byte(start), byte(end >> 8), byte(end)}
	return d.cmdBuf[:4]
}

// SetScrollArea sets the fixed lines at the top and bottom, the rest scrolls.
// Vertical scrolling (SCR_SEL 0, datasheet 9.2.23) needs MV off, so Rotation0/180 only.
func (d *Device) SetScrollArea(top, bottom int16) error {
	if d.rotation != drivers.Rotation0 && d.rotation != drivers.Rotation180 {
		return ErrUnsupportedRotation
	}
	if top < 0 || bottom < 0 || bottom >= d.height-top {
		return ErrOutOfBounds
	}
	tfa, vsa, bfa := d.scrollFrame(top, bottom)
	d.cmdBuf = [6]byte{byte(tfa >> 8), byte(tfa), byte(vsa >> 8), byte(vsa), byte(bfa >> 8), byte(bfa)}
	if err := d.sendCommand(cmdVSCRDEF, d.cmdBuf[:6]); err != nil {
		return err
	}
	d.scrollTop, d.scrollBottom, d.scrollSet = top, bottom, true
	return nil
}

// scrollFrame returns the fixed and scrolling areas in frame memory lines.
// In Rotation180 the display top is the bottom of the frame memory.
func (d *Device) scrollFrame(top, bottom int16) (tfa, vsa, bfa int16) {
	start := d.panel.RowOffset
	end := ramHeight - d.panel.RowOffset - d.panel.Height
	if d.rotation == drivers.Rotation180 {
		top, bottom = bottom, top
	}
	return start + top, d.height - top - bottom, end + bottom
}

// SetScroll shows display line as the first line of the scroll area. Errors
// are kept for Display, so it matches the tinyterm Displayer interface.
func (d *Device) SetScroll(line int16) {
	if err := d.setScroll(line); err != nil && d.err == nil {
		d.err = err
	}
}

func (d *Device) setScroll(line int16) error {
	if !d.scrollSet {
		if err := d.SetScrollArea(d.scrollTop, d.scrollBottom); err != nil {
			return err
		}
	}
	top, bottom := d.scrollTop, d.scrollBottom
	if line < top || line >= d.height-bottom {
		return ErrOutOfBounds
	}
	tfa, vsa, _ := d.scrollFrame(top, bottom)
	vsp := tfa + line - top
	if d.rotation == drivers.Rotation180 {
		// The frame memory runs upwards, so the start moves the other way.
		vsp = tfa + (top-line+vsa)%vsa
	}
	d.cmdBuf = [6]byte{byte(vsp >> 8), byte(vsp)}
	return d.sendCommand(cmdVSCRSADD, d.cmdBuf[:2])
}

// StopScroll ends scrolling (NORON, datasheet 9.2.14, p. 116). The area is
// kept for the next SetScroll.
func (d *Device) StopScroll() error {
	d.scrollSet = false
	return d.sendCommand(cmdNORON, nil)
}

// writeRepeated sends n pixels of one RGB565 color after RAMWR.
func (d *Device) writeRepeated(c uint16, n int) error {
	chunk := min(n, fillChunkPixels)
	for i := 0; i < chunk; i++ {
		d.fillBuf[2*i] = byte(c >> 8)
		d.fillBuf[2*i+1] = byte(c)
	}
	d.dc.Set(true)
	for n > 0 {
		k := min(n, chunk)
		if err := d.bus.Tx(d.fillBuf[:2*k], nil); err != nil {
			return err
		}
		n -= k
	}
	return nil
}

// rgb565 converts a color to RGB565, sent high byte first (datasheet
// 7.1.8.2.1, p. 41).
func rgb565(c color.RGBA) uint16 {
	return uint16(c.R&0xF8)<<8 | uint16(c.G&0xFC)<<3 | uint16(c.B)>>3
}
