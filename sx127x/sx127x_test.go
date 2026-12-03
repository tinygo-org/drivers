package sx127x

import (
	"testing"

	"tinygo.org/x/drivers/lora"
)

// fakeRadio emulates the SX127x SPI register interface and implements RadioController.
type fakeRadio struct {
	t       *testing.T
	start   bool
	addr    uint8
	write   bool
	handler func()
	fire    bool
	dio0Map uint8

	regs        [128]byte
	fifo        [256]byte
	rxPacket    []byte
	rxStart     uint8
	txLen       int
	cadDetected bool
	noTxDone    bool
}

func newTestDevice(t *testing.T) (*Device, *fakeRadio) {
	f := &fakeRadio{t: t}
	f.regs[SX127X_REG_VERSION] = 0x12
	f.regs[SX127X_REG_OP_MODE] = SX127X_OPMODE_STANDBY
	d := New(f, nil)
	if err := d.SetRadioController(f); err != nil {
		t.Fatal(err)
	}
	return d, f
}

func (f *fakeRadio) Init() error                    { return nil }
func (f *fakeRadio) SetupInterrupts(h func()) error { f.handler = h; return nil }
func (f *fakeRadio) Transfer(b byte) (byte, error)  { return 0, nil }

func (f *fakeRadio) SetNss(state bool) error {
	if !state {
		f.start = true
		return nil
	}
	if f.fire {
		f.fire = false
		irq := f.regs[SX127X_REG_IRQ_FLAGS]&^f.regs[SX127X_REG_IRQ_FLAGS_MASK] != 0
		mapped := f.regs[SX127X_REG_DIO_MAPPING_1]&0xC0 == f.dio0Map
		if irq && mapped && f.handler != nil {
			f.handler()
		}
	}
	return nil
}

func (f *fakeRadio) Tx(w, r []byte) error {
	if f.start {
		f.start = false
		f.addr = w[0] & 0x7f
		f.write = w[0]&0x80 != 0
		w = w[1:]
	}
	if f.write {
		for _, b := range w {
			f.writeReg(b)
		}
		for i := range r {
			r[i] = 0
		}
		return nil
	}
	for i := range r {
		r[i] = f.readReg()
	}
	return nil
}

func (f *fakeRadio) readReg() byte {
	if f.addr == SX127X_REG_FIFO {
		v := f.fifo[f.regs[SX127X_REG_FIFO_ADDR_PTR]]
		f.regs[SX127X_REG_FIFO_ADDR_PTR]++
		return v
	}
	v := f.regs[f.addr]
	f.addr++
	return v
}

func (f *fakeRadio) writeReg(v byte) {
	switch f.addr {
	case SX127X_REG_FIFO:
		f.fifo[f.regs[SX127X_REG_FIFO_ADDR_PTR]] = v
		f.regs[SX127X_REG_FIFO_ADDR_PTR]++
		f.txLen++
		return
	case SX127X_REG_IRQ_FLAGS:
		f.regs[SX127X_REG_IRQ_FLAGS] &^= v
	case SX127X_REG_OP_MODE:
		old := f.regs[SX127X_REG_OP_MODE] & SX127X_OPMODE_MASK
		if old != SX127X_OPMODE_SLEEP {
			// LongRangeMode only changes in sleep mode.
			v = v&^SX127X_OPMODE_LORA | f.regs[SX127X_REG_OP_MODE]&SX127X_OPMODE_LORA
		}
		f.regs[SX127X_REG_OP_MODE] = v
		if v&SX127X_OPMODE_MASK != old {
			f.setMode(v & SX127X_OPMODE_MASK)
		}
	default:
		f.regs[f.addr] = v
	}
	f.addr++
}

func (f *fakeRadio) setMode(mode uint8) {
	switch mode {
	case SX127X_OPMODE_TX:
		if !f.noTxDone {
			f.regs[SX127X_REG_IRQ_FLAGS] |= SX127X_IRQ_LORA_TXDONE_MASK
			f.regs[SX127X_REG_OP_MODE] = f.regs[SX127X_REG_OP_MODE]&^SX127X_OPMODE_MASK | SX127X_OPMODE_STANDBY
			f.dio0Map = SX127X_MAP_DIO0_LORA_TXDONE
			f.fire = true
		}
	case SX127X_OPMODE_RX:
		if f.rxPacket != nil {
			copy(f.fifo[f.rxStart:], f.rxPacket)
			f.regs[SX127X_REG_RX_NB_BYTES] = byte(len(f.rxPacket))
			f.regs[SX127X_REG_FIFO_RX_CURRENT_ADDR] = f.rxStart
			f.regs[SX127X_REG_IRQ_FLAGS] |= SX127X_IRQ_LORA_RXDONE_MASK
			f.dio0Map = SX127X_MAP_DIO0_LORA_RXDONE
			f.fire = true
		}
	case SX127X_OPMODE_CAD:
		f.regs[SX127X_REG_IRQ_FLAGS] |= SX127X_IRQ_LORA_CDDONE_MASK
		if f.cadDetected {
			f.regs[SX127X_REG_IRQ_FLAGS] |= SX127X_IRQ_LORA_CDDETD_MASK
		}
		f.regs[SX127X_REG_OP_MODE] = f.regs[SX127X_REG_OP_MODE]&^SX127X_OPMODE_MASK | SX127X_OPMODE_STANDBY
		f.dio0Map = SX127X_MAP_DIO0_LORA_CADDONE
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
		d.LastPacketRSSI()
		d.GetVersion()
		if _, err := d.Cad(100); err != nil {
			t.Fatal(err)
		}
		d.FrequencyError()
	})
	if allocs != 0 {
		t.Errorf("got %v allocations, want 0", allocs)
	}
}

