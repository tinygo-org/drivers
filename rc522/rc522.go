package rc522

import (
	"errors"
	"runtime"
	"time"
)

const fifoSize = 64

// Poll retry limits for reset, PICC communication, and CRC calculation.
const (
	resetRetries = 10
	resetSleep   = 10 * time.Millisecond
	commRetries  = 2000
	crcRetries   = 5000
)

// Gain is the receiver gain setting (MFRC522 datasheet section 9.3.3.6, Table 98).
type Gain uint8

const (
	Gain18dB Gain = (0x00 << 4) | 1
	Gain23dB Gain = 0x01 << 4
	Gain33dB Gain = 0x04 << 4
	Gain38dB Gain = 0x05 << 4
	Gain43dB Gain = 0x06 << 4
	Gain48dB Gain = 0x07 << 4
)

const gainMask = 0x07 << 4

var (
	ErrNoTag         = errors.New("rc522: no tag in range")
	ErrAuthFailed    = errors.New("rc522: authentication failed")
	ErrWrite         = errors.New("rc522: write failed")
	ErrReadTimeout   = errors.New("rc522: read failed: timeout")
	ErrRead          = errors.New("rc522: read failed")
	ErrNoDevice      = errors.New("rc522: no response from device")
	ErrCRC           = errors.New("rc522: crc mismatch")
	ErrNAK           = errors.New("rc522: card replied with NAK")
	ErrCollision     = errors.New("rc522: collision detected")
	ErrBitCount      = errors.New("rc522: wrong number of bits read")
	ErrBCC           = errors.New("rc522: bcc mismatch")
	ErrInvalidConfig = errors.New("rc522: invalid config")
)

// Connected reports whether an MFRC522 answers on the SPI bus.
func (d *Device) Connected() bool {
	version, err := d.GetVersion()
	return err == nil && version != 0x00 && version != 0xFF
}

// Configure resets and initializes the MFRC522 and turns on the antenna.
func (d *Device) Configure(cfg Config) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	if cfg.Gain == 0 {
		cfg.Gain = Gain33dB
	}

	d.initPins()

	if d.reset != nil {
		// Pulling reset low then high triggers a hard reset.
		d.reset.Low()
		time.Sleep(time.Millisecond)
		d.reset.High()
		// Oscillator start-up time, MFRC522 datasheet section 8.8.2.
		time.Sleep(50 * time.Millisecond)
	}

	if err := d.writeRegister(regCommand, pcdSoftReset); err != nil {
		return err
	}
	// Wait for the PowerDown bit to clear.
	retries := resetRetries
	for retries > 0 {
		time.Sleep(resetSleep)
		cmd, err := d.readRegister(regCommand)
		if err != nil {
			return err
		}
		if cmd&(1<<4) == 0 {
			break
		}
		retries--
	}
	if retries <= 0 {
		return ErrReadTimeout
	}

	if !d.Connected() {
		return ErrNoDevice
	}

	for i := range initSequence {
		if err := d.writeRegister(initSequence[i].reg, initSequence[i].val); err != nil {
			return err
		}
	}

	if err := d.SetAntennaGain(cfg.Gain); err != nil {
		return err
	}

	return d.AntennaOn()
}

func (d *Device) readRegister(reg byte) (byte, error) {
	d.regTx = [2]byte{((reg << 1) & 0x7E) | 0x80, 0}
	d.cs.Low()
	err := d.bus.Tx(d.regTx[:], d.regRx[:])
	d.cs.High()
	return d.regRx[1], err
}

// readRegisterData reads n bytes from reg. The result aliases d.rx.
func (d *Device) readRegisterData(reg byte, n int) ([]byte, error) {
	if n == 0 {
		return d.rx[1:1], nil
	}
	if n > fifoSize {
		return nil, ErrRead
	}
	// MFRC522 datasheet section 8.1.2.1 Table 6.
	addr := ((reg << 1) & 0x7E) | 0x80
	for i := range n {
		d.tx[i] = addr
	}
	d.tx[n] = 0
	d.cs.Low()
	err := d.bus.Tx(d.tx[:1+n], d.rx[:1+n])
	d.cs.High()
	if err != nil {
		return nil, err
	}
	return d.rx[1 : 1+n], nil
}

