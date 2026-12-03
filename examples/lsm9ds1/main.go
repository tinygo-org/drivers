// LSM9DS1, 9 axis Inertial Measurement Unit (IMU)
package main

import (
	"machine"
	"time"

	"tinygo.org/x/drivers/lsm9ds1"
)

const (
	PLOTTER             = false
	SHOW_ACCELERATION   = true
	SHOW_ROTATION       = true
	SHOW_MAGNETIC_FIELD = true
	SHOW_TEMPERATURE    = true
)

func main() {

	// I2C configure
	machine.I2C0.Configure(machine.I2CConfig{})

	// LSM9DS1 setup
	device := lsm9ds1.New(machine.I2C0)
	err := device.Configure(lsm9ds1.Configuration{
		AccelRange:      lsm9ds1.ACCEL_2G,
		AccelSampleRate: lsm9ds1.ACCEL_SR_119,
		GyroRange:       lsm9ds1.GYRO_250DPS,
		GyroSampleRate:  lsm9ds1.GYRO_SR_119,
		MagRange:        lsm9ds1.MAG_4G,
		MagSampleRate:   lsm9ds1.MAG_SR_40,
	})
	if err != nil {
		for {
			println("Failed to configure", err.Error())
			time.Sleep(time.Second)
		}
	}

	for {

		if !device.Connected() {
			println("LSM9DS1 not connected")
			time.Sleep(time.Second)
			continue
		}

		ax, ay, az, _ := device.ReadAcceleration()
		gx, gy, gz, _ := device.ReadRotation()
		mx, my, mz, _ := device.ReadMagneticField()
		t, _ := device.ReadTemperature()

		if PLOTTER {
			printPlotter(ax, ay, az, gx, gy, gz, mx, my, mz, t)
			time.Sleep(time.Millisecond * 100)
		} else {
			printMonitor(ax, ay, az, gx, gy, gz, mx, my, mz, t)
			time.Sleep(time.Millisecond * 1000)
		}

	}

}

// Arduino IDE's Serial Plotter
func printPlotter(ax, ay, az, gx, gy, gz, mx, my, mz, t int32) {
	if SHOW_ACCELERATION {
		printThousandths("AX:", axis(ax), ", ")
		printThousandths("AY:", axis(ay), ", ")
		printThousandths("AZ:", axis(az), ",")
	}
	if SHOW_ROTATION {
		printThousandths("GX:", axis(gx), ", ")
		printThousandths("GY:", axis(gy), ", ")
		printThousandths("GZ:", axis(gz), ",")
	}
	if SHOW_MAGNETIC_FIELD {
		print("MX:", mx, ", MY:", my, ", MZ:", mz, ",")
	}
	if SHOW_TEMPERATURE {
		printThousandths("T:", t, "")
	}
	println()
}

// Any Serial Monitor
func printMonitor(ax, ay, az, gx, gy, gz, mx, my, mz, t int32) {
	if SHOW_ACCELERATION {
		printThousandths("Acceleration (g): ", axis(ax), ", ")
		printThousandths("", axis(ay), ", ")
		printThousandths("", axis(az), "")
		println()
	}
	if SHOW_ROTATION {
		printThousandths("Rotation (dps): ", axis(gx), ", ")
		printThousandths("", axis(gy), ", ")
		printThousandths("", axis(gz), "")
		println()
	}
	if SHOW_MAGNETIC_FIELD {
		print("Magnetic field (nT): ", mx, ", ", my, ", ", mz)
		println()
	}
	if SHOW_TEMPERATURE {
		printThousandths("Temperature C: ", t, "")
		println()
	}
	println()
}

// axis converts a raw micro unit value to milli units.
func axis(raw int32) int32 {
	return raw / 1000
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
