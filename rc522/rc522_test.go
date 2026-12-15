package rc522

import (
	"bytes"
	"errors"
	"testing"
)

// fakeSPI implements drivers.SPI one byte at a time.
type fakeSPI struct {
	transfer func(byte) (byte, error)
}

func (s *fakeSPI) Transfer(b byte) (byte, error) {
	return s.transfer(b)
}

func (s *fakeSPI) Tx(w, r []byte) error {
	n := max(len(w), len(r))
	for i := range n {
		var wb byte
		if i < len(w) {
			wb = w[i]
		}
		rb, err := s.transfer(wb)
		if err != nil {
			return err
		}
		if i < len(r) {
			r[i] = rb
		}
	}
	return nil
}

type machinePin struct {
	onChange func(high bool)
}

func (p machinePin) Set(high bool) {
	if p.onChange != nil {
		p.onChange(high)
	}
}

// fakeCard simulates a MIFARE Classic card with a 4, 7 or 10 byte UID.
type fakeCard struct {
	uid   []byte
	level int // cascade levels already selected
}

// frame returns the 4 UID bytes of cascade level l and its SAK.
func (c *fakeCard) frame(l int) ([]byte, byte) {
	switch len(c.uid) {
	case 4:
		return c.uid, 0x08
	case 7:
		if l == 0 {
			return append([]byte{piccCT}, c.uid[:3]...), 0x04
		}
		return c.uid[3:], 0x08
	default:
		switch l {
		case 0:
			return append([]byte{piccCT}, c.uid[:3]...), 0x04
		case 1:
			return append([]byte{piccCT}, c.uid[3:6]...), 0x04
		}
		return c.uid[6:], 0x08
	}
}

func bit(b []byte, i int) byte { return b[i/8] >> (i % 8) & 1 }

func crcA(data []byte) (byte, byte) {
	crc := uint16(0x6363)
	for _, b := range data {
		b ^= byte(crc)
		b ^= b << 4
		crc = crc>>8 ^ uint16(b)<<8 ^ uint16(b)<<3 ^ uint16(b)>>4
	}
	return byte(crc), byte(crc >> 8)
}

// fakeChip simulates the MFRC522 registers and the cards in range.
type fakeChip struct {
	regs    [64]byte
	fifoBuf [fifoSize]byte
	fifo    []byte
	respBuf [18]byte
	cards   []*fakeCard

	version    byte
	stuckReset bool
	spiErr     error

	authKey     []byte
	authUID     []byte
	authTimeout bool
	lastAuth    [12]byte
	lastAuthN   int
	blocks      map[byte][16]byte
	readNAK     bool
	badReadCRC  bool
	writeNAK    int // 1 = NAK command, 2 = NAK data
	writeACKHi  byte
	writeBlock  byte
	writeState  int
	haltReply   bool
	dropCL2     bool

	selected bool
	started  bool
	reg      byte
	read     bool
}

func newTestChip(cards ...*fakeCard) (*Device, *fakeChip) {
	c := &fakeChip{
		cards:   cards,
		version: 0x92,
		blocks:  make(map[byte][16]byte),
	}
	c.fifo = c.fifoBuf[:0]
	cs := machinePin{onChange: func(high bool) { c.selected = !high; c.started = false }}
	return New(&fakeSPI{transfer: c.Transfer}, cs, machinePin{}), c
}

func newTestDevice(cards ...*fakeCard) *Device {
	d, _ := newTestChip(cards...)
	return d
}

func (c *fakeChip) Transfer(b byte) (byte, error) {
	if c.spiErr != nil {
		return 0, c.spiErr
	}
	if !c.started {
		c.started = true
		c.read = b&0x80 != 0
		c.reg = b >> 1 & 0x3F
		return 0, nil
	}
	if c.read {
		val := c.readReg(c.reg)
		c.read = b&0x80 != 0
		c.reg = b >> 1 & 0x3F
		return val, nil
	}
	c.writeReg(c.reg, b)
	return 0, nil
}

