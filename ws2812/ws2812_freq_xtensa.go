//go:build xtensa && !esp32s3

package ws2812

import "machine"

func cpuFrequency() uint32 {
	return machine.CPUFrequency()
}
