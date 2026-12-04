package sx128x

import (
	"time"

	"tinygo.org/x/drivers/internal/pin"
	"tinygo.org/x/drivers/lora"
)

// SetupInterrupts enables interrupt driven Tx and Rx using the DIO1 pin.
// dio1Pin must call its callback on the rising edge of DIO1.
// Without it Tx and Rx poll the IRQ status over SPI.
func (d *Device) SetupInterrupts(dio1Pin pin.InterruptFunc) error {
	if err := dio1Pin(d.signalInterrupt); err != nil {
		return err
	}
	d.irqEnabled = true
	return nil
}

// GetRadioEventChan returns the channel that HandleInterrupt sends radio events to.
func (d *Device) GetRadioEventChan() chan lora.RadioEvent {
	return d.radioEventChan
}

// signalInterrupt runs in interrupt context, so it must not use SPI.
func (d *Device) signalInterrupt() {
	select {
	case d.irqPending <- struct{}{}:
	default:
	}
}

// HandleInterrupt reads and clears the IRQ status and sends the matching radio event.
// It uses SPI, so call it from main code and not from an interrupt handler.
func (d *Device) HandleInterrupt() {
	st, err := d.GetIrqStatus()
	if err != nil {
		return
	}
	d.ClearIrqStatus(IRQ_ALL_MASK)

	var event int
	switch {
	case st&IRQ_TX_DONE_MASK != 0:
		event = lora.RadioEventTxDone
	case st&IRQ_RX_DONE_MASK != 0:
		event = lora.RadioEventRxDone
	case st&IRQ_RX_TX_TIMEOUT_MASK != 0:
		event = lora.RadioEventTimeout
	case st&IRQ_CAD_DONE_MASK != 0:
		event = lora.RadioEventCadDone
	case st&IRQ_HEADER_VALID_MASK != 0:
		event = lora.RadioEventValidHeader
	default:
		event = lora.RadioEventUnhandled
	}
	select {
	case d.radioEventChan <- lora.RadioEvent{EventType: event, IRQStatus: st}:
	default:
	}
}

// waitIrq waits for one of the IRQs in mask, using interrupts if set up and polling otherwise.
// A zero timeout waits forever.
func (d *Device) waitIrq(mask IRQMask, timeoutMs uint32) (IRQMask, error) {
	start := time.Now()
	timeout := time.Duration(timeoutMs) * time.Millisecond
	for {
		if d.irqEnabled {
			select {
			case <-d.irqPending:
				d.HandleInterrupt()
			default:
			}
			select {
			case ev := <-d.radioEventChan:
				if ev.IRQStatus&mask != 0 {
					return ev.IRQStatus, nil
				}
			default:
			}
		} else {
			st, err := d.GetIrqStatus()
			if err != nil {
				return 0, err
			}
			if st&mask != 0 {
				return st, d.ClearIrqStatus(IRQ_ALL_MASK)
			}
		}
		if timeoutMs != 0 && time.Since(start) > timeout {
			return 0, errTimeout
		}
		time.Sleep(time.Millisecond)
	}
}

// LoraConfig sets the LoRa configuration used by Tx, Rx and Cad.
func (d *Device) LoraConfig(cnf lora.Config) {
	d.loraConf = cnf
	if cnf.SyncWord == lora.SyncPublic {
		d.loraConf.SyncWord = loraSyncWordPublic
	} else {
		d.loraConf.SyncWord = loraSyncWordPrivate
	}
}

// SetFrequency sets the LoRa frequency in Hz for the next Tx or Rx.
func (d *Device) SetFrequency(freq uint32) { d.loraConf.Freq = freq }

// SetIqMode sets lora.IQStandard or lora.IQInverted for the next Tx or Rx.
func (d *Device) SetIqMode(mode uint8) { d.loraConf.Iq = mode }

// SetCodingRate sets the lora coding rate for the next Tx or Rx.
func (d *Device) SetCodingRate(cr uint8) { d.loraConf.Cr = cr }

// SetBandwidth sets the lora bandwidth for the next Tx or Rx.
// Only lora.Bandwidth_203_125, 406_25, 812_5 and 1625_0 are supported.
func (d *Device) SetBandwidth(bw uint8) { d.loraConf.Bw = bw }

// SetCrc enables or disables the payload CRC for the next Tx or Rx.
func (d *Device) SetCrc(enable bool) {
	d.loraConf.Crc = lora.CRCOff
	if enable {
		d.loraConf.Crc = lora.CRCOn
	}
}