func (c *fakeChip) readReg(reg byte) byte {
	switch reg {
	case regFIFOData:
		if len(c.fifo) == 0 {
			return 0
		}
		v := c.fifo[0]
		c.fifo = c.fifo[1:]
		return v
	case regFIFOLevel:
		return byte(len(c.fifo))
	case regVersion:
		return c.version
	}
	return c.regs[reg]
}

func (c *fakeChip) writeReg(reg, v byte) {
	switch reg {
	case regFIFOData:
		c.fifo = append(c.fifo, v)
	case regFIFOLevel:
		if v&0x80 != 0 {
			c.fifo = c.fifoBuf[:0]
		}
	case regComIrq, regDivIrq:
		c.regs[reg] &^= v
	case regCommand:
		c.regs[reg] = v
		switch v {
		case pcdSoftReset:
			if c.stuckReset {
				c.regs[regCommand] = 1 << 4
			} else {
				c.regs[regCommand] = pcdIdle
			}
		case pcdCalcCRC:
			lsb, msb := crcA(c.fifo)
			c.regs[regCRCResultL], c.regs[regCRCResultH] = lsb, msb
			c.regs[regDivIrq] |= 0x04
			c.fifo = c.fifoBuf[:0]
		case pcdMFAuthent:
			c.authenticate()
		}
	case regBitFraming:
		c.regs[reg] = v
		if v&0x80 != 0 && c.regs[regCommand] == pcdTransceive {
			c.transceive()
		}
	default:
		c.regs[reg] = v
	}
}

func (c *fakeChip) authenticate() {
	c.lastAuthN = copy(c.lastAuth[:], c.fifo)
	c.fifo = c.fifoBuf[:0]
	c.regs[regError] = 0
	if c.authTimeout {
		c.regs[regComIrq] |= 0x01
		return
	}
	c.regs[regComIrq] |= 0x10
	if c.lastAuthN == 12 && bytes.Equal(c.lastAuth[2:8], c.authKey) &&
		(c.authUID == nil || bytes.Equal(c.lastAuth[8:12], c.authUID)) {
		c.regs[regStatus2] |= 0x08
	} else {
		c.regs[regStatus2] &^= 0x08
	}
}

// transceive sends the FIFO to the cards and fills the FIFO with the answer.
func (c *fakeChip) transceive() {
	var txBuf [fifoSize]byte
	tx := txBuf[:copy(txBuf[:], c.fifo)]
	c.fifo = c.fifoBuf[:0]
	c.regs[regError] = 0
	c.regs[regControl] &^= 0x07

	var resp []byte
	switch {
	case c.writeState == 1:
		c.writeState = 0
		if len(tx) == 18 {
			lsb, msb := crcA(tx[:16])
			if tx[16] == lsb && tx[17] == msb {
				c.regs[regControl] |= 4
				if c.writeNAK == 2 {
					c.respBuf[0] = 0x00
				} else {
					var blk [16]byte
					copy(blk[:], tx[:16])
					c.blocks[c.writeBlock] = blk
					c.respBuf[0] = c.writeACKHi | mfACK
				}
				resp = c.respBuf[:1]
			}
		}
	case len(tx) == 1 && (tx[0] == piccREQA || tx[0] == piccWUPA):
		for _, card := range c.cards {
			card.level = 0
		}
		if len(c.cards) > 0 {
			c.respBuf[0], c.respBuf[1] = 0x04, 0x00
			resp = c.respBuf[:2]
		}
		if len(c.cards) > 1 {
			c.regs[regError] |= 0x08
		}
	case len(tx) >= 2 && (tx[0] == piccSEL_CL1 || tx[0] == piccSEL_CL2 || tx[0] == piccSEL_CL3):
		resp = c.selectOrAnticollision(tx)
	case len(tx) == 4 && tx[0] == piccMF_READ:
		if c.readNAK {
			c.regs[regControl] |= 4
			c.respBuf[0] = 0x00
			resp = c.respBuf[:1]
		} else {
			blk := c.blocks[tx[1]]
			lsb, msb := crcA(blk[:])
			if c.badReadCRC {
				msb ^= 0xFF
			}
			copy(c.respBuf[:16], blk[:])
			c.respBuf[16], c.respBuf[17] = lsb, msb
			resp = c.respBuf[:18]
		}
	case len(tx) == 4 && tx[0] == piccMF_WRITE:
		c.regs[regControl] |= 4
		if c.writeNAK == 1 {
			c.respBuf[0] = 0x00
		} else {
			c.writeBlock = tx[1]
			c.writeState = 1
			c.respBuf[0] = c.writeACKHi | mfACK
		}
		resp = c.respBuf[:1]
	case len(tx) == 4 && tx[0] == piccHALT:
		if c.haltReply {
			c.respBuf[0] = 0x00
			resp = c.respBuf[:1]
		}
	}

	if resp == nil {
		c.regs[regComIrq] |= 0x01 // timer
		return
	}
	c.fifo = append(c.fifoBuf[:0], resp...)
	c.regs[regComIrq] |= 0x30
}

