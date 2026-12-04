package sx126x

import (
	"errors"
	"testing"

	"tinygo.org/x/drivers/lora"
)

// fakeRadio emulates the SX126x SPI command interface and implements RadioController.
type fakeRadio struct {
	t       *testing.T
	cmd     [300]byte
	n       int
	readPos int
	handler func()
	fire    bool
	rfMode  int

	regs        [0x1000]byte
	buf         [256]byte
	irq         uint16
	dio1Mask    uint16
	devErrors   uint16
	stats       [6]byte
	pktStatus   [3]byte
	rssiInst    uint8
	rxPacket    []byte
	rxStart     uint8
	rxTimeout   bool
	cadDetected bool

	last  [256][16]byte
	count [256]int
}

func newTestDevice(t *testing.T) (*Device, *fakeRadio) {
	f := &fakeRadio{t: t}
	d := New(f)
	if err := d.SetRadioController(f); err != nil {
		t.Fatal(err)
	}
	return d, f
}

func (f *fakeRadio) Init() error                    { return nil }
func (f *fakeRadio) SetRfSwitchMode(mode int) error { f.rfMode = mode; return nil }
func (f *fakeRadio) WaitWhileBusy() error           { return nil }
func (f *fakeRadio) SetupInterrupts(h func()) error { f.handler = h; return nil }
func (f *fakeRadio) Transfer(b byte) (byte, error)  { return 0, nil }
func (f *fakeRadio) lastArgs(cmd uint8) [16]byte    { return f.last[cmd] }
func (f *fakeRadio) reg16(addr uint16) uint16 {
	return uint16(f.regs[addr])<<8 | uint16(f.regs[addr+1])
}
func (f *fakeRadio) setReg16(addr uint16, val uint16) {
	f.regs[addr], f.regs[addr+1] = byte(val>>8), byte(val)
}

func (f *fakeRadio) SetNss(state bool) error {
	if !state {
		f.n = 0
		f.readPos = 0
		return nil
	}
	if f.n > 0 {
		f.process()
	}
	f.n = 0
	if f.fire {
		f.fire = false
		if f.irq&f.dio1Mask != 0 && f.handler != nil {
			f.handler()
		}
	}
	return nil
}

func (f *fakeRadio) Tx(w, r []byte) error {
	f.n += copy(f.cmd[f.n:], w)
	if r == nil {
		return nil
	}
	if w != nil && len(w) == len(r) {
		f.t.Fatal("unexpected full duplex transfer")
	}
	for i := range r {
		r[i] = f.response(f.readPos + i)
	}
	f.readPos += len(r)
	return nil
}

func (f *fakeRadio) response(i int) byte {
	switch f.cmd[0] {
	case SX126X_CMD_READ_REGISTER:
		return f.regs[(uint16(f.cmd[1])<<8|uint16(f.cmd[2]))+uint16(i)]
	case SX126X_CMD_READ_BUFFER:
		return f.buf[(int(f.cmd[1])+i)&0xFF]
	case SX126X_CMD_GET_IRQ_STATUS:
		return [2]byte{byte(f.irq >> 8), byte(f.irq)}[i]
	case SX126X_CMD_GET_RX_BUFFER_STATUS:
		return [2]byte{byte(len(f.rxPacket)), f.rxStart}[i]
	case SX126X_CMD_GET_DEVICE_ERRORS:
		return [2]byte{byte(f.devErrors >> 8), byte(f.devErrors)}[i]
	case SX126X_CMD_GET_STATS:
		return f.stats[i]
	case SX126X_CMD_GET_PACKET_STATUS:
		return f.pktStatus[i]
	case SX126X_CMD_GET_RSSI_INST:
		return f.rssiInst
	case SX126X_CMD_GET_PACKET_TYPE:
		return SX126X_PACKET_TYPE_LORA
	}
	return 0
}