func (d *Device) writeRegister(reg, val byte) error {
	d.regTx = [2]byte{(reg << 1) & 0x7E, val}
	d.cs.Low()
	err := d.bus.Tx(d.regTx[:], nil)
	d.cs.High()
	return err
}

func (d *Device) writeRegisterData(reg byte, vals []byte) error {
	if len(vals) > fifoSize {
		return ErrWrite
	}
	d.tx[0] = (reg << 1) & 0x7E
	copy(d.tx[1:], vals)
	d.cs.Low()
	err := d.bus.Tx(d.tx[:1+len(vals)], nil)
	d.cs.High()
	return err
}

// GetVersion returns the chip firmware version register value.
func (d *Device) GetVersion() (byte, error) {
	return d.readRegister(regVersion)
}

// AntennaOn enables the TX1 and TX2 antenna driver pins.
func (d *Device) AntennaOn() error {
	curr, err := d.readRegister(regTxControl)
	if err != nil {
		return err
	}
	if (curr & 0x03) != 0x03 {
		return d.writeRegister(regTxControl, curr|0x03)
	}
	return nil
}

// AntennaOff disables the TX1 and TX2 antenna driver pins.
func (d *Device) AntennaOff() error {
	return d.clearFlags(regTxControl, 0x03)
}

// GetAntennaGain returns the current receiver gain setting.
func (d *Device) GetAntennaGain() (Gain, error) {
	g, err := d.readRegister(regRFCfg)
	if err != nil {
		return 0, err
	}
	g &= gainMask
	if g == 0 {
		return Gain18dB, nil
	}
	return Gain(g), nil
}

// SetAntennaGain sets the receiver gain using one of the Gain* constants.
func (d *Device) SetAntennaGain(gain Gain) error {
	switch gain {
	case Gain18dB, Gain23dB, Gain33dB, Gain38dB, Gain43dB, Gain48dB:
	default:
		return ErrInvalidConfig
	}
	raw := byte(gain) & gainMask
	g, err := d.readRegister(regRFCfg)
	if err != nil {
		return err
	}
	if g&gainMask == raw {
		return nil
	}
	return d.writeRegister(regRFCfg, g&^gainMask|raw)
}

// Request reports whether a card answered REQA. No answer is not an error.
func (d *Device) Request() (bool, error) {
	return d.requestOrWakeup(piccREQA)
}

// Wakeup reports whether a card answered WUPA. No answer is not an error.
func (d *Device) Wakeup() (bool, error) {
	return d.requestOrWakeup(piccWUPA)
}