func (c *fakeChip) selectOrAnticollision(tx []byte) []byte {
	l := int(tx[0]-piccSEL_CL1) / 2
	if c.dropCL2 && l == 1 {
		return nil
	}
	var candBuf [4]*fakeCard
	cands := candBuf[:0]
	for _, card := range c.cards {
		if card.level == l {
			cands = append(cands, card)
		}
	}

	if tx[1] == 0x70 {
		var resp []byte
		for _, card := range cands {
			f, sak := card.frame(l)
			if bytes.Equal(tx[2:6], f) {
				card.level++
				c.respBuf[0] = sak
				lsb, msb := crcA(c.respBuf[:1])
				c.respBuf[1], c.respBuf[2] = lsb, msb
				resp = c.respBuf[:3]
			}
		}
		return resp
	}

	whole := int(tx[1]>>4) - 2
	txLastBits := int(tx[1] & 0x0F)
	known := whole*8 + txLastBits

	var frameBuf [4][5]byte
	frames := frameBuf[:0]
	for _, card := range cands {
		f, _ := card.frame(l)
		var fb [5]byte
		copy(fb[:4], f)
		fb[4] = f[0] ^ f[1] ^ f[2] ^ f[3]
		match := true
		for i := 0; i < known; i++ {
			if bit(fb[:], i) != bit(tx[2:], i) {
				match = false
			}
		}
		if match {
			frames = append(frames, fb)
		}
	}
	if len(frames) == 0 {
		return nil
	}

	// Cards answer at the same time so the bits are ORed together.
	c.respBuf = [18]byte{}
	out := c.respBuf[:5]
	collPos := 0
	for i := known; i < 40; i++ {
		var v byte
		differ := false
		for j := range frames {
			v |= bit(frames[j][:], i)
			differ = differ || bit(frames[j][:], i) != bit(frames[0][:], i)
		}
		if collPos == 0 && differ {
			collPos = i + 1
		}
		if collPos == 0 || i < collPos {
			out[i/8] |= v << (i % 8)
		}
	}
	// Bits before known are not received. The first byte is aligned to them.
	out = out[whole:]
	out[0] &= 0xFF << txLastBits

	if collPos != 0 {
		c.regs[regError] |= 0x08
		if collPos > 32 {
			c.regs[regColl] = 0x20 // CollPosNotValid
		} else {
			c.regs[regColl] = byte(collPos) & 0x1F
		}
	}
	return out
}

