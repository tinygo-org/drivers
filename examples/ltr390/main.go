package main

import (
	"machine"
	"time"

	"tinygo.org/x/drivers/ltr390"
)

func main() {
	time.Sleep(2 * time.Second)

	machine.I2C0.Configure(machine.I2CConfig{})
	sensor := ltr390.New(machine.I2C0)

	for !sensor.Connected() {
		println("LTR390 not found")
		time.Sleep(time.Second)
	}

	if err := sensor.Configure(ltr390.Config{}); err != nil {
		println("configure error:", err.Error())
	}

	for {
		if lux, err := sensor.ReadIlluminance(); err != nil {
			println("illuminance error:", err.Error())
		} else {
			printThousandths("Illuminance: ", lux, " lx")
		}
		if uvi, err := sensor.ReadUVIndex(); err != nil {
			println("uv index error:", err.Error())
		} else {
			printThousandths("UV index:    ", uvi, "")
		}
		time.Sleep(time.Second)
	}
}

// printThousandths prints a line with v/1000 using three decimals.
func printThousandths(label string, v uint32, unit string) {
	pad := ""
	if v%1000 < 10 {
		pad = "00"
	} else if v%1000 < 100 {
		pad = "0"
	}
	print(label, v/1000, ".", pad, v%1000, unit)
	println()
}