// SetSpreadingFactor sets the lora spreading factor for the next Tx or Rx.
func (d *Device) SetSpreadingFactor(sf uint8) { d.loraConf.Sf = sf }

// SetPreambleLength sets the preamble length in symbols for the next Tx or Rx.
func (d *Device) SetPreambleLength(plen uint16) { d.loraConf.Preamble = plen }

// SetTxPower sets the TX power in dBm for the next Tx. It is limited to -18 to 13 dBm.
func (d *Device) SetTxPower(txpow int8) { d.loraConf.LoraTxPowerDBm = txpow }

// SetHeaderType sets lora.HeaderExplicit or lora.HeaderImplicit for the next Tx or Rx.
func (d *Device) SetHeaderType(headerType uint8) { d.loraConf.HeaderType = headerType }

// SetSyncWord sets the LoRa sync word for the next Tx or Rx.
// It takes either the 8 bit value or the 16 bit SX126x style value such as 0x3444.
func (d *Device) SetSyncWord(syncWord uint16) {
	if syncWord > 0xFF {
		syncWord = (syncWord>>8)&0xF0 | (syncWord>>4)&0x0F
	}
	d.loraConf.SyncWord = syncWord
}

// SetPublicNetwork sets the public or private LoRa sync word for the next Tx or Rx.
func (d *Device) SetPublicNetwork(enable bool) {
	d.loraConf.SyncWord = loraSyncWordPrivate
	if enable {
		d.loraConf.SyncWord = loraSyncWordPublic
	}
}

// The public value is the LoRaWAN 2.4 GHz sync word, see SYNC_WORD_PUBLIC_WW_2G4 in
// https://github.com/Lora-net/SWL2001/blob/master/lbm/lbm_lib/smtc_modem_core/lr1mac/src/smtc_real/src/region_ww_2g4_defs.h
const (
	loraSyncWordPublic  = 0x21
	loraSyncWordPrivate = 0x12
)

// applyLoraConfig puts the radio in standby and applies the LoRa configuration.
func (d *Device) applyLoraConfig(payloadLength uint8) error {
	c := &d.loraConf
	if c.Freq == 0 {
		return lora.ErrUndefinedLoraConf
	}
	bw, ok := loraBandwidth(c.Bw)
	if !ok {
		return errInvalidBandwidth
	}
	if c.Sf < lora.SpreadingFactor5 || c.Sf > lora.SpreadingFactor12 {
		return errInvalidSpreadingFactor
	}
	header := LORA_HEADER_EXPLICIT
	if c.HeaderType == lora.HeaderImplicit {
		header = LORA_HEADER_IMPLICIT
	}
	crc := LORA_CRC_DISABLE
	if c.Crc == lora.CRCOn {
		crc = LORA_CRC_ENABLE
	}
	iq := LORA_IQ_STD
	if c.Iq == lora.IQInverted {
		iq = LORA_IQ_INVERTED
	}
	power := c.LoraTxPowerDBm
	if power < -18 {
		power = -18
	} else if power > 13 {
		power = 13
	}

	if err := d.SetStandby(STANDBY_RC); err != nil {
		return err
	}
	if err := d.SetPacketType(PACKET_TYPE_LORA); err != nil {
		return err
	}
	if err := d.SetRfFrequency(c.Freq); err != nil {
		return err
	}
	if err := d.SetModulationParamsLoRa(LoRaSpreadingFactor(c.Sf<<4), bw, LoRaCodingRate(c.Cr)); err != nil {
		return err
	}
	if err := d.SetPacketParamsLoRa(uint32(c.Preamble), header, payloadLength, crc, iq); err != nil {
		return err
	}
	if err := d.SetLoRaSyncWord(uint8(c.SyncWord)); err != nil {
		return err
	}
	if err := d.SetTxParams(power, RADIO_RAMP_02_US); err != nil {
		return err
	}
	if err := d.SetBufferBaseAddress(0, 0); err != nil {
		return err
	}
	return nil
}

func loraBandwidth(bw uint8) (LoRaBandwidth, bool) {
	switch bw {
	case lora.Bandwidth_203_125:
		return LORA_BW_200, true
	case lora.Bandwidth_406_25:
		return LORA_BW_400, true
	case lora.Bandwidth_812_5:
		return LORA_BW_800, true
	case lora.Bandwidth_1625_0:
		return LORA_BW_1600, true
	}
	return 0, false
}