func TestConfigure(t *testing.T) {
	d, chip := newTestChip()
	if !d.Connected() {
		t.Fatal("Connected() = false, want true")
	}
	if err := d.Configure(DefaultConfig()); err != nil {
		t.Fatalf("Configure() error: %v", err)
	}
	if chip.regs[regTxControl]&0x03 != 0x03 {
		t.Errorf("antenna not enabled: TxControl = 0x%02x", chip.regs[regTxControl])
	}
	if got, err := d.GetAntennaGain(); err != nil || got != Gain33dB {
		t.Errorf("GetAntennaGain() = 0x%02x, %v, want 0x%02x", got, err, Gain33dB)
	}

	// Custom gain in Config.
	if err := d.Configure(Config{Gain: Gain48dB}); err != nil {
		t.Fatalf("Configure(Gain48dB) error: %v", err)
	}
	if got, err := d.GetAntennaGain(); err != nil || got != Gain48dB {
		t.Errorf("GetAntennaGain() = 0x%02x, %v, want 0x%02x", got, err, Gain48dB)
	}

	// Zero Gain in Config applies the reset default Gain33dB even if regRFCfg was modified.
	chip.regs[regRFCfg] = byte(Gain48dB)
	if err := d.Configure(Config{}); err != nil {
		t.Fatalf("Configure(Config{}) error: %v", err)
	}
	if got, err := d.GetAntennaGain(); err != nil || got != Gain33dB {
		t.Errorf("GetAntennaGain() = 0x%02x, %v, want 0x%02x", got, err, Gain33dB)
	}

	// Invalid Config is rejected by Validate and Configure.
	badCfg := Config{Gain: 0x02 << 4}
	if err := badCfg.Validate(); err != ErrInvalidConfig {
		t.Errorf("Validate(bad) = %v, want %v", err, ErrInvalidConfig)
	}
	if err := d.Configure(badCfg); err != ErrInvalidConfig {
		t.Errorf("Configure(bad) = %v, want %v", err, ErrInvalidConfig)
	}

	// nil reset pin should not panic.
	dNilReset := New(&fakeSPI{transfer: chip.Transfer}, machinePin{onChange: func(high bool) { chip.selected = !high; chip.started = false }}, nil)
	if err := dNilReset.Configure(Config{}); err != nil {
		t.Fatalf("Configure() with nil reset error: %v", err)
	}

	// Invalid version register reports not connected and returns ErrNoDevice.
	for _, ver := range []byte{0x00, 0xFF} {
		chip.version = ver
		if d.Connected() {
			t.Errorf("Connected() with version 0x%02x = true, want false", ver)
		}
		if err := d.Configure(Config{}); err != ErrNoDevice {
			t.Errorf("Configure() with version 0x%02x = %v, want %v", ver, err, ErrNoDevice)
		}
	}

	// Stuck PowerDown bit returns ErrReadTimeout.
	chip.version = 0x92
	chip.stuckReset = true
	if err := d.Configure(Config{}); err != ErrReadTimeout {
		t.Errorf("Configure() with stuck reset = %v, want %v", err, ErrReadTimeout)
	}
}

func TestAntennaAndGain(t *testing.T) {
	d, chip := newTestChip()

	if err := d.AntennaOn(); err != nil {
		t.Fatalf("AntennaOn() error: %v", err)
	}
	if chip.regs[regTxControl]&0x03 != 0x03 {
		t.Fatalf("TxControl = 0x%02x, want low 2 bits set", chip.regs[regTxControl])
	}
	if err := d.AntennaOff(); err != nil {
		t.Fatalf("AntennaOff() error: %v", err)
	}
	if chip.regs[regTxControl]&0x03 != 0 {
		t.Fatalf("TxControl = 0x%02x, want low 2 bits clear", chip.regs[regTxControl])
	}

	for _, want := range []Gain{Gain48dB, Gain33dB, Gain18dB} {
		if err := d.SetAntennaGain(want); err != nil {
			t.Fatalf("SetAntennaGain(0x%02x) error: %v", want, err)
		}
		got, err := d.GetAntennaGain()
		if err != nil {
			t.Fatalf("GetAntennaGain() error: %v", err)
		}
		if got != want {
			t.Errorf("GetAntennaGain() = 0x%02x, want 0x%02x", got, want)
		}
	}
	if err := d.SetAntennaGain(0x02 << 4); err != ErrInvalidConfig {
		t.Errorf("SetAntennaGain(invalid) = %v, want %v", err, ErrInvalidConfig)
	}
}

