package sx128x

import (
	"math"
	"testing"

	"tinygo.org/x/drivers/lora"
)

var _ lora.Radio = (*Device)(nil)

// fakeRadio emulates the SX128x SPI command interface.
type fakeRadio struct {
	t       *testing.T
	handler func()
	fire    bool

	regs        [0x1000]byte
	buf         [256]byte
	irq         IRQMask
	dio1Mask    IRQMask
	rxPacket    []byte
	rxStart     uint8
	rxTimeout   bool
	crcErr      bool
	noTxDone    bool
	cadDetected bool
	pktStatus   [5]byte
	rssiInst    uint8

	last  [256][16]byte
	count [256]int
}

type nssPin struct{ f *fakeRadio }

func (p nssPin) Set(level bool) {
	f := p.f
	if level && f.fire {
		f.fire = false
		if f.irq&f.dio1Mask != 0 && f.handler != nil {
			f.handler()
		}
	}
}

type busyPin struct{}

func (busyPin) Get() bool { return false }

type outPin struct{ history []bool }

func (p *outPin) Set(level bool) { p.history = append(p.history, level) }

func newTestDevice(t *testing.T) (*Device, *fakeRadio) {
	f := &fakeRadio{t: t}
	f.regs[REG_LORA_SYNC_WORD_MSB] = 0x04
	f.regs[REG_LORA_SYNC_WORD_LSB] = 0x04
	return New(f, nssPin{f}, &outPin{}, busyPin{}), f
}

func (f *fakeRadio) interruptPin(callback func()) error {
	f.handler = callback
	return nil
}

func (f *fakeRadio) Transfer(b byte) (byte, error) { return 0x42, nil }

func (f *fakeRadio) Tx(w, r []byte) error {
	op := w[0]
	args := w[1:]
	f.count[op]++
	f.last[op] = [16]byte{}
	copy(f.last[op][:], args)
	for i := range r {
		r[i] = 0
	}
	switch op {
	case cmdWriteRegister:
		addr := uint16(args[0])<<8 | uint16(args[1])
		copy(f.regs[addr:], args[2:])
	case cmdReadRegister:
		addr := uint16(args[0])<<8 | uint16(args[1])
		copy(r[4:], f.regs[addr:])
	case cmdWriteBuffer:
		copy(f.buf[args[0]:], args[1:])
	case cmdReadBuffer:
		for i := 3; i < len(r); i++ {
			r[i] = f.buf[(int(args[0])+i-3)&0xFF]
		}
	case cmdGetIRQStatus:
		r[2], r[3] = byte(f.irq>>8), byte(f.irq)
	case cmdClearIRQStatus:
		f.irq &^= IRQMask(args[0])<<8 | IRQMask(args[1])
	case cmdSetDIOIRQParams:
		f.dio1Mask = IRQMask(args[2])<<8 | IRQMask(args[3])
	case cmdGetRxBufferStatus:
		r[2], r[3] = byte(len(f.rxPacket)), f.rxStart
	case cmdGetPacketStatus:
		copy(r[2:], f.pktStatus[:])
	case cmdGetRSSIInst:
		r[2] = f.rssiInst
	case cmdSetTx:
		if !f.noTxDone {
			f.irq |= IRQ_TX_DONE_MASK
			f.fire = true
		}
	case cmdSetRx:
		switch {
		case f.rxTimeout:
			f.irq |= IRQ_RX_TX_TIMEOUT_MASK
		case f.crcErr:
			f.irq |= IRQ_RX_DONE_MASK | IRQ_CRC_ERROR_MASK
		case f.rxPacket != nil:
			copy(f.buf[f.rxStart:], f.rxPacket)
			f.irq |= IRQ_RX_DONE_MASK
		}
		f.fire = true
	case cmdSetCAD:
		f.irq |= IRQ_CAD_DONE_MASK
		if f.cadDetected {
			f.irq |= IRQ_CAD_DETECTED_MASK
		}
		f.fire = true
	}
	return nil
}

func testConfig() lora.Config {
	return lora.Config{
		Freq:           2400000000,
		Bw:             lora.Bandwidth_1625_0,
		Sf:             lora.SpreadingFactor9,
		Cr:             lora.CodingRate4_7,
		HeaderType:     lora.HeaderExplicit,
		Preamble:       12,
		Iq:             lora.IQStandard,
		Crc:            lora.CRCOn,
		SyncWord:       lora.SyncPrivate,
		LoraTxPowerDBm: 20,
	}
}

