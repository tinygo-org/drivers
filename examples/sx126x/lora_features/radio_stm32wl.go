//go:build stm32wlx && !gnse && !lorae5

package main

import (
	"machine"

	"tinygo.org/x/drivers/sx126x"
)

var spi = machine.SPI3

func newRadioControl() sx126x.RadioController {
	return sx126x.NewRadioControl(sx126x.NewRFSwitchNucleoWL55JC(machine.PC4, machine.PC5, machine.PC3))
}
