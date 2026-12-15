package jd9853

import "time"

// Commands, datasheet chapter 9.
const (
	cmdSWRESET  = 0x01
	cmdSLPIN    = 0x10
	cmdSLPOUT   = 0x11
	cmdNORON    = 0x13
	cmdINVOFF   = 0x20
	cmdINVON    = 0x21
	cmdCASET    = 0x2A
	cmdPASET    = 0x2B
	cmdRAMWR    = 0x2C
	cmdVSCRDEF  = 0x33
	cmdMADCTL   = 0x36
	cmdVSCRSADD = 0x37
)

// MADCTL bits, datasheet 9.2.26, p. 136.
const (
	madctlMY = 0x80
	madctlMX = 0x40
	madctlMV = 0x20
)

// Frame memory size, datasheet chapter 3, p. 10.
const (
	ramWidth  = 240
	ramHeight = 320
)

// Default panel, the window CASET 0x22..0xCD and RASET 0..0x13F of the init
// sequence.
const (
	defaultWidth        = 172
	defaultHeight       = 320
	defaultColumnOffset = 34
)

// fillChunkPixels is the pixel count per SPI transfer in FillRectangle. It is
// a design choice between buffer size and transfer count.
const fillChunkPixels = 320

// MaxBaudrate is the highest SPI clock for writing, from the 16 ns write cycle
// (datasheet 10.3.3, p. 160). Reading would need 150 ns, the driver never reads.
const MaxBaudrate = 62_500_000

// Reset timing, datasheet 10.3.6, p. 163. The reset pulse must be longer than
// 10 us, and reset takes up to 120 ms if the panel was awake.
const (
	resetLow  = 20 * time.Microsecond
	resetWait = 120 * time.Millisecond
)

// sleepWait is the wait after SLPIN and SLPOUT before the opposite command,
// datasheet 9.2.11 and 9.2.12, p. 111 and 113.
const sleepWait = 120 * time.Millisecond
