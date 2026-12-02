//go:build !stm32wlx

package sx126x

import (
	"time"

	"tinygo.org/x/drivers/internal/legacy"
	"tinygo.org/x/drivers/internal/pin"
)

// RadioControl for boards that are connected using normal pins.
type RadioControl struct {
	nssPin                     pin.Output
	busyPin                    pin.Input
	dio1Pin                    pin.InterruptFunc
	rxPin, txLowPin, txHighPin pin.Output
}

// NewRadioControl returns a RadioControl using the given pins.
// dio1Pin must call its callback on the rising edge of DIO1.
func NewRadioControl(nssPin pin.Output, busyPin pin.Input, dio1Pin pin.InterruptFunc,
	rxPin, txLowPin, txHighPin pin.Output) *RadioControl {
	return &RadioControl{
		nssPin:    nssPin,
		busyPin:   busyPin,
		dio1Pin:   dio1Pin,
		rxPin:     rxPin,
		txLowPin:  txLowPin,
		txHighPin: txHighPin,
	}
}

// SetNss sets the NSS line aka chip select for SPI.
func (rc *RadioControl) SetNss(state bool) error {
	rc.nssPin.Set(state)
	return nil
}

// WaitWhileBusy wait until the radio is no longer busy
func (rc *RadioControl) WaitWhileBusy() error {
	count := 100
	for count > 0 {
		if !rc.busyPin.Get() {
			return nil
		}
		count--
		time.Sleep(time.Millisecond)
	}
	return errWaitWhileBusyTimeout
}

// Init() configures whatever needed for sx126x radio control
func (rc *RadioControl) Init() error {
	legacy.ConfigurePinOut(rc.nssPin)
	legacy.ConfigurePinInputPulldown(rc.busyPin)
	return nil
}

// SetupInterrupts calls handler on DIO1 interrupts.
func (rc *RadioControl) SetupInterrupts(handler func()) error {
	if rc.dio1Pin == nil {
		return nil
	}
	if err := rc.dio1Pin(handler); err != nil {
		return errRadioNotFound
	}
	return nil
}

func (rc *RadioControl) SetRfSwitchMode(mode int) error {
	switch mode {
	case RFSWITCH_RX:
		rc.rxPin.Set(true)
		rc.txLowPin.Set(false)
		rc.txHighPin.Set(false)
	case RFSWITCH_TX_LP:
		rc.rxPin.Set(false)
		rc.txLowPin.Set(true)
		rc.txHighPin.Set(false)
	case RFSWITCH_TX_HP:
		rc.rxPin.Set(false)
		rc.txLowPin.Set(false)
		rc.txHighPin.Set(true)
	}
	return nil
}