func (d *Device) requestOrWakeup(mode byte) (bool, error) {
	if err := d.writeRegister(regTxMode, 0x00); err != nil {
		return false, err
	}
	if err := d.writeRegister(regRxMode, 0x00); err != nil {
		return false, err
	}
	if err := d.writeRegister(regModWidth, 0x26); err != nil {
		return false, err
	}
	if err := d.clearFlags(regColl, 0x80); err != nil {
		return false, err
	}

	// REQA and WUPA are short frames of 7 bits.
	buf := [1]byte{mode}
	back, lastBits, err := d.communicateWithPICC(pcdTransceive, buf[:], 7, 0)
	if err == ErrReadTimeout {
		return false, nil
	}
	// Several cards answered, so at least one is present.
	if err == ErrCollision {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if len(back) != 2 || lastBits != 0 {
		return false, ErrBitCount
	}
	return true, nil
}

// communicateWithPICC runs cmd and returns the received bytes and the number
// of valid bits in the last byte, where 0 means all 8 bits are valid.
func (d *Device) communicateWithPICC(cmd byte, data []byte, txLastBits byte, rxAlign byte) ([]byte, byte, error) {
	var irqWait byte

	switch cmd {
	case pcdMFAuthent:
		irqWait = 0x10
	case pcdTransceive:
		irqWait = 0x30
	}

	if err := d.writeRegister(regCommand, pcdIdle); err != nil {
		return nil, 0, err
	}

	if err := d.writeRegister(regComIrq, 0x7F); err != nil {
		return nil, 0, err
	}

	if err := d.writeRegister(regFIFOLevel, 0x80); err != nil {
		return nil, 0, err
	}

	if err := d.writeRegisterData(regFIFOData, data); err != nil {
		return nil, 0, err
	}

	if err := d.writeRegister(regBitFraming, rxAlign<<4|txLastBits); err != nil {
		return nil, 0, err
	}

	if err := d.writeRegister(regCommand, cmd); err != nil {
		return nil, 0, err
	}

	if cmd == pcdTransceive {
		if err := d.setFlags(regBitFraming, 0x80); err != nil {
			return nil, 0, err
		}
	}

	retries := commRetries
	for retries > 0 {
		n, err := d.readRegister(regComIrq)
		if err != nil {
			return nil, 0, err
		}
		if (n & irqWait) != 0 {
			break
		}
		if n&0x01 != 0 {
			return nil, 0, ErrReadTimeout
		}
		runtime.Gosched()
		retries--
	}

	if retries <= 0 {
		return nil, 0, ErrReadTimeout
	}

	errReg, err := d.readRegister(regError)
	if err != nil {
		return nil, 0, err
	}

	if errReg&0x13 != 0 {
		// BufferOvfl ParityErr ProtocolErr
		return nil, 0, ErrRead
	}

	var backData []byte
	var lastBits byte

	if cmd == pcdTransceive {
		n, err := d.readRegister(regFIFOLevel)
		if err != nil {
			return nil, 0, err
		}
		backData, err = d.readRegisterData(regFIFOData, int(n))
		if err != nil {
			return nil, 0, err
		}

		control, err := d.readRegister(regControl)
		if err != nil {
			return nil, 0, err
		}
		lastBits = control & 0x07
	}

	// The received data is still returned so the caller can resolve it.
	if errReg&0x08 != 0 {
		return backData, lastBits, ErrCollision
	}

	return backData, lastBits, nil
}

func (d *Device) setFlags(register byte, mask byte) error {
	current, err := d.readRegister(register)
	if err != nil {
		return err
	}
	return d.writeRegister(register, current|mask)
}

func (d *Device) clearFlags(register byte, mask byte) error {
	current, err := d.readRegister(register)
	if err != nil {
		return err
	}
	return d.writeRegister(register, current&^mask)
}

// ReadUID selects one card and returns its UID, or ErrNoTag if no card answers.
// If several cards are in range the others stay unselected.
// The returned slice aliases an internal buffer and is overwritten on the next ReadUID call.
func (d *Device) ReadUID() (uid []byte, err error) {
	return d.selectCard()
}

// selectCard selects the card and returns its UID.
func (d *Device) selectCard() ([]byte, error) {
	n := 0
	levels := [3]byte{piccSEL_CL1, piccSEL_CL2, piccSEL_CL3}
	for _, cl := range levels {
		frame, err := d.anticollision(cl)
		if err == ErrReadTimeout && cl == piccSEL_CL1 {
			return nil, ErrNoTag
		}
		if err != nil {
			return nil, err
		}

		sak, err := d.selectTag(frame[:], cl)
		if err != nil {
			return nil, err
		}

		// SAK bit 3 means the UID is not complete (ISO/IEC 14443-3).
		if sak&0x04 == 0 {
			n += copy(d.uid[n:], frame[:4])
			return d.uid[:n], nil
		}

		if frame[0] != piccCT {
			return nil, ErrRead
		}
		n += copy(d.uid[n:], frame[1:4])
	}

	return nil, ErrRead
}

// anticollision returns the 4 UID bytes and the BCC of one cascade level. If
// several cards answer, it keeps the one with a 1 at the first differing bit.
func (d *Device) anticollision(cascadeLevel byte) ([5]byte, error) {
	var out [5]byte
	if err := d.clearFlags(regColl, 0x80); err != nil {
		return out, err
	}

	// SEL, NVB, 4 UID bytes and the BCC.
	var buf [7]byte
	buf[0] = cascadeLevel
	known := 0 // number of known UID bits

	// Every collision makes at least one more bit known.
	for i := 0; i <= 32; i++ {
		whole := known / 8
		txLastBits := byte(known % 8)
		sendLen := 2 + whole
		if txLastBits != 0 {
			sendLen++
		}
		buf[1] = byte(2+whole)<<4 | txLastBits

		back, lastBits, err := d.communicateWithPICC(pcdTransceive, buf[:sendLen], txLastBits, txLastBits)
		if err != nil && err != ErrCollision {
			return out, err
		}
		collision := err != nil

		// The first byte holds the known bits followed by the received bits.
		mask := byte(0xFF) << txLastBits
		for j, v := range back {
			idx := 2 + whole + j
			if idx >= len(buf) {
				break
			}
			if j == 0 {
				v = buf[idx]&^mask | v&mask
			}
			buf[idx] = v
		}

		if !collision {
			if len(back) != 5-whole || lastBits != 0 {
				return out, ErrRead
			}
			if buf[2]^buf[3]^buf[4]^buf[5] != buf[6] {
				return out, ErrBCC
			}
			copy(out[:], buf[2:])
			return out, nil
		}

		// CollPos is the first colliding bit and 0 means bit 32 (CollReg in
		// the MFRC522 datasheet).
		collReg, err := d.readRegister(regColl)
		if err != nil {
			return out, err
		}
		if collReg&0x20 != 0 {
			return out, ErrCollision
		}
		pos := int(collReg & 0x1F)
		if pos == 0 {
			pos = 32
		}
		if pos <= known {
			return out, ErrCollision
		}

		known = pos
		buf[2+(pos-1)/8] |= 1 << ((pos - 1) % 8)
	}

	return out, ErrCollision
}

// selectTag selects the card by UID and returns its SAK.
func (d *Device) selectTag(serial []byte, cl byte) (byte, error) {
	var buf [9]byte
	buf[0] = cl
	buf[1] = 0x70
	bptr := 2
	bptr += copy(buf[bptr:], serial)
	lsb, msb, err := d.calculateCRC(buf[:bptr])
	if err != nil {
		return 0, err
	}
	buf[bptr] = lsb
	bptr++
	buf[bptr] = msb
	bptr++

	backData, lastBits, err := d.communicateWithPICC(pcdTransceive, buf[:bptr], 0, 0)
	if err != nil {
		return 0, err
	}

	// The SAK is one byte followed by a CRC_A.
	if len(backData) != 3 || lastBits != 0 {
		return 0, ErrRead
	}
	lsb, msb, err = d.calculateCRC(backData[:1])
	if err != nil {
		return 0, err
	}
	if backData[1] != lsb || backData[2] != msb {
		return 0, ErrCRC
	}
	return backData[0], nil
}

// calculateCRC calculates the CRC of the data using the card chip.
func (d *Device) calculateCRC(data []byte) (byte, byte, error) {
	if err := d.writeRegister(regCommand, pcdIdle); err != nil {
		return 0, 0, err
	}

	if err := d.writeRegister(regDivIrq, 0x04); err != nil {
		return 0, 0, err
	}
	if err := d.writeRegister(regFIFOLevel, 0x80); err != nil {
		return 0, 0, err
	}

	if err := d.writeRegisterData(regFIFOData, data); err != nil {
		return 0, 0, err
	}

	if err := d.writeRegister(regCommand, pcdCalcCRC); err != nil {
		return 0, 0, err
	}

	retries := crcRetries
	for retries > 0 {
		n, err := d.readRegister(regDivIrq)
		if err != nil {
			return 0, 0, err
		}
		if n&0x04 != 0 {
			break
		}
		runtime.Gosched()
		retries--
	}

	if retries <= 0 {
		return 0, 0, ErrReadTimeout
	}

	if err := d.writeRegister(regCommand, pcdIdle); err != nil {
		return 0, 0, err
	}

	lsb, err := d.readRegister(regCRCResultL)
	if err != nil {
		return 0, 0, err
	}

	msb, err := d.readRegister(regCRCResultH)
	if err != nil {
		return 0, 0, err
	}
	return lsb, msb, nil
}

// Authenticate authenticates a MIFARE Classic block using AuthKeyA or AuthKeyB.
func (d *Device) Authenticate(mode AuthMode, block byte, key []byte, uid []byte) error {
	if len(key) != 6 || len(uid) < 4 {
		return ErrAuthFailed
	}
	var buf [12]byte
	buf[0] = byte(mode)
	buf[1] = block
	copy(buf[2:], key)
	// Use the last 4 UID bytes, NXP AN10927 section 3.2.5.
	copy(buf[8:], uid[len(uid)-4:])

	if _, _, err := d.communicateWithPICC(pcdMFAuthent, buf[:], 0, 0); err != nil {
		return err
	}

	status, err := d.readRegister(regStatus2)
	if err != nil {
		return err
	}

	if (status & 0x08) == 0 {
		return ErrAuthFailed
	}
	return nil
}

// ReadBlock reads 16 bytes from a block of an authenticated sector.
// The returned slice aliases an internal buffer and is only valid until the next call.
func (d *Device) ReadBlock(block byte) ([]byte, error) {
	var buf [4]byte
	buf[0] = piccMF_READ
	buf[1] = block
	lsb, msb, err := d.calculateCRC(buf[:2])
	if err != nil {
		return nil, err
	}
	buf[2] = lsb
	buf[3] = msb

	backData, lastBits, err := d.communicateWithPICC(pcdTransceive, buf[:], 0, 0)
	if err != nil {
		return nil, err
	}

	// A MIFARE Classic NAK is a single 4 bit frame.
	if len(backData) == 1 && lastBits == 4 {
		return nil, ErrNAK
	}
	// 16 data bytes followed by a CRC_A.
	if len(backData) != 18 || lastBits != 0 {
		return nil, ErrRead
	}
	lsb, msb, err = d.calculateCRC(backData[:16])
	if err != nil {
		return nil, err
	}
	if backData[16] != lsb || backData[17] != msb {
		return nil, ErrCRC
	}

	return backData[:16], nil
}

// WriteBlock writes 16 bytes to a block of an authenticated sector.
func (d *Device) WriteBlock(block byte, data []byte) error {
	if len(data) != 16 {
		return ErrWrite
	}
	cmd := [2]byte{piccMF_WRITE, block}
	if err := d.transceiveACK(cmd[:]); err != nil {
		return err
	}
	return d.transceiveACK(data)
}

// transceiveACK sends buf with a CRC_A and expects a 4 bit ACK.
func (d *Device) transceiveACK(buf []byte) error {
	if len(buf) > 16 {
		return ErrWrite
	}
	lsb, msb, err := d.calculateCRC(buf)
	if err != nil {
		return err
	}
	var frame [18]byte
	n := copy(frame[:], buf)
	frame[n] = lsb
	frame[n+1] = msb

	back, lastBits, err := d.communicateWithPICC(pcdTransceive, frame[:n+2], 0, 0)
	if err != nil {
		return err
	}
	if len(back) != 1 || lastBits != 4 {
		return ErrWrite
	}
	if back[0]&0x0F != mfACK {
		return ErrNAK
	}
	return nil
}

// HaltA sends the HLTA command to put the active card into the HALT state.
func (d *Device) HaltA() error {
	var buf [4]byte
	buf[0] = piccHALT
	buf[1] = 0x00

	lsb, msb, err := d.calculateCRC(buf[:2])
	if err != nil {
		return err
	}
	buf[2] = lsb
	buf[3] = msb

	_, _, err = d.communicateWithPICC(pcdTransceive, buf[:], 0, 0)
	if err == ErrReadTimeout {
		return nil
	}
	if err == nil {
		// A card that answers HLTA has not halted.
		return ErrRead
	}
	return err
}

// StopCrypto clears the MIFARE Crypto1 state on the reader.
func (d *Device) StopCrypto() error {
	return d.clearFlags(regStatus2, 0x08)
}

var initSequence = [...]struct{ reg, val byte }{
	{regTxMode, 0x00},
	{regRxMode, 0x00},
	{regModWidth, 0x26},
	{regTMode, 0x80},
	{regTPrescaler, 0xA9},
	{regTReloadH, 0x03},
	{regTReloadL, 0xE8},

	{regTxASK, 0x40},
	{regMode, 0x3D},
}
