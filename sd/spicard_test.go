package sd

import (
	"bytes"
	"encoding/binary"
	"errors"
	"slices"
	"testing"
)

type fakeSPI struct {
	out  []byte
	sent []byte
}

func (f *fakeSPI) Transfer(b byte) (byte, error) {
	f.sent = append(f.sent, b)
	if len(f.out) == 0 {
		return 0xff, nil
	}
	r := f.out[0]
	f.out = f.out[1:]
	return r, nil
}

func (f *fakeSPI) Tx(w, r []byte) error {
	if len(w) > 0 && len(r) > 0 && &w[0] == &r[0] {
		return errors.New("w and r share a buffer")
	}
	for i := range r {
		var b byte = 0
		if w != nil {
			b = w[i]
		}
		r[i], _ = f.Transfer(b)
	}
	return nil
}

func TestReadDataSendsOnes(t *testing.T) {
	want := make([]byte, 100)
	for i := range want {
		want[i] = byte(i)
	}
	bus := &fakeSPI{out: append([]byte{tokSTART_BLOCK}, want...)}
	card := NewSPICard(bus, func(bool) {})
	got := make([]byte, len(want))
	if err := card.read_data(got); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("got %x, want %x", got, want)
	}
	for i, b := range bus.sent {
		if b != 0xff {
			t.Fatalf("byte %d sent as %#x, want 0xff", i, b)
		}
	}
}

// simCard emulates the SPI side of an SD card for [SPICard] tests.
type simCard struct {
	csd      []byte
	sd1      bool // SD 1.x card, rejects CMD8.
	sdhc     bool // Block addressed card.
	r16      byte // R1 response to CMD16.
	blocklen int
	mem      map[int64]byte
	cmds     []simCmd
	cmd      []byte
	out      []byte
	app      bool
	wr       bool // Waiting for write data tokens.
	wrMulti  bool
	wrAddr   int64
	wrBuf    []byte
}

type simCmd struct {
	idx byte
	arg uint32
}

// newSimCard returns a card in the power on state. Its block length is 512 bytes,
// see SD Physical Layer Spec 9.10 table 4-24 page 103.
func newSimCard(csd []byte, sdhc bool) *simCard {
	return &simCard{csd: csd, sdhc: sdhc, blocklen: 512, mem: map[int64]byte{}}
}

// simByte is the content of the card at byte address a unless written.
func simByte(a int64) byte { return byte(a>>9)*31 + byte(a) }

func (c *simCard) at(a int64) byte {
	if b, ok := c.mem[a]; ok {
		return b
	}
	return simByte(a)
}

func (c *simCard) Transfer(b byte) (byte, error) {
	switch {
	case c.wrBuf != nil:
		c.wrBuf = append(c.wrBuf, b)
		if len(c.wrBuf) == c.blocklen+2 {
			for i, v := range c.wrBuf[:c.blocklen] {
				c.mem[c.wrAddr+int64(i)] = v
			}
			c.wrAddr += int64(c.blocklen)
			c.wrBuf = nil
			c.wr = c.wrMulti
			c.out = append(c.out, 0x05) // Data accepted.
		}
		return 0xff, nil
	case c.wr && (b == tokSTART_BLOCK || b == tokWRITE_MULT):
		c.wrBuf = []byte{}
		return 0xff, nil
	case c.wr && b == tokSTOP_TRAN:
		c.wr = false
		return 0xff, nil
	case len(c.cmd) > 0 || b&0xc0 == 0x40:
		c.cmd = append(c.cmd, b)
		if len(c.cmd) == 6 {
			c.handle(c.cmd[0]&0x3f, binary.BigEndian.Uint32(c.cmd[1:5]))
			c.cmd = c.cmd[:0]
		}
		return 0xff, nil
	case len(c.out) > 0:
		r := c.out[0]
		c.out = c.out[1:]
		return r, nil
	}
	return 0xff, nil
}

func (c *simCard) Tx(w, r []byte) error {
	for i := range max(len(w), len(r)) {
		b := byte(0xff)
		if w != nil {
			b = w[i]
		}
		got, _ := c.Transfer(b)
		if r != nil {
			r[i] = got
		}
	}
	return nil
}

