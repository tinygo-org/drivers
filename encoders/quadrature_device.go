package encoders

import (
	"sync/atomic"

	"tinygo.org/x/drivers/internal/pin"
)

var (
	states = []int8{0, -1, 1, 0, 1, 0, 0, -1, -1, 0, 0, 1, 0, 1, -1, 0}
)

type QuadratureDevice struct {
	cfg QuadratureConfig

	pinA, pinB       pin.Input
	setIntA, setIntB pin.InterruptFunc

	oldAB int
	value atomic.Uint32
}

type QuadratureConfig struct {
	Precision int
}

type quadratureImpl interface {
	configure(cfg QuadratureConfig) error
	readValue() int
	writeValue(int)
}

func (enc *QuadratureDevice) Configure(cfg QuadratureConfig) error {
	if cfg.Precision < 1 {
		cfg.Precision = 4
	}
	enc.cfg = cfg

	enc.setIntA(enc.interrupt)
	enc.setIntB(enc.interrupt)

	return nil
}

// Position returns the stored int value for the encoder
func (enc *QuadratureDevice) Position() int {
	return enc.readValue() / enc.cfg.Precision
}

// SetPosition overwrites the currently stored value with the specified int value
func (enc *QuadratureDevice) SetPosition(v int) {
	enc.writeValue(v * enc.cfg.Precision)
}

// NewQuadrature returns a rotary encoder device that uses GPIO
// interrupts and a lookup table to keep track of quadrature state changes.
func NewQuadrature(a, b pin.Input, setIntA, setIntB pin.InterruptFunc) *QuadratureDevice {
	return &QuadratureDevice{
		pinA:    a,
		pinB:    b,
		setIntA: setIntA,
		setIntB: setIntB,
	}
}

func (enc *QuadratureDevice) interrupt() {
	aHigh, bHigh := enc.pinA.Get(), enc.pinB.Get()
	enc.oldAB <<= 2
	if aHigh {
		enc.oldAB |= 1 << 1
	}
	if bHigh {
		enc.oldAB |= 1
	}
	enc.writeValue(enc.readValue() + int(states[enc.oldAB&0x0f]))
}

// readValue gets the value using atomic operations and returns it as an int
func (enc *QuadratureDevice) readValue() int {
	return int(enc.value.Load())
}

// writeValue set the value to the specified int using atomic operations
func (enc *QuadratureDevice) writeValue(v int) {
	enc.value.Store(uint32(v))
}
