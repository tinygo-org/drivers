// Package rc522 implements a driver for the NXP MFRC522 13.56 MHz RFID reader.
//
// Datasheet: https://www.nxp.com/docs/en/data-sheet/MFRC522.pdf
package rc522 // import "tinygo.org/x/drivers/rc522"

import (
	"tinygo.org/x/drivers"
	"tinygo.org/x/drivers/internal/pin"
)

// Config holds configuration options for the MFRC522.
// The zero value uses the reset default receiver gain (Gain33dB).
type Config struct {
	Gain Gain
}

// Validate checks whether cfg contains valid settings.
func (cfg Config) Validate() error {
	switch cfg.Gain {
	case 0, Gain18dB, Gain23dB, Gain33dB, Gain38dB, Gain43dB, Gain48dB:
		return nil
	default:
		return ErrInvalidConfig
	}
}

// DefaultConfig returns a Config with default settings.
func DefaultConfig() Config {
	return Config{
		Gain: Gain33dB,
	}
}

// Device wraps an SPI connection to an MFRC522 RFID reader.
type Device struct {
	bus   drivers.SPI
	cs    pin.OutputFunc
	reset pin.OutputFunc

	// SPI buffers live here so they do not escape through the bus interface.
	tx    [1 + fifoSize]byte
	rx    [1 + fifoSize]byte
	regTx [2]byte
	regRx [2]byte
	uid   [10]byte
}

// New creates a new MFRC522 connection. The SPI bus and output pins must
// already be configured. reset may be nil if the RST pin is tied high.
//
// This function only creates the Device object, it does not touch the device.
func New(bus drivers.SPI, cs, reset pin.Output) *Device {
	d := &Device{bus: bus, cs: cs.Set}
	if reset != nil {
		d.reset = reset.Set
	}
	return d
}

func (d *Device) initPins() {
	d.cs.High()
	if d.reset != nil {
		d.reset.High()
	}
}