func (c *simCard) addr(arg uint32) int64 {
	if c.sdhc {
		return int64(arg) * 512
	}
	return int64(arg)
}

func (c *simCard) handle(idx byte, arg uint32) {
	c.cmds = append(c.cmds, simCmd{idx, arg})
	app := c.app
	c.app = false
	c.out = append(c.out, 0xff) // Ncr.
	switch {
	case idx == 0 || idx == 59:
		c.out = append(c.out, _R1_IDLE_STATE)
	case idx == 8 && c.sd1:
		c.out = append(c.out, _R1_IDLE_STATE|_R1_ILLEGAL_COMMAND)
	case idx == 8:
		c.out = append(c.out, _R1_IDLE_STATE, 0, 0, 1, 0xaa)
	case idx == 55:
		c.app = true
		c.out = append(c.out, 0)
	case idx == 41 && app:
		c.out = append(c.out, 0)
	case idx == 58:
		ocr := byte(0x80)
		if c.sdhc {
			ocr |= 0x40
		}
		c.out = append(c.out, 0, ocr, 0xff, 0x80, 0)
	case idx == 9 || idx == 10:
		reg := c.csd
		if idx == 10 {
			cid := []byte("\x03SDSIM10\x10\x00\x00\x00\x01\x01\x50")
			reg = append(cid, crc7noshift(cid)|1)
		}
		c.out = append(c.out, 0, tokSTART_BLOCK)
		c.out = append(c.out, reg...)
		c.out = append(c.out, 0, 0)
	case idx == 16:
		if c.r16 == 0 {
			c.blocklen = int(arg)
		}
		c.out = append(c.out, c.r16)
	case idx == 17:
		c.out = append(c.out, 0, tokSTART_BLOCK)
		a := c.addr(arg)
		for i := range c.blocklen {
			c.out = append(c.out, c.at(a+int64(i)))
		}
		c.out = append(c.out, 0, 0)
	case idx == 24 || idx == 25:
		c.wr, c.wrMulti, c.wrAddr = true, idx == 25, c.addr(arg)
		c.out = append(c.out, 0)
	case idx == 12:
		c.out = append(c.out, 0xff, 0)
	case idx == 13:
		c.out = append(c.out, 0, 0)
	default:
		c.out = append(c.out, _R1_ILLEGAL_COMMAND)
	}
}

func (c *simCard) args(idx byte) (args []uint32) {
	for _, cmd := range c.cmds {
		if cmd.idx == idx {
			args = append(args, cmd.arg)
		}
	}
	return args
}

// csdv1Bytes returns a CSD v1 register with the given capacity fields.
func csdv1Bytes(readBlLen uint8, csize uint16, csizeMult uint8) []byte {
	b := make([]byte, 15)
	b[1], b[3], b[4] = 0x26, 0x32, 0x5f
	b[5] = 0x50 | readBlLen
	b[6] = 0x80 | byte(csize>>10)&0b11
	b[7] = byte(csize >> 2)
	b[8] = byte(csize << 6)
	b[9] = csizeMult >> 1 & 0b11
	b[10] = csizeMult << 7
	b[12] = readBlLen >> 2
	b[13] = readBlLen << 6
	return append(b, crc7noshift(b)|1)
}

func initSim(t *testing.T, sim *simCard) *SPICard {
	t.Helper()
	card := NewSPICard(sim, func(bool) {})
	if err := card.Init(); err != nil {
		t.Fatal("Init:", err)
	}
	return card
}

// checkBlocks writes blocks with single and multi block commands and reads them back
// with both, starting past block 0 so that block and byte addresses differ.
func checkBlocks(t *testing.T, card *SPICard, sim *simCard) {
	t.Helper()
	want := make([]byte, 6*512)
	for i := range want {
		want[i] = simByte(4*512 + int64(i))
	}
	for i := 512; i < 4*512; i++ {
		want[i] = byte(i * 7)
	}
	if _, err := card.WriteBlocks(want[512:2*512], 5); err != nil {
		t.Fatal(err)
	}
	if _, err := card.WriteBlocks(want[2*512:4*512], 6); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, len(want))
	if _, err := card.ReadBlocks(got[:512], 4); err != nil {
		t.Fatal(err)
	}
	if _, err := card.ReadBlocks(got[512:], 5); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("SDHC=%v read back mismatch, CMD17 args %v, CMD24 args %v, CMD25 args %v",
			sim.sdhc, sim.args(17), sim.args(24), sim.args(25))
	}
}