func TestAuthenticateAndStopCrypto(t *testing.T) {
	d, chip := newTestChip()
	key := []byte{0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF}
	uid7 := []byte{0x04, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66}
	chip.authKey = key
	chip.authUID = uid7[3:]

	if err := d.Authenticate(AuthKeyA, 4, key, uid7); err != nil {
		t.Fatalf("Authenticate() error: %v", err)
	}
	if chip.regs[regStatus2]&0x08 == 0 {
		t.Fatalf("Status2 Crypto1On bit not set")
	}

	if err := d.StopCrypto(); err != nil {
		t.Fatalf("StopCrypto() error: %v", err)
	}
	if chip.regs[regStatus2]&0x08 != 0 {
		t.Fatalf("Status2 Crypto1On bit still set after StopCrypto")
	}

	// Wrong key fails.
	badKey := []byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x00}
	if err := d.Authenticate(AuthKeyA, 4, badKey, uid7); err != ErrAuthFailed {
		t.Errorf("Authenticate(badKey) = %v, want %v", err, ErrAuthFailed)
	}

	// Short key or UID fails.
	if err := d.Authenticate(AuthKeyA, 4, key[:5], uid7); err != ErrAuthFailed {
		t.Errorf("Authenticate(short key) = %v, want %v", err, ErrAuthFailed)
	}
	if err := d.Authenticate(AuthKeyA, 4, key, uid7[:3]); err != ErrAuthFailed {
		t.Errorf("Authenticate(short uid) = %v, want %v", err, ErrAuthFailed)
	}

	// Timeout is returned directly instead of being masked as ErrAuthFailed.
	chip.authTimeout = true
	if err := d.Authenticate(AuthKeyA, 4, key, uid7); err != ErrReadTimeout {
		t.Errorf("Authenticate(timeout) = %v, want %v", err, ErrReadTimeout)
	}
	chip.authTimeout = false

	// Transport errors are propagated instead of masked as ErrAuthFailed.
	busErr := errors.New("spi fault")
	chip.spiErr = busErr
	if err := d.Authenticate(AuthKeyA, 4, key, uid7); err != busErr {
		t.Errorf("Authenticate(spi fault) = %v, want %v", err, busErr)
	}
}

func TestReadWriteBlock(t *testing.T) {
	d, chip := newTestChip()
	want := []byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}

	if err := d.WriteBlock(4, want); err != nil {
		t.Fatalf("WriteBlock() error: %v", err)
	}

	got, err := d.ReadBlock(4)
	if err != nil {
		t.Fatalf("ReadBlock() error: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("ReadBlock() = %x, want %x", got, want)
	}

	// ReadBlock NAK.
	chip.readNAK = true
	if _, err := d.ReadBlock(4); err != ErrNAK {
		t.Errorf("ReadBlock(NAK) = %v, want %v", err, ErrNAK)
	}
	chip.readNAK = false

	// ReadBlock CRC error.
	chip.badReadCRC = true
	if _, err := d.ReadBlock(4); err != ErrCRC {
		t.Errorf("ReadBlock(badCRC) = %v, want %v", err, ErrCRC)
	}
	chip.badReadCRC = false

	// WriteBlock wrong length.
	if err := d.WriteBlock(4, want[:8]); err != ErrWrite {
		t.Errorf("WriteBlock(short) = %v, want %v", err, ErrWrite)
	}

	// WriteBlock NAK on command and data phases.
	chip.writeNAK = 1
	if err := d.WriteBlock(4, want); err != ErrNAK {
		t.Errorf("WriteBlock(NAK cmd) = %v, want %v", err, ErrNAK)
	}
	chip.writeNAK = 2
	if err := d.WriteBlock(4, want); err != ErrNAK {
		t.Errorf("WriteBlock(NAK data) = %v, want %v", err, ErrNAK)
	}

	// High nibble bits in a 4 bit ACK are ignored.
	chip.writeNAK = 0
	chip.writeACKHi = 0xF0
	if err := d.WriteBlock(4, want); err != nil {
		t.Errorf("WriteBlock(ACK with high nibble) error: %v", err)
	}
	chip.writeACKHi = 0
}

func TestHaltA(t *testing.T) {
	d, chip := newTestChip()
	if err := d.HaltA(); err != nil {
		t.Errorf("HaltA() error: %v", err)
	}
	chip.haltReply = true
	if err := d.HaltA(); err != ErrRead {
		t.Errorf("HaltA() with reply = %v, want %v", err, ErrRead)
	}
}