func TestTx(t *testing.T) {
	for _, interrupts := range []bool{false, true} {
		d, f := newTestDevice(t)
		if interrupts {
			d.SetupInterrupts(f.interruptPin)
		}
		if err := d.Tx([]byte("x"), 100); err != lora.ErrUndefinedLoraConf {
			t.Errorf("Tx without config = %v", err)
		}
		d.LoraConfig(testConfig())
		pkt := []byte("hello")
		if err := d.Tx(pkt, 100); err != nil {
			t.Fatalf("interrupts=%v: %v", interrupts, err)
		}
		if string(f.buf[:len(pkt)]) != "hello" {
			t.Errorf("buffer = %q", f.buf[:len(pkt)])
		}
		if got := f.last[cmdSetPacketParams]; got[2] != byte(len(pkt)) || got[1] != byte(LORA_HEADER_EXPLICIT) || got[3] != byte(LORA_CRC_ENABLE) || got[4] != byte(LORA_IQ_STD) {
			t.Errorf("packet params = % x", got[:7])
		}
		if got := f.last[cmdSetModulationParams]; got[0] != byte(LORA_SF_9) || got[1] != byte(LORA_BW_1600) || got[2] != byte(LORA_CR_4_7) {
			t.Errorf("modulation params = % x", got[:3])
		}
		if got := f.last[cmdSetTxParams]; got[0] != 13+18 {
			t.Errorf("tx power = %d, want clamped to 13 dBm", int(got[0])-18)
		}
		if f.regs[REG_SF_ADDITIONAL_CONFIGURATION] != 0x32 || f.regs[REG_FREQUENCY_ERROR_CORRECTION] != 0x01 {
			t.Error("spreading factor registers not set")
		}
		if f.regs[REG_LORA_SYNC_WORD_MSB] != 0x14 || f.regs[REG_LORA_SYNC_WORD_LSB] != 0x24 {
			t.Errorf("sync word = %#x %#x", f.regs[REG_LORA_SYNC_WORD_MSB], f.regs[REG_LORA_SYNC_WORD_LSB])
		}
	}
}

func TestTxErrors(t *testing.T) {
	d, f := newTestDevice(t)
	d.LoraConfig(testConfig())
	if err := d.Tx(nil, 100); err != errPayloadLengthTooShort {
		t.Errorf("Tx(empty) = %v", err)
	}
	if err := d.Tx(make([]byte, 256), 100); err != errPayloadLengthTooLong {
		t.Errorf("Tx(256 bytes) = %v", err)
	}
	f.noTxDone = true
	if err := d.Tx([]byte("x"), 1); err != errTimeout {
		t.Errorf("Tx without TxDone = %v", err)
	}
	d.SetBandwidth(lora.Bandwidth_125_0)
	if err := d.Tx([]byte("x"), 100); err != errInvalidBandwidth {
		t.Errorf("Tx with 125 kHz = %v", err)
	}
	d.SetBandwidth(lora.Bandwidth_812_5)
	d.SetSpreadingFactor(4)
	if err := d.Tx([]byte("x"), 100); err != errInvalidSpreadingFactor {
		t.Errorf("Tx with SF4 = %v", err)
	}
}

func TestRx(t *testing.T) {
	for _, interrupts := range []bool{false, true} {
		d, f := newTestDevice(t)
		if interrupts {
			d.SetupInterrupts(f.interruptPin)
		}
		d.LoraConfig(testConfig())
		f.rxPacket = []byte("world")
		f.rxStart = 0x80
		got, err := d.Rx(100)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != "world" {
			t.Errorf("interrupts=%v: Rx() = %q, want world", interrupts, got)
		}
		d.GetPacketStatusLoRa()
		if string(got) != "world" {
			t.Errorf("interrupts=%v: Rx() after GetPacketStatusLoRa = %q, want world", interrupts, got)
		}

		f.rxTimeout = true
		got, err = d.Rx(100)
		if err != nil || got != nil {
			t.Errorf("Rx() on timeout = %q, %v", got, err)
		}

		f.rxTimeout = false
		f.crcErr = true
		if _, err := d.Rx(100); err != errCrc {
			t.Errorf("Rx() on CRC error = %v", err)
		}
	}
}

