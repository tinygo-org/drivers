package main

// Tests random number, instant RSSI, symbol timeout, packet status, stats, CAD
// and Rx duty cycle. Run it while another radio sends a packet every 10 seconds.

import (
	"time"

	"tinygo.org/x/drivers/lora"
	"tinygo.org/x/drivers/sx126x"
)

var (
	radio *sx126x.Device
	rc    sx126x.RadioController
)

func main() {
	time.Sleep(3 * time.Second)
	println("\n# sx126x feature test")

	radio = sx126x.New(spi)
	radio.SetDeviceType(sx126x.DEVICE_TYPE_SX1262)
	rc = newRadioControl()
	if err := radio.SetRadioController(rc); err != nil {
		println("SetRadioController error:", err.Error())
	}
	if !radio.DetectDevice() {
		panic("sx126x not detected")
	}

	radio.LoraConfig(lora.Config{
		Freq:           lora.MHz_868_1,
		Bw:             lora.Bandwidth_125_0,
		Sf:             lora.SpreadingFactor9,
		Cr:             lora.CodingRate4_7,
		HeaderType:     lora.HeaderExplicit,
		Preamble:       12,
		Ldr:            lora.LowDataRateOptimizeOff,
		Iq:             lora.IQStandard,
		Crc:            lora.CRCOn,
		SyncWord:       lora.SyncPrivate,
		LoraTxPowerDBm: 20,
	})

	for {
		testRandom()
		testRssiInst()
		testSymbolTimeout()
		testStats()
		testCad()
		testRxDutyCycle()
		println("device errors:", radio.GetDeviceErrors())
		radio.ClearDeviceErrors()
		println("## done, repeating in 5s")
		time.Sleep(5 * time.Second)
	}
}

func testRandom() {
	println("## RandomU32")
	for i := 0; i < 5; i++ {
		println("  ", radio.RandomU32())
	}
}

func testRssiInst() {
	println("## GetRssiInst")
	radio.Rx(1)
	rc.SetRfSwitchMode(sx126x.RFSWITCH_RX)
	radio.SetDioIrqParams(sx126x.SX126X_IRQ_NONE, sx126x.SX126X_IRQ_NONE, sx126x.SX126X_IRQ_NONE, sx126x.SX126X_IRQ_NONE)
	radio.SetRx(sx126x.SX126X_RX_TIMEOUT_INF)
	time.Sleep(20 * time.Millisecond)
	for i := 0; i < 5; i++ {
		println("   rssi dBm:", radio.GetRssiInst())
		time.Sleep(100 * time.Millisecond)
	}
	radio.SetStandby()
}

func testSymbolTimeout() {
	println("## SetLoraSymbNumTimeout")
	for _, n := range []uint8{16, 0} {
		radio.SetLoraSymbNumTimeout(n)
		start := time.Now()
		buf, err := radio.Rx(3000)
		println("   symbols:", n, "elapsed ms:", time.Since(start).Milliseconds(), "len:", len(buf), "err:", errStr(err))
	}
	radio.SetLoraSymbNumTimeout(0)
}

func testStats() {
	println("## ResetStats, GetPacketStatus, GetLoraStats for 25s")
	radio.ResetStats()
	start := time.Now()
	n := 0
	for time.Since(start) < 25*time.Second {
		buf, err := radio.Rx(1000)
		if err != nil {
			println("   rx error:", err.Error())
		} else if buf != nil {
			n++
			rssi, snr, sig := radio.GetPacketStatus()
			println("   rx:", string(buf), "rssi:", rssi, "snr:", snr, "signal rssi:", sig)
		}
	}
	rx, crc, hdr := radio.GetLoraStats()
	println("   packets seen:", n, "stats received:", rx, "crc errors:", crc, "header errors:", hdr)
}

func testCad() {
	println("## Cad for 25s")
	start := time.Now()
	runs, hits := 0, 0
	for time.Since(start) < 25*time.Second {
		ok, err := radio.Cad()
		if err != nil {
			println("   cad error:", err.Error())
			continue
		}
		runs++
		if ok {
			hits++
			println("   detected at ms:", time.Since(start).Milliseconds())
		}
	}
	println("   cad runs:", runs, "detected:", hits)
}

func testRxDutyCycle() {
	println("## SetRxDutyCycle, waiting up to 30s")
	radio.Rx(1)
	rc.SetRfSwitchMode(sx126x.RFSWITCH_RX)
	irq := uint16(sx126x.SX126X_IRQ_RX_DONE | sx126x.SX126X_IRQ_CRC_ERR)
	radio.ClearIrqStatus(sx126x.SX126X_IRQ_ALL)
	radio.SetDioIrqParams(irq, irq, sx126x.SX126X_IRQ_NONE, sx126x.SX126X_IRQ_NONE)
	// 30 ms Rx and 20 ms sleep, in 15.625 us steps.
	radio.SetRxDutyCycle(1920, 1280)
	start := time.Now()
	for time.Since(start) < 30*time.Second {
		if ev, ok := radio.PollEvent(); ok {
			l, _ := radio.GetRxBufferStatus()
			rssi, snr, _ := radio.GetPacketStatus()
			println("   event:", ev.EventType, "after ms:", time.Since(start).Milliseconds(), "len:", l, "rssi:", rssi, "snr:", snr)
			radio.SetStandby()
			return
		}
		time.Sleep(time.Millisecond)
	}
	println("   no packet in 30s")
	radio.SetStandby()
}

func errStr(err error) string {
	if err == nil {
		return "nil"
	}
	return err.Error()
}
