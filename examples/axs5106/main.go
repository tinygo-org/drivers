// This example uses the pins of the Waveshare ESP32-S3-Touch-LCD-1.47.
package main

import (
	"machine"
	"time"

	"tinygo.org/x/drivers/axs5106"
)

const (
	sda = machine.GPIO42
	scl = machine.GPIO41
	// RST 47 and INT 48 as in the Waveshare Arduino demo, the ESP-IDF demo swaps them.
	rst    = machine.GPIO47
	intPin = machine.GPIO48
)

func main() {
	rst.Configure(machine.PinConfig{Mode: machine.PinOutput})
	intPin.Configure(machine.PinConfig{Mode: machine.PinInputPullup})
	machine.I2C0.Configure(machine.I2CConfig{
		Frequency: axs5106.MaxBaudrate,
		SDA:       sda,
		SCL:       scl,
	})

	touch := axs5106.New(machine.I2C0, rst)
	if err := touch.Configure(axs5106.Config{}); err != nil {
		for {
			println("Error configuring touch:", err.Error())
			time.Sleep(time.Second)
		}
	}
	err := touch.UseInterrupt(func(callback func()) error {
		return intPin.SetInterrupt(machine.PinFalling, func(machine.Pin) { callback() })
	})
	if err != nil {
		println("Error setting interrupt:", err.Error())
	}

	for {
		x, y, touched, err := touch.Read()
		switch {
		case err != nil:
			println("Error reading touch:", err.Error())
		case touched:
			println("touch at", x, y)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