func (f *fakeRadio) process() {
	op := f.cmd[0]
	f.count[op]++
	f.last[op] = [16]byte{}
	copy(f.last[op][:], f.cmd[1:f.n])
	args := f.cmd[1:f.n]
	switch op {
	case SX126X_CMD_WRITE_REGISTER:
		addr := uint16(args[0])<<8 | uint16(args[1])
		copy(f.regs[addr:], args[2:])
	case SX126X_CMD_WRITE_BUFFER:
		copy(f.buf[args[0]:], args[1:])
	case SX126X_CMD_SET_DIO_IRQ_PARAMS:
		f.dio1Mask = uint16(args[2])<<8 | uint16(args[3])
	case SX126X_CMD_CLEAR_IRQ_STATUS:
		f.irq &^= uint16(args[0])<<8 | uint16(args[1])
	case SX126X_CMD_SET_TX:
		f.irq |= SX126X_IRQ_TX_DONE
		f.fire = true
	case SX126X_CMD_SET_RX:
		if f.rxTimeout {
			f.irq |= SX126X_IRQ_TIMEOUT
		} else if f.rxPacket != nil {
			copy(f.buf[f.rxStart:], f.rxPacket)
			f.irq |= SX126X_IRQ_RX_DONE
		}
		f.fire = f.rxTimeout || f.rxPacket != nil
	case SX126X_CMD_SET_CAD:
		f.irq |= SX126X_IRQ_CAD_DONE
		if f.cadDetected {
			f.irq |= SX126X_IRQ_CAD_DETECTED
		}
		f.fire = true
	}
}

func testConfig() lora.Config {
	return lora.Config{
		Freq:           lora.MHz_868_1,
		Bw:             lora.Bandwidth_125_0,
		Sf:             lora.SpreadingFactor9,
		Cr:             lora.CodingRate4_7,
		HeaderType:     lora.HeaderExplicit,
		Preamble:       12,
		Iq:             lora.IQStandard,
		Crc:            lora.CRCOn,
		SyncWord:       lora.SyncPrivate,
		LoraTxPowerDBm: 14,
	}
}

func TestNoAllocations(t *testing.T) {
	d, f := newTestDevice(t)
	d.LoraConfig(testConfig())
	pkt := []byte("hello")
	f.rxPacket = pkt

	allocs := testing.AllocsPerRun(10, func() {
		if err := d.Tx(pkt, 100); err != nil {
			t.Fatal(err)
		}
		if _, err := d.Rx(100); err != nil {
			t.Fatal(err)
		}
		d.GetSyncWord()
		d.GetDeviceErrors()
		d.GetLoraStats()
		if _, err := d.Cad(); err != nil {
			t.Fatal(err)
		}
		d.GetPacketStatus()
		d.RandomU32()
	})
	if allocs != 0 {
		t.Errorf("got %v allocations, want 0", allocs)
	}
}

type fakePin struct {
	level   bool
	history []bool
	busy    int
}

func (p *fakePin) Set(level bool) {
	p.level = level
	p.history = append(p.history, level)
}

func (p *fakePin) Get() bool {
	if p.busy > 0 {
		p.busy--
		return true
	}
	return p.level
}

func TestSyncWordAndDetect(t *testing.T) {
	d, f := newTestDevice(t)
	f.setReg16(SX126X_REG_LORA_SYNC_WORD_MSB, 0x1424)
	if got := d.GetSyncWord(); got != 0x1424 {
		t.Errorf("GetSyncWord() = %#x, want 0x1424", got)
	}
	if !d.DetectDevice() {
		t.Error("DetectDevice() = false, want true")
	}
	if got := f.reg16(SX126X_REG_LORA_SYNC_WORD_MSB); got != 0x1424 {
		t.Errorf("sync word after detect = %#x, want 0x1424", got)
	}
	d.SetPublicNetwork(true)
	if got := f.reg16(SX126X_REG_LORA_SYNC_WORD_MSB); got != SX126X_LORA_MAC_PUBLIC_SYNCWORD {
		t.Errorf("public sync word = %#x", got)
	}
	d.SetPublicNetwork(false)
	if got := f.reg16(SX126X_REG_LORA_SYNC_WORD_MSB); got != SX126X_LORA_MAC_PRIVATE_SYNCWORD {
		t.Errorf("private sync word = %#x", got)
	}
}

func TestDeviceErrorsAndStats(t *testing.T) {
	d, f := newTestDevice(t)
	f.devErrors = 0x0140
	if got := d.GetDeviceErrors(); got != 0x0140 {
		t.Errorf("GetDeviceErrors() = %#x, want 0x0140", got)
	}
	f.stats = [6]byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06}
	rx, crc, hdr := d.GetLoraStats()
	if rx != 0x0102 || crc != 0x0304 || hdr != 0x0506 {
		t.Errorf("GetLoraStats() = %#x %#x %#x", rx, crc, hdr)
	}
	d.ResetStats()
	if f.count[SX126X_CMD_RESET_STATS] != 1 {
		t.Error("ResetStats did not send command")
	}
}

