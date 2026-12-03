package main

// Smoke test for the BMA421/BMA425 sensors.
// Warning: this code has _not been tested_. It's only here as a smoke test.

import (
	"machine"
	"time"

	"tinygo.org/x/drivers"
	"tinygo.org/x/drivers/bma42x"
)

func main() {
	time.Sleep(5 * time.Second)

	i2cBus := machine.I2C1
	i2cBus.Configure(machine.I2CConfig{
		Frequency: 400 * machine.KHz,
		SDA:       machine.SDA_PIN,
		SCL:       machine.SCL_PIN,
	})

	sensor := bma42x.NewI2C(i2cBus, bma42x.Address)
	err := sensor.Configure(bma42x.Config{
		Device:   bma42x.DeviceBMA421 | bma42x.DeviceBMA425,
		Features: bma42x.FeatureStepCounting,
	})
	if err != nil {
		println("could not configure BMA421/BMA425:", err)
		return
	}

	if !sensor.Connected() {
		println("BMA42x not connected")
		return
	}

	for {
		time.Sleep(time.Second)

		err := sensor.Update(drivers.Acceleration | drivers.Temperature)
		if err != nil {
			println("Error reading sensor", err)
			continue
		}

		printHundredths("Temperature: ", sensor.Temperature()/10, " °C")
		println()

		accelX, accelY, accelZ := sensor.Acceleration()
		printHundredths("Acceleration: ", accelX/10000, "g ")
		printHundredths("", accelY/10000, "g ")
		printHundredths("", accelZ/10000, "g")
		println()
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
