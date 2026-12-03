package main

import (
	"machine"
	"time"

	"tinygo.org/x/drivers/adt7410"
)

var (
	i2c    = machine.I2C0
	sensor = adt7410.New(i2c)
)

func main() {

	i2c.Configure(machine.I2CConfig{Frequency: machine.TWI_FREQ_400KHZ})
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