func TestSetCrc(t *testing.T) {
	d, _ := newTestDevice(t)
	d.SetCrc(true)
	if d.loraConf.Crc != lora.CRCOn {
		t.Error("SetCrc(true) did not enable CRC")
	}
	d.SetCrc(false)
	if d.loraConf.Crc != lora.CRCOff {
		t.Error("SetCrc(false) did not disable CRC")
	}
}

func TestRfFrequencyAndCalibration(t *testing.T) {
	d, f := newTestDevice(t)
	d.SetRfFrequency(lora.MHz_868_1)
	if got := f.lastArgs(SX126X_CMD_SET_RF_FREQUENCY); got[0] != 0x36 || got[1] != 0x41 || got[2] != 0x99 || got[3] != 0x99 {
		t.Errorf("frequency bytes = % x", got[:4])
	}
	tests := []struct {
		freq   uint32
		c1, c2 byte
	}{
		{915000000, SX126X_CAL_IMG_902_MHZ_1, SX126X_CAL_IMG_902_MHZ_2},
		{868100000, SX126X_CAL_IMG_863_MHZ_1, SX126X_CAL_IMG_863_MHZ_2},
		{780000000, SX126X_CAL_IMG_779_MHZ_1, SX126X_CAL_IMG_779_MHZ_2},
		{470000000, SX126X_CAL_IMG_470_MHZ_1, SX126X_CAL_IMG_470_MHZ_2},
		{433000000, SX126X_CAL_IMG_430_MHZ_1, SX126X_CAL_IMG_430_MHZ_2},
	}
	for _, tt := range tests {
		d.CalibrateImage(tt.freq)
		if got := f.lastArgs(SX126X_CMD_CALIBRATE_IMAGE); got[0] != tt.c1 || got[1] != tt.c2 {
			t.Errorf("CalibrateImage(%d) = % x, want %x %x", tt.freq, got[:2], tt.c1, tt.c2)
		}
	}
}

func TestTxParams(t *testing.T) {
	d, f := newTestDevice(t)
	d.SetDeviceType(DEVICE_TYPE_SX1261)
	d.SetTxParams(20, SX126X_PA_RAMP_200U)
	if got := f.lastArgs(SX126X_CMD_SET_TX_PARAMS); int8(got[0]) != 14 {
		t.Errorf("SX1261 power = %d, want 14", int8(got[0]))
	}
	d.SetDeviceType(DEVICE_TYPE_SX1262)
	d.SetTxParams(30, SX126X_PA_RAMP_200U)
	if got := f.lastArgs(SX126X_CMD_SET_TX_PARAMS); int8(got[0]) != 22 {
		t.Errorf("SX1262 power = %d, want 22", int8(got[0]))
	}
	d.SetTxParams(-10, SX126X_PA_RAMP_200U)
	if got := f.lastArgs(SX126X_CMD_SET_TX_PARAMS); int8(got[0]) != -3 {
		t.Errorf("SX1262 power = %d, want -3", int8(got[0]))
	}
	if got := f.regs[SX126X_REG_OCP_CONFIGURATION]; got != 56 {
		t.Errorf("OCP = %d, want 56", got)
	}
}

func TestTx(t *testing.T) {
	d, f := newTestDevice(t)
	if err := d.Tx([]byte("x"), 100); err != lora.ErrUndefinedLoraConf {
		t.Errorf("Tx without config = %v", err)
	}
	d.LoraConfig(testConfig())
	if err := d.Tx(make([]byte, 256), 100); err != errPacketTooLong {
		t.Errorf("Tx(256 bytes) = %v", err)
	}
	pkt := []byte("hello")
	if err := d.Tx(pkt, 100); err != nil {
		t.Fatal(err)
	}
	if string(f.buf[:len(pkt)]) != "hello" {
		t.Errorf("buffer = %q", f.buf[:len(pkt)])
	}
	if got := f.lastArgs(SX126X_CMD_SET_PACKET_PARAMS); got[3] != byte(len(pkt)) {
		t.Errorf("payload length = %d", got[3])
	}
	if got := f.lastArgs(SX126X_CMD_SET_TX); got[0] != 0 || got[1] != 0x19 || got[2] != 0 {
		t.Errorf("Tx timeout = % x, want 00 19 00", got[:3])
	}
	if f.rfMode != RFSWITCH_TX_HP {
		t.Errorf("rf switch = %d, want TX_HP", f.rfMode)
	}
}

