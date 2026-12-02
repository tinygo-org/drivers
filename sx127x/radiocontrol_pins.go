package sx127x

import (
	"tinygo.org/x/drivers/internal/legacy"
	"tinygo.org/x/drivers/internal/pin"
)

// RadioControl for boards that are connected using normal pins.
type RadioControl struct {
	nssPin           pin.Output
	dio0Pin, dio1Pin pin.InterruptFunc
}

// NewRadioControl returns a RadioControl using the given pins.
// dio0Pin and dio1Pin must call their callback on the rising edge of DIO0 and DIO1.
func NewRadioControl(nssPin pin.Output, dio0Pin, dio1Pin pin.InterruptFunc) *RadioControl {
	return &RadioControl{
		nssPin:  nssPin,
		dio0Pin: dio0Pin,
		dio1Pin: dio1Pin,
	}
}

// SetNss sets the NSS line aka chip select for SPI.
func (rc *RadioControl) SetNss(state bool) error {
	rc.nssPin.Set(state)
	return nil
}

// Init() configures whatever needed for sx127x radio control
func (rc *RadioControl) Init() error {
	legacy.ConfigurePinOut(rc.nssPin)
	return nil
}

// SetupInterrupts calls handler on DIO0 and DIO1 interrupts.
func (rc *RadioControl) SetupInterrupts(handler func()) error {
	for _, dio := range [2]pin.InterruptFunc{rc.dio0Pin, rc.dio1Pin} {
		if dio == nil {
			continue
		}
		if err := dio(handler); err != nil {
			return err
		}
	}
	return nil
}
