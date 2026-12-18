package checksum

import (
	"math/rand/v2"
	"testing"
)

var check123456789 = []byte("123456789")

// TestRevEngVectors checks standard CRC RevEng catalogue values for "123456789".
// https://reveng.sourceforge.io/crc-catalogue/
func TestRevEngVectors(t *testing.T) {
	// CRC-7/MMC: width=7 poly=0x09 init=0x00 refin=false refout=false xorout=0x00 check=0x75
	if got := CRC7(check123456789); got != 0x75 {
		t.Errorf("CRC7(\"123456789\") = 0x%02x, want 0x75", got)
	}
	// CRC-8/SMBUS: width=8 poly=0x07 init=0x00 check=0xf4
	if got := CRC8(0x07, 0x00, check123456789); got != 0xF4 {
		t.Errorf("CRC8/SMBUS(\"123456789\") = 0x%02x, want 0xf4", got)
	}
	// CRC-8/NRSC-5 / Sensirion: width=8 poly=0x31 init=0xff check=0xf7
	if got := CRC8Sensirion(check123456789); got != 0xF7 {
		t.Errorf("CRC8Sensirion(\"123456789\") = 0x%02x, want 0xf7", got)
	}
	// CRC-8/MAXIM-DOW: width=8 poly=0x31(ref 0x8c) init=0x00 refin=true refout=true check=0xa1
	if got := CRC8OneWire(check123456789); got != 0xA1 {
		t.Errorf("CRC8OneWire(\"123456789\") = 0x%02x, want 0xa1", got)
	}
	// CRC-16/XMODEM: width=16 poly=0x1021 init=0x0000 check=0x31c3
	if got := CRC16XMODEM(check123456789); got != 0x31C3 {
		t.Errorf("CRC16XMODEM(\"123456789\") = 0x%04x, want 0x31c3", got)
	}
	// CRC-16/IBM-3740 (CCITT-FALSE): width=16 poly=0x1021 init=0xffff check=0x29b1
	if got := CRC16(0x1021, 0xFFFF, check123456789); got != 0x29B1 {
		t.Errorf("CRC16/IBM-3740(\"123456789\") = 0x%04x, want 0x29b1", got)
	}
}

func TestCRC7SDVectors(t *testing.T) {
	// SD Physical Layer Simplified Specification section 4.5 examples.
	tests := []struct {
		name string
		data []byte
		want uint8
	}{
		{"CMD0", []byte{0x40, 0x00, 0x00, 0x00, 0x00}, 0b1001010},
		{"CMD17", []byte{0x51, 0x00, 0x00, 0x00, 0x00}, 0b0101010},
		{"CMD17 resp", []byte{0x11, 0x00, 0x00, 0x09, 0x00}, 0b0110011},
		{"CMD8", []byte{0x48, 0x00, 0x00, 0x01, 0xAA}, 0x87 >> 1},
		{"CSD 8GB", []byte{64, 14, 0, 50, 83, 89, 0, 0, 60, 1, 127, 128, 10, 64, 0}, 0b1110010},
	}
	for _, tc := range tests {
		if got := CRC7(tc.data); got != tc.want {
			t.Errorf("%s: CRC7 = 0x%02x, want 0x%02x", tc.name, got, tc.want)
		}
	}
	// SD command framing: CRC7(data)<<1 | 1.
	if got := CRC7([]byte{0x40, 0, 0, 0, 0})<<1 | 1; got != 0x95 {
		t.Errorf("CMD0 byte = 0x%02x, want 0x95", got)
	}
	if got := CRC7([]byte{0x48, 0, 0, 0x01, 0xAA})<<1 | 1; got != 0x87 {
		t.Errorf("CMD8 byte = 0x%02x, want 0x87", got)
	}
}

func TestCRC8SensirionVectors(t *testing.T) {
	// Sensirion datasheets (SHT3x / SCD30 / SCD4x): 0xBEEF -> 0x92.
	if got := CRC8Sensirion([]byte{0xBE, 0xEF}); got != 0x92 {
		t.Errorf("CRC8Sensirion(0xBEEF) = 0x%02x, want 0x92", got)
	}
	// Appending the CRC yields 0x00.
	if got := CRC8Sensirion([]byte{0xBE, 0xEF, 0x92}); got != 0x00 {
		t.Errorf("CRC8Sensirion(0xBEEF92) = 0x%02x, want 0x00", got)
	}
	// Empty slice returns init value.
	if got := CRC8Sensirion(nil); got != 0xFF {
		t.Errorf("CRC8Sensirion(nil) = 0x%02x, want 0xFF", got)
	}
}