func TestRx(t *testing.T) {
	d, f := newTestDevice(t)
	d.LoraConfig(testConfig())
	f.rxPacket = []byte("world")
	f.rxStart = 0x80
	got, err := d.Rx(100)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "world" {
		t.Errorf("Rx() = %q, want world", got)
	}
	d.GetPacketStatus()
	if string(got) != "world" {
		t.Errorf("Rx() after GetPacketStatus = %q, want world", got)
	}
	if f.rfMode != RFSWITCH_RX {
		t.Errorf("rf switch = %d, want RX", f.rfMode)
	}

	f.rxPacket = nil
	f.rxTimeout = true
	got, err = d.Rx(100)
	if err != nil || got != nil {
		t.Errorf("Rx() on timeout = %q, %v", got, err)
	}
}

func TestCad(t *testing.T) {
	d, f := newTestDevice(t)
	if _, err := d.Cad(); err != lora.ErrUndefinedLoraConf {
		t.Errorf("Cad without config = %v", err)
	}
	d.LoraConfig(testConfig())
	for _, want := range []bool{false, true} {
		f.cadDetected = want
		got, err := d.Cad()
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("Cad() = %v, want %v", got, want)
		}
	}
	if got := f.lastArgs(SX126X_CMD_SET_CAD_PARAMS); got[0] != SX126X_CAD_ON_2_SYMB || got[1] != 23 || got[2] != cadDetMin {
		t.Errorf("CAD params = % x", got[:7])
	}
}

func TestPacketStatusAndRssi(t *testing.T) {
	d, f := newTestDevice(t)
	f.pktStatus = [3]byte{120, 0xF8, 110}
	rssi, snr, signal := d.GetPacketStatus()
	if rssi != -60 || snr != -2 || signal != -55 {
		t.Errorf("GetPacketStatus() = %d %d %d", rssi, snr, signal)
	}
	f.rssiInst = 200
	if got := d.GetRssiInst(); got != -100 {
		t.Errorf("GetRssiInst() = %d, want -100", got)
	}
}

func TestRandomU32(t *testing.T) {
	d, f := newTestDevice(t)
	copy(f.regs[SX126X_REG_RANDOM_NUMBER_0:], []byte{0xDE, 0xAD, 0xBE, 0xEF})
	if got := d.RandomU32(); got != 0xDEADBEEF {
		t.Errorf("RandomU32() = %#x", got)
	}
	if got := f.lastArgs(SX126X_CMD_SET_RX); got[0] != 0xFF || got[1] != 0xFF || got[2] != 0xFF {
		t.Errorf("SetRx args = % x, want continuous", got[:3])
	}
}

func TestCommandEncoding(t *testing.T) {
	d, f := newTestDevice(t)
	d.SetRxDutyCycle(0x010203, 0x040506)
	if got := f.lastArgs(SX126X_CMD_SET_RX_DUTY_CYCLE); got != [16]byte{1, 2, 3, 4, 5, 6} {
		t.Errorf("SetRxDutyCycle = % x", got[:6])
	}
	d.SetDio2AsRfSwitchCtrl(true)
	if got := f.lastArgs(SX126X_CMD_SET_DIO2_AS_RF_SWITCH_CTRL); got[0] != SX126X_DIO2_AS_RF_SWITCH {
		t.Errorf("SetDio2AsRfSwitchCtrl = %x", got[0])
	}
	d.SetDio3AsTcxoCtrl(SX126X_DIO3_OUTPUT_1_8, 0x000140)
	if got := f.lastArgs(SX126X_CMD_SET_DIO3_AS_TCXO_CTRL); got != [16]byte{SX126X_DIO3_OUTPUT_1_8, 0, 1, 0x40} {
		t.Errorf("SetDio3AsTcxoCtrl = % x", got[:4])
	}
	for _, tc := range []struct{ n, cmd, reg uint8 }{
		{5, 6, 24},
		{16, 16, 64},
		{100, 104, 105},
		{255, 248, 249},
	} {
		d.SetLoraSymbNumTimeout(tc.n)
		if got := f.lastArgs(SX126X_CMD_SET_LORA_SYMB_NUM_TIMEOUT); got[0] != tc.cmd {
			t.Errorf("SetLoraSymbNumTimeout(%d) = %d, want %d", tc.n, got[0], tc.cmd)
		}
		if got := f.regs[SX126X_REG_LR_SYNCH_TIMEOUT]; got != tc.reg {
			t.Errorf("SetLoraSymbNumTimeout(%d) register = %d, want %d", tc.n, got, tc.reg)
		}
	}
	d.WriteBuffer(make([]byte, 255))
	if f.count[SX126X_CMD_WRITE_BUFFER] != 1 {
		t.Error("WriteBuffer did not send command")
	}
}

