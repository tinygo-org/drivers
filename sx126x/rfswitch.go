package sx126x

import (
	"tinygo.org/x/drivers/internal/legacy"
	"tinygo.org/x/drivers/internal/pin"
)

// RFSwitch sets the board RF switch for RFSWITCH_RX, RFSWITCH_TX_LP or RFSWITCH_TX_HP.
type RFSwitch func(mode int) error

// NewRFSwitchNucleoWL55JC returns the RF switch for the Nucleo WL55JC1 board.
// The pins are FE_CTRL1 (PC4), FE_CTRL2 (PC5) and FE_CTRL3 (PC3).
func NewRFSwitchNucleoWL55JC(ctrl1, ctrl2, ctrl3 pin.Output) RFSwitch {
	return newRFSwitch3(ctrl1, ctrl2, ctrl3)
}

// NewRFSwitchGNSE returns the RF switch for the Generic Node Sensor Edition board.
// The pins are PA0, PA1 and PB8.
func NewRFSwitchGNSE(pa0, pa1, pb8 pin.Output) RFSwitch {
	return newRFSwitch3(pa0, pa1, pb8)
}

// NewRFSwitchLoRaE5 returns the RF switch for the LoRa-E5 module.
// The pins are PA4 and PB5. The module only transmits through RFO_HP.
func NewRFSwitchLoRaE5(pa4, pb5 pin.Output) RFSwitch {
	legacy.ConfigurePinOut(pa4)
	legacy.ConfigurePinOut(pb5)
	return func(mode int) error {
		switch mode {
		case RFSWITCH_RX:
			pa4.Set(true)
			pb5.Set(false)
		case RFSWITCH_TX_LP:
			return errLowPowerTxNotSupported
		case RFSWITCH_TX_HP:
			pa4.Set(false)
			pb5.Set(true)
		}
		return nil
	}
}

func newRFSwitch3(p1, p2, p3 pin.Output) RFSwitch {
	legacy.ConfigurePinOut(p1)
	legacy.ConfigurePinOut(p2)
	legacy.ConfigurePinOut(p3)
	return func(mode int) error {
		switch mode {
		case RFSWITCH_TX_HP:
			p1.Set(false)
			p2.Set(true)
			p3.Set(true)
		case RFSWITCH_TX_LP:
			p1.Set(true)
			p2.Set(true)
			p3.Set(true)
		case RFSWITCH_RX:
			p1.Set(true)
			p2.Set(false)
			p3.Set(true)
		}
		return nil
	}
}