func TestCRC8OneWireVectors(t *testing.T) {
	// Maxim AN27 / DS18B20 ROM example: 02 1C B8 01 00 00 00 -> CRC 0xA2.
	rom := []byte{0x02, 0x1C, 0xB8, 0x01, 0x00, 0x00, 0x00}
	if got := CRC8OneWire(rom); got != 0xA2 {
		t.Errorf("CRC8OneWire(rom) = 0x%02x, want 0xA2", got)
	}
	if got := CRC8OneWire(append(rom, 0xA2)); got != 0x00 {
		t.Errorf("CRC8OneWire(rom+crc) = 0x%02x, want 0x00", got)
	}
}

func TestCRC8TMCVectors(t *testing.T) {
	// TMC2209 datasheet section 4.1 read request for GCONF (reg 0x00, node 0x00):
	// sync=0x05, node=0x00, reg=0x00 -> CRC 0x48.
	if got := CRC8TMC([]byte{0x05, 0x00, 0x00}); got != 0x48 {
		t.Errorf("CRC8TMC(read GCONF) = 0x%02x, want 0x48", got)
	}
	// TMC2209 read request for IFCNT (reg 0x02, node 0x00): 05 00 02 -> 0x8F.
	if got := CRC8TMC([]byte{0x05, 0x00, 0x02}); got != 0x8F {
		t.Errorf("CRC8TMC(read IFCNT) = 0x%02x, want 0x8F", got)
	}
	// Write datagram: sync=0x05, node=0x00, reg=0x80 (write GCONF), val=0x00000001 -> 0xC0.
	if got := CRC8TMC([]byte{0x05, 0x00, 0x80, 0x00, 0x00, 0x00, 0x01}); got != 0xC0 {
		t.Errorf("CRC8TMC(write GCONF) = 0x%02x, want 0xC0", got)
	}
}

func TestCRC16Vectors(t *testing.T) {
	// rtl8720dn eRPC CRC16 uses poly=0x1021, init=0xEF4A.
	// Matches table-based computation in rtl8720dn/crc16.go.
	if got := CRC16(0x1021, 0xEF4A, nil); got != 0xEF4A {
		t.Errorf("CRC16(eRPC, nil) = 0x%04x, want 0xEF4A", got)
	}
	if got := CRC16(0x1021, 0xEF4A, check123456789); got != 0x89AC {
		t.Errorf("CRC16(eRPC, \"123456789\") = 0x%04x, want 0x89AC", got)
	}
}

func TestXORVectors(t *testing.T) {
	// NMEA 0183: "$GPGLL,3751.65,S,14507.36,E*77" -> body between '$' and '*' has XOR 0x77.
	nmea := "GPGLL,3751.65,S,14507.36,E"
	if got := XOR(nmea); got != 0x77 {
		t.Errorf("XOR(string) = 0x%02x, want 0x77", got)
	}
	if got := XOR([]byte(nmea)); got != 0x77 {
		t.Errorf("XOR([]byte) = 0x%02x, want 0x77", got)
	}
	if got := XOR(""); got != 0 {
		t.Errorf("XOR(\"\") = 0x%02x, want 0x00", got)
	}
}

func TestSum8AndTwosComplement8(t *testing.T) {
	// DHT22 example frame: 0x02, 0x8C, 0x01, 0x5F -> checksum 0xEE.
	dht := []byte{0x02, 0x8C, 0x01, 0x5F}
	if got := Sum8(dht); got != 0xEE {
		t.Errorf("Sum8(dht) = 0x%02x, want 0xEE", got)
	}

	// MH-Z16/MH-Z19 NDIR commands from ndir/ndir.go: bytes 1..7 -> byte 8.
	ndirCmds := [][]byte{
		{0xFF, 0x01, 0x86, 0x00, 0x00, 0x00, 0x00, 0x00, 0x79},
		{0xFF, 0x01, 0x9C, 0x00, 0x00, 0x00, 0x00, 0x00, 0x63},
		{0xFF, 0x01, 0x87, 0x00, 0x00, 0x00, 0x00, 0x00, 0x78},
		{0xFF, 0x01, 0x79, 0xA0, 0x00, 0x00, 0x00, 0x00, 0xE6},
		{0xFF, 0x01, 0x79, 0x00, 0x00, 0x00, 0x00, 0x00, 0x86},
	}
	for i, cmd := range ndirCmds {
		if got := TwosComplement8(cmd[1:8]); got != cmd[8] {
			t.Errorf("ndir[%d]: TwosComplement8 = 0x%02x, want 0x%02x", i, got, cmd[8])
		}
		// Sum of bytes 1..8 mod 256 is 0, so sum of bytes 0..8 (with 0xFF header) is 0xFF.
		if got := Sum8(cmd); got != 0xFF {
			t.Errorf("ndir[%d]: Sum8(full) = 0x%02x, want 0xFF", i, got)
		}
	}
}

