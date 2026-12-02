package sx128x

import "time"

type RangingRole uint8

const (
	RANGING_ROLE_RESPONDER = RangingRole(0x00)
	RANGING_ROLE_INITIATOR = RangingRole(0x01)
)

// SetRangingRole sets the device as ranging initiator or responder.
// The packet type must be PACKET_TYPE_RANGING.
func (d *Device) SetRangingRole(role RangingRole) error {
	if role > RANGING_ROLE_INITIATOR {
		return errInvalidRangingRole
	}
	err := d.WaitWhileBusy(time.Second)
	if err != nil {
		return err
	}
	d.nssPin.Set(false)
	d.spiTxBuf = d.spiTxBuf[:0]
	d.spiTxBuf = append(d.spiTxBuf, cmdSetRangingRole, uint8(role))
	err = d.spi.Tx(d.spiTxBuf, nil)
	d.nssPin.Set(true)
	return err
}

// SetRangingAddress sets the address a responder answers to.
func (d *Device) SetRangingAddress(addr uint32) error {
	b := [4]byte{uint8(addr >> 24), uint8(addr >> 16), uint8(addr >> 8), uint8(addr)}
	return d.WriteRegister(REG_RANGING_DEVICE_ADDRESS_BYTE_3, b[:])
}

// SetRangingRequestAddress sets the responder address an initiator sends requests to.
func (d *Device) SetRangingRequestAddress(addr uint32) error {
	b := [4]byte{uint8(addr >> 24), uint8(addr >> 16), uint8(addr >> 8), uint8(addr)}
	return d.WriteRegister(REG_RANGING_REQUEST_ADDRESS_BYTE_3, b[:])
}

// SetRangingCalibration sets the ranging calibration value, which depends on
// the spreading factor and bandwidth.
func (d *Device) SetRangingCalibration(calibration uint16) error {
	b := [2]byte{uint8(calibration >> 8), uint8(calibration)}
	return d.WriteRegister(REG_RANGING_CALIBRATION_BYTE_1, b[:])
}

// GetRangingResult returns the filtered ranging distance in meters after a ranging exchange.
// It leaves the radio in STANDBY_RC. The steps and conversion follow
// https://github.com/jgromes/RadioLib/blob/master/src/modules/SX128x/SX128x.cpp
func (d *Device) GetRangingResult() (float32, error) {
	if err := d.SetStandby(STANDBY_XOSC); err != nil {
		return 0, err
	}
	var b [3]byte
	if err := d.ReadRegisters(REG_FREEZE_RANGING_RESULT, b[:1]); err != nil {
		return 0, err
	}
	b[0] |= 1 << 1
	if err := d.WriteRegister(REG_FREEZE_RANGING_RESULT, b[:1]); err != nil {
		return 0, err
	}
	if err := d.ReadRegisters(REG_RANGING_RESULT_MUX, b[:1]); err != nil {
		return 0, err
	}
	b[0] = b[0]&0xCF | 1<<4
	if err := d.WriteRegister(REG_RANGING_RESULT_MUX, b[:1]); err != nil {
		return 0, err
	}
	if err := d.ReadRegisters(REG_RANGING_RESULT_BYTE_2, b[:]); err != nil {
		return 0, err
	}
	if err := d.SetStandby(STANDBY_RC); err != nil {
		return 0, err
	}
	if d.bandwidthKHz == 0 {
		return 0, nil
	}
	raw := uint32(b[0])<<16 | uint32(b[1])<<8 | uint32(b[2])
	return float32(raw) * 150 / (4.096 * d.bandwidthKHz), nil
}