func TestReset(t *testing.T) {
	d, _ := newTestDevice(t)
	d.Reset()
	var rst fakePin
	d.SetResetPin(&rst)
	d.Reset()
	if len(rst.history) != 2 || rst.history[0] || !rst.history[1] {
		t.Errorf("reset pin history = %v, want [false true]", rst.history)
	}
}

func TestRFSwitch(t *testing.T) {
	var p1, p2, p3 fakePin
	sw := NewRFSwitchNucleoWL55JC(&p1, &p2, &p3)
	tests := []struct {
		mode       int
		l1, l2, l3 bool
	}{
		{RFSWITCH_TX_HP, false, true, true},
		{RFSWITCH_TX_LP, true, true, true},
		{RFSWITCH_RX, true, false, true},
	}
	for _, tt := range tests {
		if err := sw(tt.mode); err != nil {
			t.Fatal(err)
		}
		if p1.level != tt.l1 || p2.level != tt.l2 || p3.level != tt.l3 {
			t.Errorf("mode %d = %v %v %v", tt.mode, p1.level, p2.level, p3.level)
		}
	}

	var pa4, pb5 fakePin
	e5 := NewRFSwitchLoRaE5(&pa4, &pb5)
	if err := e5(RFSWITCH_TX_LP); err != errLowPowerTxNotSupported {
		t.Errorf("LoRa-E5 TX_LP = %v", err)
	}
	e5(RFSWITCH_TX_HP)
	if pa4.level || !pb5.level {
		t.Error("LoRa-E5 TX_HP levels wrong")
	}
	e5(RFSWITCH_RX)
	if !pa4.level || pb5.level {
		t.Error("LoRa-E5 RX levels wrong")
	}
}

func TestRadioControl(t *testing.T) {
	var nss, busy, rx, txLow, txHigh fakePin
	var callback func()
	dio1 := func(cb func()) error {
		callback = cb
		return nil
	}
	rc := NewRadioControl(&nss, &busy, dio1, &rx, &txLow, &txHigh)
	if err := rc.Init(); err != nil {
		t.Fatal(err)
	}
	called := false
	rc.SetupInterrupts(func() { called = true })
	callback()
	if !called {
		t.Error("interrupt handler not called")
	}
	rc.SetRfSwitchMode(RFSWITCH_TX_HP)
	if rx.level || txLow.level || !txHigh.level {
		t.Error("TX_HP levels wrong")
	}
	rc.SetRfSwitchMode(RFSWITCH_RX)
	if !rx.level || txLow.level || txHigh.level {
		t.Error("RX levels wrong")
	}
	rc.SetNss(false)
	if nss.level {
		t.Error("NSS not low")
	}
	busy.busy = 3
	if err := rc.WaitWhileBusy(); err != nil {
		t.Errorf("WaitWhileBusy() = %v", err)
	}
	busy.level = true
	if err := rc.WaitWhileBusy(); err != errWaitWhileBusyTimeout {
		t.Errorf("WaitWhileBusy() = %v, want timeout", err)
	}
}

func TestRadioControlInterruptError(t *testing.T) {
	var nss, busy, rx, txLow, txHigh fakePin
	errDio := errors.New("dio1 failed")
	dio1 := func(func()) error { return errDio }
	rc := NewRadioControl(&nss, &busy, dio1, &rx, &txLow, &txHigh)
	if err := rc.SetupInterrupts(func() {}); err != errDio {
		t.Errorf("SetupInterrupts() = %v, want %v", err, errDio)
	}
}

func TestInterruptHandlerNoSpi(t *testing.T) {
	d, f := newTestDevice(t)
	f.irq = SX126X_IRQ_RX_DONE
	f.handler()
	if f.irq != SX126X_IRQ_RX_DONE {
		t.Error("interrupt handler used SPI")
	}
	if len(d.radioEventChan) != 0 {
		t.Error("interrupt handler sent an event")
	}
}

func TestPollEvent(t *testing.T) {
	d, f := newTestDevice(t)
	if _, ok := d.PollEvent(); ok {
		t.Error("PollEvent with no interrupt returned an event")
	}
	f.irq = SX126X_IRQ_RX_DONE
	f.handler()
	ev, ok := d.PollEvent()
	if !ok || ev.EventType != lora.RadioEventRxDone {
		t.Errorf("PollEvent = %v, %v, want RxDone", ev.EventType, ok)
	}
	if f.irq != 0 {
		t.Error("PollEvent did not clear the IRQ status")
	}
}
