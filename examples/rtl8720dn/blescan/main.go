// This example scans for BLE advertisements with the RTL8720DN of the Wio
// Terminal and prints the address and RSSI of every report. It needs the
// Seeed RPC BLE firmware on the module.
//
// It uses the BLE layer of the rtl8720dn driver directly, which only talks to
// the module. For GAP and GATT use tinygo.org/x/bluetooth instead.

//go:build wioterminal

package main

import (
	"fmt"
	"machine"
	"time"

	"tinygo.org/x/drivers/rtl8720dn"
)

// reportQueueLen is the number of scan reports that wait for the main loop.
const reportQueueLen = 8

// scanHandler implements rtl8720dn.BLECallbackHandler. The driver calls it from
// Poll, so it only decodes and stores. It must not call the driver.
type scanHandler struct {
	reports [reportQueueLen]rtl8720dn.ScanReport
	head    int
	count   int
}

func (h *scanHandler) HandleGAPMsg(msg []byte) rtl8720dn.RPC_T_APP_RESULT {
	return rtl8720dn.AppResultSuccess
}

func (h *scanHandler) HandleGAPCallback(cbType uint8, data []byte) rtl8720dn.RPC_T_APP_RESULT {
	if cbType == rtl8720dn.GAPCallbackScanInfo && h.count < reportQueueLen {
		slot := &h.reports[(h.head+h.count)%reportQueueLen]
		if rtl8720dn.DecodeScanInfo(data, slot) {
			h.count++
		}
	}
	return rtl8720dn.AppResultSuccess
}

func (h *scanHandler) HandleGATTCCallback(gattIf, connID uint8, cbData, extraData []byte) rtl8720dn.RPC_T_APP_RESULT {
	return rtl8720dn.AppResultSuccess
}

func (h *scanHandler) HandleGATTSCallback(gattIf, connID uint8, attribIndex uint16, event rtl8720dn.RPC_T_SERVICE_CALLBACK_TYPE, property uint16, wantRead bool, write []byte) ([]byte, rtl8720dn.RPC_T_APP_RESULT) {
	return nil, rtl8720dn.AppResultSuccess
}

// pop copies the oldest report into r and reports whether there was one.
func (h *scanHandler) pop(r *rtl8720dn.ScanReport) bool {
	if h.count == 0 {
		return false
	}
	*r = h.reports[h.head]
	h.head = (h.head + 1) % reportQueueLen
	h.count--
	return true
}

func main() {
	// Wait for the serial console so that the output is not lost.
	for !machine.Serial.DTR() {
		time.Sleep(100 * time.Millisecond)
	}

	ble := rtl8720dn.New(&rtl8720dn.Config{
		En:       machine.RTL8720D_CHIP_PU,
		Uart:     machine.UART3,
		Tx:       machine.PB24,
		Rx:       machine.PC24,
		Baudrate: 614400,
	}).BLE()

	h := &scanHandler{}
	ble.SetBLECallbackHandler(h)

	steps := []struct {
		name string
		call func() error
	}{
		{"power on", ble.PowerOn},
		{"init", ble.Init},
		{"server init", func() error { return ble.ServerInit(rtl8720dn.MaxServerApps) }},
		{"client init", func() error { return ble.ClientInit(rtl8720dn.MaxClientApps) }},
		{"start", ble.Start},
		{"scan start", ble.ScanStart},
	}
	for _, s := range steps {
		if err := s.call(); err != nil {
			fatal(s.name, err)
		}
	}
	println("scanning")

	var r rtl8720dn.ScanReport
	for {
		// The module waits for an answer to every callback, so keep polling.
		if _, err := ble.Poll(); err != nil {
			fatal("poll", err)
		}
		for h.pop(&r) {
			a := r.Addr
			// Addr[0] is the least significant byte, so print it last.
			fmt.Printf("%02x:%02x:%02x:%02x:%02x:%02x rssi %d\r\n", a[5], a[4], a[3], a[2], a[1], a[0], r.RSSI)
		}
		time.Sleep(time.Millisecond)
	}
}

func fatal(what string, err error) {
	for {
		println(what+":", err.Error())
		time.Sleep(time.Second)
	}
}
