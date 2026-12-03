// Connects to an LSM6DSOX I2C a 6 axis Inertial Measurement Unit (IMU)
package main

import (
	"machine"
	"time"

	"tinygo.org/x/drivers/lsm6dsox"
)

const (
	PLOTTER           = true
	SHOW_ACCELERATION = false
	SHOW_ROTATION     = true
	SHOW_TEMPERATURE  = false

	// calibration is naive, good enough for a demo: do not shake a second after flashing
	GYRO_CALIBRATION = true
)

var cal = [...]int32{0, 0, 0}

func main() {

	machine.I2C0.Configure(machine.I2CConfig{})

	device := lsm6dsox.New(machine.I2C0)
	err := device.Configure(lsm6dsox.Configuration{
		AccelRange:      lsm6dsox.ACCEL_2G,
		AccelSampleRate: lsm6dsox.ACCEL_SR_104,
		GyroRange:       lsm6dsox.GYRO_250DPS,
		GyroSampleRate:  lsm6dsox.GYRO_SR_104,
	})
	if err != nil {
		for {
			println("Failed to configure", err.Error())
			time.Sleep(time.Second)
		}
	}

	for {

		if !device.Connected() {
			println("LSM6DSOX not connected")
			time.Sleep(time.Second)
			continue
		}

		// heuristic: after successful calibration the value can't be 0
		if GYRO_CALIBRATION && cal[0] == 0 {
			calibrateGyro(device)
		}

		ax, ay, az, _ := device.ReadAcceleration()
		gx, gy, gz, _ := device.ReadRotation()
		t, _ := device.ReadTemperature()

		if PLOTTER {
			printPlotter(ax, ay, az, gx, gy, gz, t)
			time.Sleep(time.Millisecond * 100)
		} else {
			printMonitor(ax, ay, az, gx, gy, gz, t)
			time.Sleep(time.Millisecond * 1000)
		}

	}

}

func calibrateGyro(device *lsm6dsox.Device) {
	for i := 0; i < 100; i++ {
		gx, gy, gz, _ := device.ReadRotation()
		cal[0] += gx / 100
		cal[1] += gy / 100
		cal[2] += gz / 100
		time.Sleep(time.Millisecond * 10)
	}
}

// Arduino IDE's Serial Plotter
func printPlotter(ax, ay, az, gx, gy, gz, t int32) {
	if SHOW_ACCELERATION {
		printThousandths("AX:", axis(ax, 0), ", ")
		printThousandths("AY:", axis(ay, 0), ", ")
		printThousandths("AZ:", axis(az, 0), ",")
	}
	if SHOW_ROTATION {
		printThousandths("GX:", axis(gx, cal[0]), ", ")
		printThousandths("GY:", axis(gy, cal[1]), ", ")
		printThousandths("GZ:", axis(gz, cal[2]), ",")
	}
	if SHOW_TEMPERATURE {
		printThousandths("T:", t, "")
	}
	println()
}

// Any Serial Monitor
func printMonitor(ax, ay, az, gx, gy, gz, t int32) {
	if SHOW_ACCELERATION {
		printThousandths("Acceleration: ", axis(ax, 0), ", ")
		printThousandths("", axis(ay, 0), ", ")
		printThousandths("", axis(az, 0), "")
		println()
	}
	if SHOW_ROTATION {
		printThousandths("Rotation: ", axis(gx, cal[0]), ", ")
		printThousandths("", axis(gy, cal[1]), ", ")
		printThousandths("", axis(gz, cal[2]), "")
		println()
	}
	if SHOW_TEMPERATURE {
		printThousandths("Temperature C: ", t, "")
		println()
	}
	println()
}

// axis converts a raw micro unit value to milli units.
func axis(raw, cal int32) int32 {
	return (raw - cal) / 1000
}

// printThousandths prints label, v/1000 with three decimals and unit, without ending the line.
func printThousandths(label string, v int32, unit string) {
	sign := ""
	if v < 0 {
		sign = "-"
		v = -v
	}
	pad := ""
	if v%1000 < 10 {
		pad = "00"
	} else if v%1000 < 100 {
		pad = "0"
	}
	print(label, sign, v/1000, ".", pad, v%1000, unit)
}
