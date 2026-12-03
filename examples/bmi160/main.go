package main

import (
	"machine"
	"time"

	"tinygo.org/x/drivers/bmi160"
)

func main() {
	time.Sleep(5 * time.Second)

	machine.SPI0.Configure(machine.SPIConfig{})
	sensor := bmi160.NewSPI(machine.A5, machine.SPI0)
	sensor.Configure()

	if !sensor.Connected() {
		println("BMI160 not connected")
		return
	}

	for {
		time.Sleep(time.Second)

		t, err := sensor.ReadTemperature()
		if err != nil {
			println("Error reading temperature", err)
			continue
		}
		printHundredths("Temperature: ", t/10, " °C")
		println()

		accelX, accelY, accelZ, err := sensor.ReadAcceleration()
		if err != nil {
			println("Error reading acceleration", err)
			continue
		}
		printHundredths("Acceleration: ", accelX/10000, "g ")
		printHundredths("", accelY/10000, "g ")
		printHundredths("", accelZ/10000, "g")
		println()

		gyroX, gyroY, gyroZ, err := sensor.ReadRotation()
		if err != nil {
			println("Error reading rotation", err)
			continue
		}
		printHundredths("Rotation: ", gyroX/10000, "°/s ")
		printHundredths("", gyroY/10000, "°/s ")
		printHundredths("", gyroZ/10000, "°/s")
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