type fakePin struct {
	level   bool
	history []bool
}

func (p *fakePin) Set(level bool) {
	p.level = level
	p.history = append(p.history, level)
}

func TestDetectDevice(t *testing.T) {
	d, f := newTestDevice(t)
	if !d.DetectDevice() {
		t.Error("DetectDevice() = false, want true")
	}
	f.regs[SX127X_REG_VERSION] = 0
	if d.DetectDevice() {
		t.Error("DetectDevice() = true, want false")
	}
}

func TestSetBandwidth(t *testing.T) {
	d, f := newTestDevice(t)
	tests := []struct {
		bw   uint8
		want uint8
	}{
		{lora.Bandwidth_7_8, SX127X_LORA_BW_7_8},
		{lora.Bandwidth_125_0, SX127X_LORA_BW_125_0},
		{lora.Bandwidth_250_0, SX127X_LORA_BW_250_0},
		{lora.Bandwidth_500_0, SX127X_LORA_BW_500_0},
	}
	for _, tt := range tests {
		d.SetBandwidth(tt.bw)
		if got := f.regs[SX127X_REG_MODEM_CONFIG_1] >> 4; got != tt.want {
			t.Errorf("SetBandwidth(%d) register = %d, want %d", tt.bw, got, tt.want)
		}
		if d.loraConf.Bw != tt.bw {
			t.Errorf("SetBandwidth(%d) stored %d", tt.bw, d.loraConf.Bw)
		}
	}
}

func TestTx(t *testing.T) {
	d, f := newTestDevice(t)
	if err := d.Tx([]byte("x"), 10); err != lora.ErrUndefinedLoraConf {
		t.Errorf("Tx without config = %v", err)
	}
	d.LoraConfig(testConfig())
	pkt := []byte("hello")
	if err := d.Tx(pkt, 100); err != nil {
		t.Fatal(err)
	}
	if string(f.fifo[:len(pkt)]) != "hello" {
		t.Errorf("fifo = %q", f.fifo[:len(pkt)])
	}
	if got := f.regs[SX127X_REG_PAYLOAD_LENGTH]; got != byte(len(pkt)) {
		t.Errorf("payload length = %d", got)
	}

	f.noTxDone = true
	if err := d.Tx(pkt, 5); err != errTxTimeout {
		t.Errorf("Tx() = %v, want timeout", err)
	}
	if mode := f.regs[SX127X_REG_OP_MODE] & SX127X_OPMODE_MASK; mode != SX127X_OPMODE_STANDBY {
		t.Errorf("mode after timeout = %d, want standby", mode)
	}
}

func TestRx(t *testing.T) {
	d, f := newTestDevice(t)
	d.LoraConfig(testConfig())
	f.rxPacket = []byte("world")
	f.rxStart = 0x40
	got, err := d.Rx(100)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "world" {
		t.Errorf("Rx() = %q, want world", got)
	}

	f.rxPacket = nil
	got, err = d.Rx(5)
	if err != nil || got != nil {
		t.Errorf("Rx() on timeout = %q, %v", got, err)
	}
}

func TestCad(t *testing.T) {
	d, f := newTestDevice(t)
	if _, err := d.Cad(10); err != lora.ErrUndefinedLoraConf {
		t.Errorf("Cad without config = %v", err)
	}
	d.LoraConfig(testConfig())
	for _, want := range []bool{false, true} {
		f.cadDetected = want
		got, err := d.Cad(100)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("Cad() = %v, want %v", got, want)
		}
	}
}

func TestPacketRSSIAndSNR(t *testing.T) {
	d, f := newTestDevice(t)
	d.LoraConfig(testConfig())
	f.regs[SX127X_REG_PKT_RSSI_VALUE] = 100
	f.regs[SX127X_REG_PKT_SNR_VALUE] = 0xF8
	if got := d.LastPacketSNR(); got != -2 {
		t.Errorf("LastPacketSNR() = %d, want -2", got)
	}
	if got := d.LastPacketRSSI(); got != -59 {
		t.Errorf("LastPacketRSSI() = %d, want -59", got)
	}
	d.loraConf.Freq = 433000000
	f.regs[SX127X_REG_PKT_SNR_VALUE] = 20
	if got := d.LastPacketRSSI(); got != -64 {
		t.Errorf("LastPacketRSSI() LF = %d, want -64", got)
	}
}

