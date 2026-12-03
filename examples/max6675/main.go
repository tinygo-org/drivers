package main

import (
	"machine"
	"time"

	"tinygo.org/x/drivers/max6675"
)

// example for reading temperature from a thermocouple
func main() {
	// Pins are for an Adafruit Feather nRF52840 Express
	machine.D5.Configure(machine.PinConfig{Mode: machine.PinOutput})
	machine.D5.High()

	machine.SPI0.Configure(machine.SPIConfig{
		Frequency: 1_000_000,
		SCK:       machine.SPI0_SCK_PIN,
		SDI:       machine.SPI0_SDI_PIN,
	})

	thermocouple := max6675.NewDevice(machine.SPI0, machine.D5)

	for {
		temp, err := thermocouple.Read()
		if err != nil {
			println(err)
			return
		}
		c := int32(temp * 100)
		printHundredths("", c, " C : ")
		printHundredths("", c*9/5+3200, " F")
		println()
		time.Sleep(time.Second)
	}
}

// printHundredths prints label, v/100 with two decimals and unit, without ending the line.
func printHundredths(label string, v int32, unit string) {
	sign := ""
	if v < 0 {
		sign = "-"
		v = -v
	}
	pad := ""
	if v%100 < 10 {
		pad = "0"
	}
	print(label, sign, v/100, ".", pad, v%100, unit)
}
