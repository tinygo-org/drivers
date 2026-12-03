package main

// Tests random number, RSSI, packet RSSI, SNR, frequency error, CAD, FIFO access,
// sleep and standby. Run it while another radio sends a packet every 10 seconds.

import (
	"machine"
	"time"

	"tinygo.org/x/drivers/lora"
	"tinygo.org/x/drivers/sx127x"
)

var (
	// LoRa FeatherWing connected to a PyBadge.
	rstPin  = machine.D11
	csPin   = machine.D10
	dio0Pin = machine.D6
	dio1Pin = machine.D9
	spi     = machine.SPI0

	radio *sx127x.Device
)

func risingEdge(p machine.Pin) func(func()) error {
	return func(callback func()) error {
		p.Configure(machine.PinConfig{Mode: machine.PinInputPulldown})
		return p.SetInterrupt(machine.PinRising, func(machine.Pin) { callback() })
	}
}

func main() {
	time.Sleep(3 * time.Second)
	println("\n# sx127x feature test")

	rstPin.Configure(machine.PinConfig{Mode: machine.PinOutput})
	spi.Configure(machine.SPIConfig{Frequency: 500000, Mode: 0})
	radio = sx127x.New(spi, rstPin)
	if err := radio.SetRadioController(sx127x.NewRadioControl(csPin, risingEdge(dio0Pin), risingEdge(dio1Pin))); err != nil {
		println("SetRadioController error:", err.Error())
	}
	radio.Reset()
	if !radio.DetectDevice() {
		panic("sx127x not detected")
	}

	radio.LoraConfig(lora.Config{
		Freq:           lora.MHz_868_1,
		Bw:             lora.Bandwidth_125_0,
		Sf:             lora.SpreadingFactor9,
		Cr:             lora.CodingRate4_7,
		HeaderType:     lora.HeaderExplicit,
		Preamble:       12,
		Iq:             lora.IQStandard,
		Crc:            lora.CRCOn,
		SyncWord:       lora.SyncPrivate,
		LoraTxPowerDBm: 20,
	})

	for {
		testModes()
		testFifo()
		testRandom()
		testRssi()
		testPackets()
		testCad()
		println("## done, repeating in 5s")
		time.Sleep(5 * time.Second)
	}
}

func testModes() {
	println("## Sleep, Standby")
	radio.Sleep()
	println("   sleep op mode:", radio.ReadRegister(sx127x.SX127X_REG_OP_MODE)&0x07)
	radio.Standby()
	println("   standby op mode:", radio.ReadRegister(sx127x.SX127X_REG_OP_MODE)&0x07)
}

func testFifo() {
	println("## WriteFifo, ReadFifo")
	var out, in [32]byte
	for i := range out {
		out[i] = byte(i*7 + 3)
	}
	radio.Standby()
	radio.WriteRegister(sx127x.SX127X_REG_FIFO_ADDR_PTR, 0x80)
	radio.WriteFifo(out[:])
	radio.WriteRegister(sx127x.SX127X_REG_FIFO_ADDR_PTR, 0x80)
	radio.ReadFifo(in[:])
	println("   match:", in == out)
}

func testRandom() {
	println("## RandomU32")
	for i := 0; i < 5; i++ {
		println("  ", radio.RandomU32())
	}
	radio.Standby()
}

func testRssi() {
	println("## GetRSSI")
	radio.Rx(1)
	radio.SetOpMode(sx127x.SX127X_OPMODE_RX)
	time.Sleep(20 * time.Millisecond)
	for i := 0; i < 5; i++ {
		// SX1276/77/78/79 DS section 5.5.5, HF port offset is -157.
		println("   rssi dBm:", -157+int(radio.GetRSSI()))
		time.Sleep(100 * time.Millisecond)
	}
	radio.Standby()
}

func testPackets() {
	println("## Rx, LastPacketRSSI, LastPacketSNR, FrequencyError for 25s")
	start := time.Now()
	n := 0
	for time.Since(start) < 25*time.Second {
		buf, err := radio.Rx(1000)
		if err != nil {
			println("   rx error:", err.Error())
		} else if buf != nil {
			n++
			println("   rx:", string(buf), "rssi:", radio.LastPacketRSSI(), "snr:", radio.LastPacketSNR(), "freq error Hz:", radio.FrequencyError())
		}
	}
	println("   packets:", n)
}

func testCad() {
	println("## Cad for 25s")
	start := time.Now()
	runs, hits := 0, 0
	for time.Since(start) < 25*time.Second {
		ok, err := radio.Cad(100)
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