func TestFletcher8UBX(t *testing.T) {
	// u-blox UBX-CFG-MSG for GGA: class=0x06 id=0x01 len=0x0003 payload=0xF0,0x00,0x01.
	// ckA = 0x06+0x01+0x03+0x00+0xF0+0x00+0x01 = 0xFB
	// ckB = 0x06+0x07+0x0A+0x0A+0xFA+0xFA+0xFB = 0x10 (mod 256)
	ckA, ckB := Fletcher8UBX([]byte{0x06, 0x01, 0x03, 0x00, 0xF0, 0x00, 0x01})
	if ckA != 0xFB || ckB != 0x10 {
		t.Errorf("Fletcher8UBX = (0x%02x, 0x%02x), want (0xFB, 0x10)", ckA, ckB)
	}
	// UBX-ACK-ACK for CFG-NAV5 (class=0x05 id=0x01 len=0x0002 payload=0x06,0x24).
	ckA, ckB = Fletcher8UBX([]byte{0x05, 0x01, 0x02, 0x00, 0x06, 0x24})
	if ckA != 0x32 || ckB != 0x5B {
		t.Errorf("Fletcher8UBX(ACK) = (0x%02x, 0x%02x), want (0x32, 0x5B)", ckA, ckB)
	}
}

// TestAgainstTableReferences checks tableless functions against reference
// table implementations on random inputs.
func TestAgainstTableReferences(t *testing.T) {
	// Reference nibble table from onewire/onewire.go.
	onewireRef := func(buf []byte) uint8 {
		tbl := [...]uint8{
			0x00, 0x5E, 0xBC, 0xE2, 0x61, 0x3F, 0xDD, 0x83,
			0xC2, 0x9C, 0x7E, 0x20, 0xA3, 0xFD, 0x1F, 0x41,
			0x00, 0x9D, 0x23, 0xBE, 0x46, 0xDB, 0x65, 0xF8,
			0x8C, 0x11, 0xAF, 0x32, 0xCA, 0x57, 0xE9, 0x74,
		}
		var crc uint8
		for _, b := range buf {
			crc ^= b
			crc = tbl[crc&0x0F] ^ tbl[16+(crc>>4)]
		}
		return crc
	}

	// Build 256-entry reference table for CRC-16 poly 0x1021.
	var crc16Table [256]uint16
	for i := range crc16Table {
		c := uint16(i) << 8
		for range 8 {
			if c&0x8000 != 0 {
				c = c<<1 ^ 0x1021
			} else {
				c <<= 1
			}
		}
		crc16Table[i] = c
	}
	erpcRef := func(buf []byte) uint16 {
		crc := uint16(0xEF4A)
		for _, b := range buf {
			crc = crc<<8 ^ crc16Table[byte(crc>>8)^b]
		}
		return crc
	}

	// Build 256-entry reference table for SD CRC-7.
	var crc7Table [256]uint8
	for i := range crc7Table {
		c := uint8(i)
		for range 8 {
			if c&0x80 != 0 {
				c = c<<1 ^ 0x12
			} else {
				c <<= 1
			}
		}
		crc7Table[i] = c
	}
	sdCRC7Ref := func(buf []byte) uint8 {
		var crc uint8
		for _, b := range buf {
			crc = crc7Table[crc^b]
		}
		return crc >> 1
	}

	rng := rand.New(rand.NewPCG(1, 2))
	var buf [64]byte
	for range 1000 {
		n := rng.IntN(len(buf) + 1)
		for i := range n {
			buf[i] = byte(rng.Uint32())
		}
		s := buf[:n]
		if got, want := CRC8OneWire(s), onewireRef(s); got != want {
			t.Fatalf("CRC8OneWire(%x) = 0x%02x, want 0x%02x", s, got, want)
		}
		if got, want := CRC16(0x1021, 0xEF4A, s), erpcRef(s); got != want {
			t.Fatalf("CRC16(eRPC, %x) = 0x%04x, want 0x%04x", s, got, want)
		}
		if got, want := CRC7(s), sdCRC7Ref(s); got != want {
			t.Fatalf("CRC7(%x) = 0x%02x, want 0x%02x", s, got, want)
		}
	}
}

func TestNoAllocations(t *testing.T) {
	data := []byte("123456789abcdef")
	str := "GPGLL,3751.65,S,14507.36,E"

	allocs := testing.AllocsPerRun(100, func() {
		_ = CRC7(data)
		_ = CRC8(0x07, 0x00, data)
		_ = CRC8Reflected(0x8C, 0x00, data)
		_ = CRC8Sensirion(data)
		_ = CRC8OneWire(data)
		_ = CRC8TMC(data)
		_ = CRC16(0x1021, 0xEF4A, data)
		_ = CRC16XMODEM(data)
		_ = XOR(data)
		_ = XOR(str)
		_ = Sum8(data)
		_ = TwosComplement8(data)
		_, _ = Fletcher8UBX(data)
	})
	if allocs != 0 {
		t.Errorf("got %v allocs/run, want 0", allocs)
	}
}