func TestBlockAddressing(t *testing.T) {
	for _, sim := range []*simCard{
		newSimCard(csdv1Bytes(9, 3815, 7), false),
		newSimCard(csdv2Bytes(0x01FFFF), true),
	} {
		checkBlocks(t, initSim(t, sim), sim)
	}
}

func TestSDSC1024ByteReadBlockLen(t *testing.T) {
	// 2 GB card as seen by a card reader, 3907584 sectors of 512 bytes.
	sim := newSimCard(csdv1Bytes(10, 3815, 7), false)
	card := initSim(t, sim)
	if got := card.NumberOfBlocks(); got != 3907584 {
		t.Errorf("NumberOfBlocks %d, want 3907584", got)
	}
	if got := card.BlockSize(); got != 512 {
		t.Errorf("BlockSize %d, want 512", got)
	}
	checkBlocks(t, card, sim)
}

func TestNewBlockDeviceBlockSize(t *testing.T) {
	// The CSD of a 2 GB card has READ_BL_LEN 1024, but the card transfers 512 byte blocks.
	card := initSim(t, newSimCard(csdv1Bytes(10, 3815, 7), false))
	csd := card.CSD()
	for _, numBlocks := range []int64{csd.NumberOfBlocks(), card.NumberOfBlocks()} {
		if _, err := NewBlockDevice(card, csd.ReadBlockLen(), numBlocks); err != errBlockSize {
			t.Errorf("READ_BL_LEN 1024 as block size, %d blocks: got error %v, want %v", numBlocks, err, errBlockSize)
		}
	}

	for _, sim := range []*simCard{
		newSimCard(csdv1Bytes(9, 3815, 7), false),
		newSimCard(csdv1Bytes(10, 3815, 7), false),
		newSimCard(csdv2Bytes(0x01FFFF), true),
	} {
		card := initSim(t, sim)
		bd, err := NewBlockDevice(card, card.BlockSize(), card.NumberOfBlocks())
		if err != nil {
			t.Fatal(err)
		}
		csd := card.CSD()
		if got := bd.Size(); got != csd.DeviceCapacity() {
			t.Errorf("Size %d, want %d", got, csd.DeviceCapacity())
		}
		a, b := bytes.Repeat([]byte{0xaa}, 1024), bytes.Repeat([]byte{0xbb}, 1024)
		if _, err := bd.WriteAt(a, 1024); err != nil {
			t.Fatal(err)
		}
		if _, err := bd.WriteAt(b, 2048); err != nil {
			t.Fatal(err)
		}
		got := make([]byte, 2048)
		if _, err := bd.ReadAt(got, 1024); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, append(a, b...)) {
			t.Errorf("SDHC=%v second write changed the first", sim.sdhc)
		}
	}
}

func TestSetBlockLen(t *testing.T) {
	sd1 := newSimCard(csdv1Bytes(10, 3815, 7), false)
	sd1.sd1 = true
	for _, tc := range []struct {
		sim  *simCard
		want []uint32
	}{
		{newSimCard(csdv1Bytes(10, 3815, 7), false), []uint32{512}},
		{sd1, []uint32{512}},
		{newSimCard(csdv2Bytes(0x01FFFF), true), nil},
	} {
		initSim(t, tc.sim)
		if got := tc.sim.args(16); !slices.Equal(got, tc.want) {
			t.Errorf("SD1=%v SDHC=%v CMD16 args %v, want %v", tc.sim.sd1, tc.sim.sdhc, got, tc.want)
		}
	}

	sim := newSimCard(csdv1Bytes(10, 3815, 7), false)
	sim.r16 = _R1_PARAMETER_ERROR
	if err := NewSPICard(sim, func(bool) {}).Init(); err == nil {
		t.Error("Init succeeded after CMD16 error")
	}
}
