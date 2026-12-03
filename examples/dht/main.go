package main

import (
	"machine"
	"time"

	"tinygo.org/x/drivers/dht"
)

func main() {
	pin := machine.D6
	dhtSensor := dht.New(pin, dht.DHT11)
	for {
		temp, hum, err := dhtSensor.Measurements()
		if err == nil {
			printTenths("Temperature: ", int32(temp), "°C, ")
			printTenths("Humidity: ", int32(hum), "%")
			println()
		} else {
			println("Could not take measurements from the sensor:", err.Error())
		}
		// Measurements cannot be updated only 2 seconds. More frequent calls will return the same value
		time.Sleep(time.Second * 2)
	}
}

// printTenths prints label, v/10 with one decimal and unit, without ending the line.
func printTenths(label string, v int32, unit string) {
	sign := ""
	if v < 0 {
		sign = "-"
		v = -v
	}
	print(label, sign, v/10, ".", v%10, unit)
}
