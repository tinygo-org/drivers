package main

import (
	"machine"
	"time"

	"tinygo.org/x/drivers/sht3x"
)

func main() {
	machine.I2C0.Configure(machine.I2CConfig{})
	sensor := sht3x.New(machine.I2C0)

	for {
		temp, humidity, _ := sensor.ReadTemperatureHumidity()
		printHundredths("Temperature: ", temp/10, " °C")
		printHundredths("Humidity: ", int32(humidity), " %")
		time.Sleep(2 * time.Second)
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
