// Package checksum provides small, tableless, zero-allocation CRC and byte
// checksum helpers for hardware drivers.
package checksum

// CRC8 computes an MSB-first 8-bit CRC with the given polynomial and initial value.
func CRC8(poly, init uint8, data []byte) uint8 {
	crc := init
	for _, b := range data {
		crc ^= b
		for range 8 {
			if crc&0x80 != 0 {
				crc = crc<<1 ^ poly
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

// CRC8Reflected computes an LSB-first (reflected) 8-bit CRC with the given
// reflected polynomial and initial value.
func CRC8Reflected(poly, init uint8, data []byte) uint8 {
	crc := init
	for _, b := range data {
		crc ^= b
		for range 8 {
			if crc&0x01 != 0 {
				crc = crc>>1 ^ poly
			} else {
				crc >>= 1
			}
		}
	}
	return crc
}

// CRC7 computes the 7-bit SD/MMC CRC (x^7 + x^3 + 1, poly 0x09) returned in
// bits 6..0. SD command bytes use CRC7(data)<<1 | 1.
func CRC7(data []byte) uint8 {
	return CRC8(0x09<<1, 0x00, data) >> 1
}

// CRC8Sensirion computes the CRC-8 used by Sensirion (SCD30, SCD4x, SGP30,
// SHT3x, SHT4x, SHTC3) and AHT20 sensors (poly 0x31, init 0xFF).
func CRC8Sensirion(data []byte) uint8 {
	return CRC8(0x31, 0xFF, data)
}

// CRC8OneWire computes the Maxim/Dallas 1-Wire CRC-8 (reflected poly 0x8C,
// init 0x00).
func CRC8OneWire(data []byte) uint8 {
	return CRC8Reflected(0x8C, 0x00, data)
}

// CRC8TMC computes the CRC-8 used by TMC2209 UART datagrams (poly 0x07,
// LSB-first input bytes, MSB-first CRC shift, datasheet section 4.2).
func CRC8TMC(data []byte) uint8 {
	var crc uint8
	for _, b := range data {
		for range 8 {
			if (crc>>7)^(b&0x01) != 0 {
				crc = crc<<1 ^ 0x07
			} else {
				crc <<= 1
			}
			b >>= 1
		}
	}
	return crc
}

// CRC16 computes an MSB-first 16-bit CRC with the given polynomial and initial value.
func CRC16(poly, init uint16, data []byte) uint16 {
	crc := init
	for _, b := range data {
		crc ^= uint16(b) << 8
		for range 8 {
			if crc&0x8000 != 0 {
				crc = crc<<1 ^ poly
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

// CRC16XMODEM computes CRC-16/XMODEM (poly 0x1021, init 0x0000), used for SD
// data blocks.
func CRC16XMODEM(data []byte) uint16 {
	return CRC16(0x1021, 0x0000, data)
}

// XOR returns the XOR of all bytes in data, used for NMEA 0183 sentences and
// TMC5160 UART frames.
func XOR[T ~string | ~[]byte](data T) uint8 {
	var sum uint8
	for i := 0; i < len(data); i++ {
		sum ^= data[i]
	}
	return sum
}

// Sum8 returns the 8-bit sum (mod 256) of all bytes in data.
func Sum8(data []byte) uint8 {
	var sum uint8
	for _, b := range data {
		sum += b
	}
	return sum
}

// TwosComplement8 returns the 8-bit two's complement of the sum of data
// (0 - Sum8(data)), used for MH-Z16/MH-Z19 NDIR frames.
func TwosComplement8(data []byte) uint8 {
	return -Sum8(data)
}

// Fletcher8UBX computes the 8-bit Fletcher checksum used by u-blox UBX binary
// frames (RFC 1145 / u-blox Interface Description).
func Fletcher8UBX(data []byte) (ckA, ckB uint8) {
	for _, b := range data {
		ckA += b
		ckB += ckA
	}
	return ckA, ckB
}
