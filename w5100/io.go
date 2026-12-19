package w5100

import "time"

// Each SPI frame carries one byte, datasheet section 6.3.2.
const (
	opWrite = 0xF0
	opRead  = 0x0F
)

func (d *Device) writeByte(addr uint16, b byte) {
	d.tx = [4]byte{opWrite, byte(addr >> 8), byte(addr), b}
	d.cs(false)
	_ = d.bus.Tx(d.tx[:], d.rx[:])
	d.cs(true)
}

func (d *Device) readByte(addr uint16) byte {
	d.tx = [4]byte{opRead, byte(addr >> 8), byte(addr), 0}
	d.cs(false)
	_ = d.bus.Tx(d.tx[:], d.rx[:])
	d.cs(true)
	return d.rx[3]
}

func (d *Device) write(addr uint16, p []byte) {
	for i, b := range p {
		d.writeByte(addr+uint16(i), b)
	}
}

func (d *Device) read(addr uint16, p []byte) {
	for i := range p {
		p[i] = d.readByte(addr + uint16(i))
	}
}

func (d *Device) writeUint16(addr uint16, v uint16) {
	d.writeByte(addr, byte(v>>8))
	d.writeByte(addr+1, byte(v))
}

func (d *Device) readUint16(addr uint16) uint16 {
	return uint16(d.readByte(addr))<<8 | uint16(d.readByte(addr+1))
}

// readUint16Stable reads a size register until two reads match.
// The chip can change the value between the two byte reads.
func (d *Device) readUint16Stable(addr uint16) uint16 {
	v := d.readUint16(addr)
	for {
		w := d.readUint16(addr)
		if v == w {
			return v
		}
		v = w
	}
}

func (d *Device) writeTXBuf(sockn uint8, ptr uint16, p []byte) {
	base := txBase + uint16(sockn)*sockBufSize
	for _, b := range p {
		d.writeByte(base+ptr&sockBufMask, b)
		ptr++
	}
}

func (d *Device) readRXBuf(sockn uint8, ptr uint16, p []byte) {
	base := rxBase + uint16(sockn)*sockBufSize
	for i := range p {
		p[i] = d.readByte(base + ptr&sockBufMask)
		ptr++
	}
}

func (d *Device) sendCmd(sockn uint8, cmd byte) {
	d.writeByte(sockReg(sockn, sockCmd), cmd)
	for d.readByte(sockReg(sockn, sockCmd)) != 0 {
	}
}

func (d *Device) sockStatus(sockn uint8) uint8 {
	return d.readByte(sockReg(sockn, sockStatus))
}

// takeInt returns and clears the socket interrupt bits in mask.
func (d *Device) takeInt(sockn uint8, mask uint8) uint8 {
	irq := d.readByte(sockReg(sockn, sockInt)) & mask
	if irq != 0 {
		d.writeByte(sockReg(sockn, sockInt), irq)
	}
	return irq
}

// wait releases the lock for a short time. It returns false after the deadline.
func (d *Device) wait(deadline time.Time) bool {
	if !deadline.IsZero() && time.Now().After(deadline) {
		return false
	}
	d.mu.Unlock()
	time.Sleep(time.Millisecond)
	d.mu.Lock()
	return true
}