func TestReadUID(t *testing.T) {
	uid4a := []byte{0x12, 0x34, 0x56, 0x78}
	uid4b := []byte{0x12, 0x34, 0x57, 0x01}
	uid4c := []byte{0x92, 0x00, 0x00, 0x00}
	uid7 := []byte{0x04, 0xAA, 0xBB, 0xCC, 0xDD, 0xEE, 0xFF}
	uid7b := []byte{0x04, 0xAA, 0xBB, 0xCC, 0xDD, 0xEF, 0x00}
	uid10 := []byte{0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88, 0x99, 0xAA}

	tests := []struct {
		name  string
		cards [][]byte
		want  []byte
	}{
		{"4 byte", [][]byte{uid4a}, uid4a},
		{"7 byte", [][]byte{uid7}, uid7},
		{"10 byte", [][]byte{uid10}, uid10},
		// The card with a 1 at the first differing bit wins.
		{"two 4 byte", [][]byte{uid4a, uid4b}, uid4b},
		{"two 4 byte, first bit", [][]byte{uid4a, uid4c}, uid4c},
		{"three 4 byte", [][]byte{uid4a, uid4b, uid4c}, uid4c},
		{"two 7 byte", [][]byte{uid7, uid7b}, uid7b},
		// Bits are sent LSB first so 0x12 beats 0x88 at bit 1.
		{"4 and 7 byte", [][]byte{uid4a, uid7}, uid4a},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var cards []*fakeCard
			for _, u := range tt.cards {
				cards = append(cards, &fakeCard{uid: u})
			}
			d := newTestDevice(cards...)
			if ok, err := d.Request(); !ok || err != nil {
				t.Fatalf("Request() = %v, %v", ok, err)
			}
			got, err := d.ReadUID()
			if err != nil {
				t.Fatalf("ReadUID() error: %v", err)
			}
			if !bytes.Equal(got, tt.want) {
				t.Errorf("ReadUID() = %x, want %x", got, tt.want)
			}
		})
	}
}

func TestNoCard(t *testing.T) {
	d := newTestDevice()
	if ok, err := d.Request(); ok || err != nil {
		t.Errorf("Request() = %v, %v, want false, nil", ok, err)
	}
	if _, err := d.ReadUID(); err != ErrNoTag {
		t.Errorf("ReadUID() error = %v, want %v", err, ErrNoTag)
	}

	// Timeout after CL1 is returned as ErrReadTimeout, not ErrNoTag.
	d2, chip := newTestChip(&fakeCard{uid: []byte{0x04, 0xAA, 0xBB, 0xCC, 0xDD, 0xEE, 0xFF}})
	chip.dropCL2 = true
	if ok, err := d2.Request(); !ok || err != nil {
		t.Fatalf("Request() = %v, %v", ok, err)
	}
	if _, err := d2.ReadUID(); err != ErrReadTimeout {
		t.Errorf("ReadUID(CL2 timeout) error = %v, want %v", err, ErrReadTimeout)
	}
}

func TestNoAllocations(t *testing.T) {
	uid := []byte{0x12, 0x34, 0x56, 0x78}
	key := []byte{0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF}
	data := []byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}
	d, chip := newTestChip(&fakeCard{uid: uid})
	chip.authKey = key
	chip.authUID = uid

	allocs := testing.AllocsPerRun(10, func() {
		if ok, err := d.Wakeup(); !ok || err != nil {
			t.Fatal(ok, err)
		}
		gotUID, err := d.ReadUID()
		if err != nil {
			t.Fatal(err)
		}
		if err := d.Authenticate(AuthKeyA, 4, key, gotUID); err != nil {
			t.Fatal(err)
		}
		if err := d.WriteBlock(4, data); err != nil {
			t.Fatal(err)
		}
		if _, err := d.ReadBlock(4); err != nil {
			t.Fatal(err)
		}
		if err := d.HaltA(); err != nil {
			t.Fatal(err)
		}
		if err := d.StopCrypto(); err != nil {
			t.Fatal(err)
		}
	})
	if allocs != 0 {
		t.Errorf("got %v allocs/run, want 0", allocs)
	}
}