func TestCad(t *testing.T) {
	d, f := newTestDevice(t)
	d.LoraConfig(testConfig())
	for _, want := range []bool{false, true} {
		f.cadDetected = want
		got, err := d.Cad(LORA_CAD_04_SYMBOLS)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("Cad() = %v, want %v", got, want)
		}
	}
	if got := f.last[cmdSetCADParams]; got[0] != byte(LORA_CAD_04_SYMBOLS) {
		t.Errorf("CAD params = %x", got[0])
	}
}

func TestSyncWord(t *testing.T) {
	d, f := newTestDevice(t)
	if err := d.SetLoRaSyncWord(0x34); err != nil {
		t.Fatal(err)
	}
	if f.regs[REG_LORA_SYNC_WORD_MSB] != 0x34 || f.regs[REG_LORA_SYNC_WORD_LSB] != 0x44 {
		t.Errorf("sync word = %#x %#x", f.regs[REG_LORA_SYNC_WORD_MSB], f.regs[REG_LORA_SYNC_WORD_LSB])
	}
	d.SetSyncWord(0x1424)
	if d.loraConf.SyncWord != 0x12 {
		t.Errorf("SetSyncWord(0x1424) stored %#x, want 0x12", d.loraConf.SyncWord)
	}
	d.SetPublicNetwork(true)
	if d.loraConf.SyncWord != 0x21 {
		t.Errorf("public sync word = %#x", d.loraConf.SyncWord)
	}
}

func TestPacketStatus(t *testing.T) {
	d, f := newTestDevice(t)
	f.pktStatus = [5]byte{200, 0xF8}
	rssi, snr, err := d.GetPacketStatusLoRa()
	if err != nil {
		t.Fatal(err)
	}
	if rssi != -100 || snr != -2 {
		t.Errorf("GetPacketStatusLoRa() = %v %v, want -100 -2", rssi, snr)
	}
	f.pktStatus = [5]byte{0, 60}
	rssi, _, _, _, _ = d.GetPacketStatusGFSK()
	if rssi != -30 {
		t.Errorf("GetPacketStatusGFSK() rssi = %v, want -30", rssi)
	}
	f.rssiInst = 180
	if got, _ := d.GetRssiInst(); got != -90 {
		t.Errorf("GetRssiInst() = %v, want -90", got)
	}
}

func TestRegisters(t *testing.T) {
	d, f := newTestDevice(t)
	f.regs[REG_FIRMWARE_VERSIONS] = 0xA9
	f.regs[REG_FIRMWARE_VERSIONS+1] = 0xB7
	if v, err := d.GetFirmwareVersion(); err != nil || v != 0xA9B7 {
		t.Errorf("GetFirmwareVersion() = %#x, %v", v, err)
	}
	if v, _ := d.ReadRegister(REG_FIRMWARE_VERSIONS); v != 0xA9 {
		t.Errorf("ReadRegister() = %#x", v)
	}
	mode, status, err := d.GetStatus()
	if err != nil || mode != CIRCUIT_MODE_STDBY_RC || status != CommandStatus(0) {
		t.Errorf("GetStatus() = %d %d %v", mode, status, err)
	}
}

func TestFrequencyError(t *testing.T) {
	d, f := newTestDevice(t)
	d.SetModulationParamsLoRa(LORA_SF_9, LORA_BW_1600, LORA_CR_4_5)
	copy(f.regs[REG_FEI_BYTE_2:], []byte{0x00, 0x03, 0xE8})
	got, err := d.GetFrequencyError()
	if err != nil {
		t.Fatal(err)
	}
	if want := float32(1.55 * 1000 / (1600.0 / 1625.0)); math.Abs(float64(got-want)) > 0.01 {
		t.Errorf("GetFrequencyError() = %v, want %v", got, want)
	}
	copy(f.regs[REG_FEI_BYTE_2:], []byte{0x0F, 0xFC, 0x18})
	if got, _ := d.GetFrequencyError(); got >= 0 {
		t.Errorf("GetFrequencyError() = %v, want negative", got)
	}
}

