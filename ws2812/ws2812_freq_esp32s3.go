//go:build esp32s3

package ws2812

import "machine"

// cpuFrequency returns the current clock, because SetCPUFrequency can change it.
func cpuFrequency() uint32 {
	f, _ := machine.GetCPUFrequency()
	return f
}
