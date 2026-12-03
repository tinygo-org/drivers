package main

import (
	"machine"
	"time"

	"tinygo.org/x/drivers/adt7410"
	"tinygo.org/x/drivers/i2csoft"
)

func main() {
	i2c := i2csoft.New(machine.SCL_PIN, machine.SDA_PIN)
	i2c.Configure(i2csoft.I2CConfig{
		Frequency: 400e3,
	})

	sensor := adt7410.New(i2c)
	sensor.Configure()

	for {
		temp := sensor.ReadTempF()
		printHundredths("temperature: ", int32(temp*100), " °F")
		time.Sleep(time.Second)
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