func TestFrequencyError(t *testing.T) {
	d, f := newTestDevice(t)
	d.LoraConfig(testConfig())
	f.regs[SX127X_REG_FREQ_ERROR_MSB] = 0x00
	f.regs[SX127X_REG_FREQ_ERROR_MID] = 0x03
	f.regs[SX127X_REG_FREQ_ERROR_LSB] = 0xE8
	if got := d.FrequencyError(); got != 131 {
		t.Errorf("FrequencyError() = %d, want 131", got)
	}
	f.regs[SX127X_REG_FREQ_ERROR_MSB] = 0x0F
	f.regs[SX127X_REG_FREQ_ERROR_MID] = 0xFC
	f.regs[SX127X_REG_FREQ_ERROR_LSB] = 0x18
	if got := d.FrequencyError(); got != -131 {
		t.Errorf("FrequencyError() = %d, want -131", got)
	}
}

func TestTxPower(t *testing.T) {
	d, f := newTestDevice(t)
	d.SetTxPowerWithPaBoost(20, true)
	if f.regs[SX127X_REG_PA_DAC] != 0x87 || f.regs[SX127X_REG_PA_CONFIG] != 0x8F || f.regs[SX127X_REG_OCP] != 0x31 {
		t.Errorf("20 dBm PA_DAC=%#x PA_CONFIG=%#x OCP=%#x", f.regs[SX127X_REG_PA_DAC], f.regs[SX127X_REG_PA_CONFIG], f.regs[SX127X_REG_OCP])
	}
	d.SetTxPowerWithPaBoost(10, true)
	if f.regs[SX127X_REG_PA_DAC] != 0x84 || f.regs[SX127X_REG_PA_CONFIG] != 0x88 || f.regs[SX127X_REG_OCP] != 0x2B {
		t.Errorf("10 dBm PA_DAC=%#x PA_CONFIG=%#x OCP=%#x", f.regs[SX127X_REG_PA_DAC], f.regs[SX127X_REG_PA_CONFIG], f.regs[SX127X_REG_OCP])
	}
	d.SetTxPowerWithPaBoost(20, false)
	if f.regs[SX127X_REG_PA_CONFIG] != 0x7E {
		t.Errorf("RFO PA_CONFIG=%#x, want 0x7e", f.regs[SX127X_REG_PA_CONFIG])
	}
}

func TestModes(t *testing.T) {
	d, f := newTestDevice(t)
	d.Standby()
	if d.IsTransmitting() {
		t.Error("IsTransmitting() in standby")
	}
	f.regs[SX127X_REG_OP_MODE] = SX127X_OPMODE_LORA | SX127X_OPMODE_CAD
	if d.IsTransmitting() {
		t.Error("IsTransmitting() in CAD mode")
	}
	d.Sleep()
	if mode := f.regs[SX127X_REG_OP_MODE] & SX127X_OPMODE_MASK; mode != SX127X_OPMODE_SLEEP {
		t.Errorf("mode = %d, want sleep", mode)
	}
}

func TestReset(t *testing.T) {
	d, _ := newTestDevice(t)
	d.Reset()
	var rst fakePin
	d = New(&fakeRadio{t: t}, &rst)
	d.Reset()
	if len(rst.history) != 2 || rst.history[0] || !rst.history[1] {
		t.Errorf("reset pin history = %v, want [false true]", rst.history)
	}
}

func TestRadioControl(t *testing.T) {
	var nss fakePin
	var callbacks []func()
	dio := func(cb func()) error {
		callbacks = append(callbacks, cb)
		return nil
	}
	rc := NewRadioControl(&nss, dio, dio)
	rc.Init()
	calls := 0
	rc.SetupInterrupts(func() { calls++ })
	for _, cb := range callbacks {
		cb()
	}
	if calls != 2 {
		t.Errorf("handler called %d times, want 2", calls)
	}
	rc = NewRadioControl(&nss, dio, nil)
	if err := rc.SetupInterrupts(func() {}); err != nil {
		t.Error(err)
	}
	rc.SetNss(false)
	if nss.level {
		t.Error("NSS not low")
	}
}

func TestSetOpModeLoraFromStandby(t *testing.T) {
	d, f := newTestDevice(t)
	d.Standby()
	d.SetOpModeLora()
	if f.regs[SX127X_REG_OP_MODE]&SX127X_OPMODE_LORA == 0 {
		t.Error("LoRa mode not set from standby")
	}
	d.Standby()
	d.SetOpModeFsk()
	if f.regs[SX127X_REG_OP_MODE]&SX127X_OPMODE_LORA != 0 {
		t.Error("FSK mode not set from standby")
	}
}

func TestInterruptHandlerNoSpi(t *testing.T) {
	d, f := newTestDevice(t)
	d.LoraConfig(testConfig())
	f.regs[SX127X_REG_IRQ_FLAGS] = SX127X_IRQ_LORA_RXDONE_MASK
	f.handler()
	if f.regs[SX127X_REG_IRQ_FLAGS] != SX127X_IRQ_LORA_RXDONE_MASK {
		t.Error("interrupt handler used SPI")
	}
	if len(d.radioEventChan) != 0 {
		t.Error("interrupt handler sent an event")
	}
}
