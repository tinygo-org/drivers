package main

import (
	"machine"
	"time"

	"tinygo.org/x/drivers/bmp280"
)

func main() {
	time.Sleep(5 * time.Second)

	machine.I2C0.Configure(machine.I2CConfig{})
	sensor := bmp280.New(machine.I2C0)
	sensor.Configure(bmp280.STANDBY_125MS, bmp280.FILTER_4X, bmp280.SAMPLING_16X, bmp280.SAMPLING_16X, bmp280.MODE_FORCED)

	connected := sensor.Connected()
	if !connected {
		println("\nBMP280 Sensor not detected\n")
		return
	}
	println("\nBMP280 Sensor detected\n")

	println("Calibration:")
	sensor.PrintCali()

	for {
		if t, err := sensor.ReadTemperature(); err != nil {
			println("Error reading temperature")
		} else {
			printHundredths("Temperature: ", t/10, " °C")
		}

		if p, err := sensor.ReadPressure(); err != nil {
			println("Error reading pressure")
		} else {
			printHundredths("Pressure: ", p/1000, " hPa")
		}

		time.Sleep(5 * time.Second)
	}
}

// printHundredths prints a line with v/100 using two decimals.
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
	println()
}