// timeoutSteps converts milliseconds to a count of 1 ms period base steps.
func timeoutSteps(timeoutMs uint32) uint16 {
	if timeoutMs > 0xFFFF {
		return 0xFFFF
	}
	return uint16(timeoutMs)
}

// Tx sends a LoRa packet and waits up to timeoutMs for it to be sent.
func (d *Device) Tx(pkt []uint8, timeoutMs uint32) error {
	if len(pkt) == 0 {
		return errPayloadLengthTooShort
	}
	if len(pkt) > 255 {
		return errPayloadLengthTooLong
	}
	if err := d.applyLoraConfig(uint8(len(pkt))); err != nil {
		return err
	}
	if err := d.WriteBuffer(0, pkt); err != nil {
		return err
	}
	mask := IRQ_TX_DONE_MASK | IRQ_RX_TX_TIMEOUT_MASK
	if err := d.SetDioIrqParams(mask, mask, IRQ_NONE_MASK, IRQ_NONE_MASK); err != nil {
		return err
	}
	if err := d.ClearIrqStatus(IRQ_ALL_MASK); err != nil {
		return err
	}
	if err := d.SetTx(PERIOD_BASE_1_MS, timeoutSteps(timeoutMs)); err != nil {
		return err
	}
	st, err := d.waitIrq(mask, hostTimeout(timeoutMs))
	if err != nil {
		d.SetStandby(STANDBY_RC)
		return err
	}
	if st&IRQ_TX_DONE_MASK == 0 {
		return errTimeout
	}
	return nil
}

// Rx waits up to timeoutMs for a LoRa packet. It returns nil without error on timeout.
// The returned slice is only valid until the next call to Rx.
func (d *Device) Rx(timeoutMs uint32) ([]uint8, error) {
	if err := d.applyLoraConfig(0xFF); err != nil {
		return nil, err
	}
	mask := IRQ_RX_DONE_MASK | IRQ_RX_TX_TIMEOUT_MASK | IRQ_CRC_ERROR_MASK | IRQ_HEADER_ERROR_MASK
	if err := d.SetDioIrqParams(mask, mask, IRQ_NONE_MASK, IRQ_NONE_MASK); err != nil {
		return nil, err
	}
	if err := d.ClearIrqStatus(IRQ_ALL_MASK); err != nil {
		return nil, err
	}
	if err := d.SetRx(PERIOD_BASE_1_MS, timeoutSteps(timeoutMs)); err != nil {
		return nil, err
	}
	st, err := d.waitIrq(mask, hostTimeout(timeoutMs))
	if err == errTimeout || st&IRQ_RX_TX_TIMEOUT_MASK != 0 {
		d.SetStandby(STANDBY_RC)
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if st&(IRQ_CRC_ERROR_MASK|IRQ_HEADER_ERROR_MASK) != 0 {
		return nil, errCrc
	}
	length, offset, err := d.GetRxBufferStatus()
	if err != nil {
		return nil, err
	}
	buf, err := d.ReadBuffer(offset, length)
	if err != nil {
		return nil, err
	}
	n := copy(d.pktBuf[:], buf)
	return d.pktBuf[:n], nil
}

// Cad runs LoRa channel activity detection and returns true if activity was detected.
func (d *Device) Cad(symbols CadSymbolNum) (bool, error) {
	if err := d.applyLoraConfig(0xFF); err != nil {
		return false, err
	}
	mask := IRQ_CAD_DONE_MASK | IRQ_CAD_DETECTED_MASK
	if err := d.SetDioIrqParams(mask, mask, IRQ_NONE_MASK, IRQ_NONE_MASK); err != nil {
		return false, err
	}
	if err := d.ClearIrqStatus(IRQ_ALL_MASK); err != nil {
		return false, err
	}
	if err := d.SetCadParams(symbols); err != nil {
		return false, err
	}
	if err := d.SetCAD(); err != nil {
		return false, err
	}
	st, err := d.waitIrq(IRQ_CAD_DONE_MASK, 1000)
	if err != nil {
		return false, err
	}
	return st&IRQ_CAD_DETECTED_MASK != 0, nil
}

// hostTimeout gives the radio time to report its own timeout before the host gives up.
func hostTimeout(timeoutMs uint32) uint32 {
	if timeoutMs == 0 {
		return 0
	}
	return timeoutMs + 100
}