func TestRanging(t *testing.T) {
	d, f := newTestDevice(t)
	if err := d.SetRangingRole(RANGING_ROLE_INITIATOR); err != nil {
		t.Fatal(err)
	}
	if f.last[cmdSetRangingRole][0] != byte(RANGING_ROLE_INITIATOR) {
		t.Error("ranging role not sent")
	}
	if err := d.SetRangingRole(2); err != errInvalidRangingRole {
		t.Errorf("SetRangingRole(2) = %v", err)
	}
	d.SetRangingAddress(0x01020304)
	if got := f.regs[REG_RANGING_DEVICE_ADDRESS_BYTE_3 : REG_RANGING_DEVICE_ADDRESS_BYTE_0+1]; string(got) != "\x01\x02\x03\x04" {
		t.Errorf("device address = % x", got)
	}
	d.SetRangingRequestAddress(0x0A0B0C0D)
	if got := f.regs[REG_RANGING_REQUEST_ADDRESS_BYTE_3 : REG_RANGING_REQUEST_ADDRESS_BYTE_0+1]; string(got) != "\x0a\x0b\x0c\x0d" {
		t.Errorf("request address = % x", got)
	}
	d.SetRangingCalibration(0x1234)
	if f.regs[REG_RANGING_CALIBRATION_BYTE_1] != 0x12 || f.regs[REG_RANGING_CALIBRATION_BYTE_0] != 0x34 {
		t.Error("calibration not written")
	}

	d.SetModulationParamsLoRa(LORA_SF_9, LORA_BW_1600, LORA_CR_4_5)
	f.regs[REG_RANGING_RESULT_MUX] = 0x30
	copy(f.regs[REG_RANGING_RESULT_BYTE_2:], []byte{0x00, 0x10, 0x00})
	got, err := d.GetRangingResult()
	if err != nil {
		t.Fatal(err)
	}
	if want := float32(4096 * 150 / (4.096 * 1625)); math.Abs(float64(got-want)) > 0.01 {
		t.Errorf("GetRangingResult() = %v, want %v", got, want)
	}
	if f.regs[REG_FREEZE_RANGING_RESULT]&0x02 == 0 || f.regs[REG_RANGING_RESULT_MUX] != 0x10 {
		t.Error("ranging result registers not set up")
	}
}

func TestPreambleEncoding(t *testing.T) {
	tests := []struct {
		value uint32
		e, m  uint8
	}{
		{12, 1, 6},
		{8, 1, 4},
		{100, 3, 13},
	}
	for _, tt := range tests {
		e, m := getExponentAndMantissa(tt.value)
		if e != tt.e || m != tt.m {
			t.Errorf("getExponentAndMantissa(%d) = %d %d, want %d %d", tt.value, e, m, tt.e, tt.m)
		}
	}
}

func TestReset(t *testing.T) {
	f := &fakeRadio{t: t}
	rst := &outPin{}
	d := New(f, nssPin{f}, rst, busyPin{})
	d.Reset()
	if len(rst.history) != 2 || rst.history[0] || !rst.history[1] {
		t.Errorf("reset pin history = %v, want [false true]", rst.history)
	}
}

func TestNoAllocations(t *testing.T) {
	d, f := newTestDevice(t)
	d.SetupInterrupts(f.interruptPin)
	d.LoraConfig(testConfig())
	pkt := make([]byte, 255)
	f.rxPacket = pkt
	full := make([]byte, 256)

	allocs := testing.AllocsPerRun(10, func() {
		if err := d.Tx(pkt, 100); err != nil {
			t.Fatal(err)
		}
		if _, err := d.Rx(100); err != nil {
			t.Fatal(err)
		}
		if _, err := d.Cad(LORA_CAD_01_SYMBOL); err != nil {
			t.Fatal(err)
		}
		d.WriteBuffer(0, full)
		d.ReadBuffer(0, 255)
		d.GetFirmwareVersion()
		d.GetFrequencyError()
		d.GetRangingResult()
	})
	if allocs != 0 {
		t.Errorf("got %v allocations, want 0", allocs)
	}
}

func TestInterruptHandlerNoSpi(t *testing.T) {
	d, f := newTestDevice(t)
	d.SetupInterrupts(f.interruptPin)
	f.irq = IRQ_RX_DONE_MASK
	n := f.count[cmdGetIRQStatus] + f.count[cmdClearIRQStatus]
	f.handler()
	if f.count[cmdGetIRQStatus]+f.count[cmdClearIRQStatus] != n {
		t.Error("interrupt handler used SPI")
	}
	if len(d.radioEventChan) != 0 {
		t.Error("interrupt handler sent an event")
	}
}
