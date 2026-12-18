package dfplayermini

import (
	"bytes"
	"errors"
	"testing"
	"time"
)

type mockSerialPort struct {
	txBuf           bytes.Buffer
	rxData          []byte
	rxPos           int
	emptyReads      int
	infiniteByte    bool
	infiniteByteVal byte
	infiniteFrame   []byte
	onWriteRx       []byte
	onWriteQueue    [][]byte
	readErr         error
	writeErr        error
}

func (m *mockSerialPort) Write(p []byte) (int, error) {
	if m.writeErr != nil {
		return 0, m.writeErr
	}
	if len(m.onWriteRx) > 0 {
		m.rxData = append(m.rxData, m.onWriteRx...)
	}
	if len(m.onWriteQueue) > 0 {
		m.rxData = append(m.rxData, m.onWriteQueue[0]...)
		m.onWriteQueue = m.onWriteQueue[1:]
	}
	return m.txBuf.Write(p)
}

func (m *mockSerialPort) Read(p []byte) (int, error) {
	if m.readErr != nil {
		return 0, m.readErr
	}
	if m.emptyReads > 0 {
		m.emptyReads--
		return 0, nil
	}
	if m.rxPos < len(m.rxData) {
		n := copy(p, m.rxData[m.rxPos:])
		m.rxPos += n
		return n, nil
	}
	if m.infiniteByte {
		for i := range p {
			p[i] = m.infiniteByteVal
		}
		return len(p), nil
	}
	if len(m.infiniteFrame) > 0 {
		m.rxData = append(m.rxData, m.infiniteFrame...)
		n := copy(p, m.rxData[m.rxPos:])
		m.rxPos += n
		return n, nil
	}
	return 0, nil
}

func makeFrame(cmd uint8, param uint16) []byte {
	frame := []byte{
		startByte,
		versionByte,
		lengthByte,
		cmd,
		feedbackNotRequired,
		uint8(param >> 8),
		uint8(param & 0xFF),
		0,
		0,
		endByte,
	}
	csum := computeChecksum(frame)
	frame[frameChecksumMSBOffset] = uint8(csum >> 8)
	frame[frameChecksumLSBOffset] = uint8(csum & 0xFF)
	return frame
}

func newTestDevice(port *mockSerialPort) *Device {
	dev := New(port)
	dev.minDelayOnWrite = 0
	dev.readTimeout = 20 * time.Millisecond
	return dev
}

func TestConfigValidateAndConfigure(t *testing.T) {
	if err := DefaultConfig.Validate(); err != nil {
		t.Fatalf("DefaultConfig.Validate() = %v, want nil", err)
	}

	invalidConfigs := []struct {
		name string
		cfg  Config
		want error
	}{
		{"invalid source", Config{Source: 3}, ErrInvalidSource},
		{"invalid volume", Config{Volume: MaxVolume + 1}, ErrInvalidVolume},
		{"invalid EQ", Config{EQ: EQBass + 1}, ErrInvalidEQ},
		{"invalid gain", Config{Gain: MaxGain + 1}, ErrInvalidGain},
		{"negative write delay", Config{WriteDelay: -time.Millisecond}, ErrInvalidConfig},
		{"negative read timeout", Config{ReadTimeout: -time.Millisecond}, ErrInvalidConfig},
		{"negative storage timeout", Config{StorageTimeout: -time.Millisecond}, ErrInvalidConfig},
	}

	for _, tc := range invalidConfigs {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.cfg.Validate(); !errors.Is(err, tc.want) {
				t.Errorf("Validate() = %v, want %v", err, tc.want)
			}
			port := &mockSerialPort{}
			dev := newTestDevice(port)
			if err := dev.Configure(tc.cfg); !errors.Is(err, tc.want) {
				t.Errorf("Configure() = %v, want %v", err, tc.want)
			}
			if port.txBuf.Len() != 0 {
				t.Errorf("Configure() with invalid config wrote %x", port.txBuf.Bytes())
			}
		})
	}

	port := &mockSerialPort{
		onWriteRx: makeFrame(cmdQueryStorage, uint16(StorageSD)),
	}
	dev := New(port)
	cfg := Config{
		Source:         SourceSD,
		Volume:         12,
		EQ:             EQBass,
		DAC:            true,
		GainEnable:     true,
		Gain:           4,
		Reset:          true,
		WriteDelay:     time.Microsecond,
		ReadTimeout:    20 * time.Millisecond,
		StorageTimeout: 50 * time.Millisecond,
	}
	if err := dev.Configure(cfg); err != nil {
		t.Fatalf("Configure() = %v, want nil", err)
	}

	var want []byte
	want = append(want, makeFrame(cmdReset, 0)...)
	want = append(want, makeFrame(cmdQueryStorage, 0)...)
	want = append(want, makeFrame(cmdPlaybackSource, uint16(SourceSD))...)
	want = append(want, makeFrame(cmdVolume, 12)...)
	want = append(want, makeFrame(cmdEQ, uint16(EQBass))...)
	want = append(want, makeFrame(cmdDAC, 0)...)
	want = append(want, makeFrame(cmdAmplificationGain, 0x0104)...)
	if !bytes.Equal(port.txBuf.Bytes(), want) {
		t.Errorf("Configure() tx = %x, want %x", port.txBuf.Bytes(), want)
	}
}

func TestCommandFrames(t *testing.T) {
	tests := []struct {
		name  string
		call  func(d *Device) error
		cmd   uint8
		param uint16
	}{
		{"PlayNextTrack", func(d *Device) error { return d.PlayNextTrack() }, cmdPlayNext, 0},
		{"PlayPreviousTrack", func(d *Device) error { return d.PlayPreviousTrack() }, cmdPlayPrevious, 0},
		{"PlayRootTrack", func(d *Device) error { return d.PlayRootTrack(42) }, cmdPlayRootTrack, 42},
		{"PlayFolderTrack", func(d *Device) error { return d.PlayFolderTrack(2, 5) }, cmdPlayFolderTrack, 0x0205},
		{"Play3KFolderTrack", func(d *Device) error { return d.Play3KFolderTrack(10, 3000) }, cmdPlayTrack3K, (10 << 12) | 3000},
		{"PlayMP3FolderTrack", func(d *Device) error { return d.PlayMP3FolderTrack(7) }, cmdPlayMP3Folder, 7},
		{"PlayAdvertFolder", func(d *Device) error { return d.PlayAdvertFolder(3) }, cmdPlayAdvert, 3},
		{"StopAdvert", func(d *Device) error { return d.StopAdvert() }, cmdStopAdvert, 0},
		{"Stop", func(d *Device) error { return d.Stop() }, cmdStop, 0},
		{"SetVolume", func(d *Device) error { return d.SetVolume(15) }, cmdVolume, 15},
		{"SetAmplificationGain", func(d *Device) error { return d.SetAmplificationGain(true, 10) }, cmdAmplificationGain, 0x010A},
		{"VolumeUp", func(d *Device) error { return d.VolumeUp() }, cmdVolumeUp, 0},
		{"VolumeDown", func(d *Device) error { return d.VolumeDown() }, cmdVolumeDown, 0},
		{"SetEQ", func(d *Device) error { return d.SetEQ(EQBass) }, cmdEQ, uint16(EQBass)},
		{"LoopTrack", func(d *Device) error { return d.LoopTrack(9) }, cmdPlaybackMode, 9},
		{"Sleep", func(d *Device) error { return d.Sleep() }, cmdSleepMode, 0},
		{"Reset", func(d *Device) error { return d.Reset() }, cmdReset, 0},
		{"Resume", func(d *Device) error { return d.Resume() }, cmdResumePlayback, 0},
		{"Pause", func(d *Device) error { return d.Pause() }, cmdPause, 0},
		{"StartRepeatPlayback", func(d *Device) error { return d.StartRepeatPlayback() }, cmdRepeatPlay, 1},
		{"StopRepeatPlayback", func(d *Device) error { return d.StopRepeatPlayback() }, cmdRepeatPlay, 0},
		{"RepeatFolder", func(d *Device) error { return d.RepeatFolder(4) }, cmdRepeatFolder, 4},
		{"RandomPlaybackAll", func(d *Device) error { return d.RandomPlaybackAll() }, cmdPlayRandomAll, 0},
		{"StartRepeatCurrentTrack", func(d *Device) error { return d.StartRepeatCurrentTrack() }, cmdRepeatCurrent, 0},
		{"StopRepeatCurrentTrack", func(d *Device) error { return d.StopRepeatCurrentTrack() }, cmdRepeatCurrent, 1},
		{"StartDAC", func(d *Device) error { return d.StartDAC() }, cmdDAC, 0},
		{"StopDAC", func(d *Device) error { return d.StopDAC() }, cmdDAC, 1},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			port := &mockSerialPort{}
			dev := newTestDevice(port)
			if err := tc.call(dev); err != nil {
				t.Fatalf("%s() = %v, want nil", tc.name, err)
			}

			want := makeFrame(tc.cmd, tc.param)
			got := port.txBuf.Bytes()
			if !bytes.Equal(got, want) {
				t.Errorf("tx frame = %x, want %x", got, want)
			}
		})
	}
}

func TestInvalidArgumentsDoNotWrite(t *testing.T) {
	port := &mockSerialPort{}
	dev := newTestDevice(port)

	checks := []struct {
		name string
		err  error
		want error
	}{
		{"PlayRootTrack 0", dev.PlayRootTrack(0), ErrInvalidTrack},
		{"PlayRootTrack 3001", dev.PlayRootTrack(3001), ErrInvalidTrack},
		{"PlayFolderTrack folder 0", dev.PlayFolderTrack(0, 1), ErrInvalidFolder},
		{"PlayFolderTrack folder 100", dev.PlayFolderTrack(100, 1), ErrInvalidFolder},
		{"PlayFolderTrack track 0", dev.PlayFolderTrack(1, 0), ErrInvalidTrack},
		{"Play3KFolderTrack folder 0", dev.Play3KFolderTrack(0, 1), ErrInvalidFolder},
		{"Play3KFolderTrack folder 16", dev.Play3KFolderTrack(16, 1), ErrInvalidFolder},
		{"Play3KFolderTrack track 0", dev.Play3KFolderTrack(1, 0), ErrInvalidTrack},
		{"Play3KFolderTrack track 3001", dev.Play3KFolderTrack(1, 3001), ErrInvalidTrack},
		{"PlayMP3FolderTrack 0", dev.PlayMP3FolderTrack(0), ErrInvalidTrack},
		{"PlayAdvertFolder 3001", dev.PlayAdvertFolder(3001), ErrInvalidTrack},
		{"LoopTrack 0", dev.LoopTrack(0), ErrInvalidTrack},
		{"RepeatFolder 0", dev.RepeatFolder(0), ErrInvalidFolder},
		{"RepeatFolder 100", dev.RepeatFolder(100), ErrInvalidFolder},
		{"SetVolume 31", dev.SetVolume(31), ErrInvalidVolume},
		{"SetAmplificationGain 32", dev.SetAmplificationGain(true, 32), ErrInvalidGain},
		{"SetEQ 6", dev.SetEQ(6), ErrInvalidEQ},
		{"SelectPlaybackSource 0", dev.SelectPlaybackSource(0), ErrInvalidSource},
		{"SelectPlaybackSource 3", dev.SelectPlaybackSource(3), ErrInvalidSource},
	}

	for _, tc := range checks {
		if !errors.Is(tc.err, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, tc.err, tc.want)
		}
	}
	if _, err := dev.GetFolderTrackCount(0); !errors.Is(err, ErrInvalidFolder) {
		t.Errorf("GetFolderTrackCount(0): got %v, want %v", err, ErrInvalidFolder)
	}
	if _, err := dev.GetFolderTrackCount(100); !errors.Is(err, ErrInvalidFolder) {
		t.Errorf("GetFolderTrackCount(100): got %v, want %v", err, ErrInvalidFolder)
	}

	if port.txBuf.Len() != 0 {
		t.Errorf("expected no bytes written for invalid args, got %x", port.txBuf.Bytes())
	}
}

func TestQueriesAndConnected(t *testing.T) {
	port := &mockSerialPort{rxData: makeFrame(cmdGetVolume, 20)}
	dev := newTestDevice(port)
	if !dev.Connected() {
		t.Fatal("expected Connected() to return true")
	}

	port = &mockSerialPort{}
	dev = newTestDevice(port)
	if dev.Connected() {
		t.Fatal("expected Connected() to return false on timeout")
	}

	port = &mockSerialPort{rxData: makeFrame(cmdGetVolume, 20)}
	dev = newTestDevice(port)
	vol, err := dev.GetVolume()
	if err != nil || vol != 20 {
		t.Fatalf("GetVolume() = (%d, %v), want (20, nil)", vol, err)
	}

	port = &mockSerialPort{rxData: makeFrame(cmdGetSDRootTrackCount, 123)}
	dev = newTestDevice(port)
	tracks, err := dev.GetSDTrackCount()
	if err != nil || tracks != 123 {
		t.Fatalf("GetSDTrackCount() = (%d, %v), want (123, nil)", tracks, err)
	}

	port = &mockSerialPort{rxData: makeFrame(cmdGetFolderTrackCount, 12)}
	dev = newTestDevice(port)
	ftracks, err := dev.GetFolderTrackCount(1)
	if err != nil || ftracks != 12 {
		t.Fatalf("GetFolderTrackCount(1) = (%d, %v), want (12, nil)", ftracks, err)
	}

	port = &mockSerialPort{rxData: makeFrame(cmdError, 0x06)}
	dev = newTestDevice(port)
	if _, err := dev.GetFolderTrackCount(99); !errors.Is(err, ErrTrackNotFound) {
		t.Fatalf("GetFolderTrackCount(99) err = %v, want %v", err, ErrTrackNotFound)
	}

	port = &mockSerialPort{rxData: makeFrame(cmdError, 0x01)}
	dev = newTestDevice(port)
	if _, err := dev.GetVolume(); !errors.Is(err, ErrModuleBusy) {
		t.Fatalf("GetVolume() err = %v, want %v", err, ErrModuleBusy)
	}

	port = &mockSerialPort{rxData: makeFrame(cmdSDTrackFinished, 5)}
	dev = newTestDevice(port)
	if _, err := dev.GetSDTrackCount(); !errors.Is(err, ErrTimeout) {
		t.Fatalf("GetSDTrackCount() on mismatched async frame err = %v, want %v", err, ErrTimeout)
	}

	rx := append(makeFrame(cmdSDTrackFinished, 2), makeFrame(cmdGetCurrentSDTrack, 2)...)
	port = &mockSerialPort{rxData: rx}
	dev = newTestDevice(port)
	if track, err := dev.GetCurrentSDTrack(); err != nil || track != 2 {
		t.Fatalf("GetCurrentSDTrack() after async frame = (%d, %v), want (2, nil)", track, err)
	}
}

func TestNonBlockingReadAndTimeouts(t *testing.T) {
	port := &mockSerialPort{
		rxData:     makeFrame(cmdGetEQ, uint16(EQRock)),
		emptyReads: 3,
	}
	dev := newTestDevice(port)
	eq, err := dev.GetEQ()
	if err != nil || eq != EQRock {
		t.Fatalf("GetEQ() with empty reads = (%d, %v), want (%d, nil)", eq, err, EQRock)
	}

	port = &mockSerialPort{}
	dev = newTestDevice(port)
	if _, err := dev.GetEQ(); !errors.Is(err, ErrTimeout) {
		t.Fatalf("GetEQ() on empty read err = %v, want %v", err, ErrTimeout)
	}

	port = &mockSerialPort{infiniteByte: true, infiniteByteVal: 0xFF}
	dev = newTestDevice(port)
	if _, err := dev.GetEQ(); !errors.Is(err, ErrTimeout) {
		t.Fatalf("GetEQ() on continuous noise err = %v, want %v", err, ErrTimeout)
	}

	port = &mockSerialPort{infiniteFrame: makeFrame(cmdSDTrackFinished, 1)}
	dev = newTestDevice(port)
	if _, err := dev.GetEQ(); !errors.Is(err, ErrTimeout) {
		t.Fatalf("GetEQ() on continuous async frames err = %v, want %v", err, ErrTimeout)
	}
}

func TestWaitStorageReady(t *testing.T) {
	port := &mockSerialPort{
		rxData:    []byte{0xFF, 0x00},
		onWriteRx: makeFrame(cmdQueryStorage, uint16(StorageSD)),
	}
	dev := newTestDevice(port)
	if err := dev.WaitStorageReady(50 * time.Millisecond); err != nil {
		t.Fatalf("WaitStorageReady() = %v, want nil", err)
	}

	port = &mockSerialPort{}
	dev = newTestDevice(port)
	if err := dev.WaitStorageReady(15 * time.Millisecond); !errors.Is(err, ErrTimeout) {
		t.Fatalf("WaitStorageReady() = %v, want %v", err, ErrTimeout)
	}
}

func TestReadAndWriteErrors(t *testing.T) {
	writeErr := errors.New("write failed")
	port := &mockSerialPort{writeErr: writeErr}
	dev := newTestDevice(port)
	if _, err := dev.GetVolume(); !errors.Is(err, writeErr) {
		t.Fatalf("GetVolume() on write error = %v, want %v", err, writeErr)
	}

	readErr := errors.New("read failed")
	port = &mockSerialPort{readErr: readErr}
	dev = newTestDevice(port)
	if _, err := dev.GetVolume(); !errors.Is(err, readErr) {
		t.Fatalf("GetVolume() on read error = %v, want %v", err, readErr)
	}
}

func TestFrameSyncAndInvalidFrames(t *testing.T) {
	orig := makeFrame(cmdGetSDRootTrackCount, 0x007E)
	withGarbage := append([]byte{0x00, 0x12, startByte, 0x00, startByte, versionByte, 0x05}, orig...)

	port := &mockSerialPort{rxData: withGarbage}
	dev := newTestDevice(port)
	tracks, err := dev.GetSDTrackCount()
	if err != nil || tracks != 0x007E {
		t.Fatalf("GetSDTrackCount() with leading garbage = (0x%x, %v), want (0x7e, nil)", tracks, err)
	}

	badCsum := makeFrame(cmdGetVolume, 10)
	badCsum[frameChecksumLSBOffset] ^= 0xFF
	port = &mockSerialPort{rxData: badCsum}
	dev = newTestDevice(port)
	if _, err := dev.GetVolume(); !errors.Is(err, ErrChecksum) {
		t.Fatalf("bad checksum err = %v, want %v", err, ErrChecksum)
	}

	badEnd := makeFrame(cmdGetVolume, 10)
	badEnd[frameEndOffset] = 0x00
	port = &mockSerialPort{rxData: badEnd}
	dev = newTestDevice(port)
	if _, err := dev.GetVolume(); !errors.Is(err, ErrInvalidFrame) {
		t.Fatalf("bad end byte err = %v, want %v", err, ErrInvalidFrame)
	}
}

func TestDiscard(t *testing.T) {
	port := &mockSerialPort{rxData: []byte{1, 2, 3, 4, 5}}
	dev := newTestDevice(port)
	dev.Discard()
	if port.rxPos != len(port.rxData) {
		t.Errorf("Discard() read %d bytes, want %d", port.rxPos, len(port.rxData))
	}

	port = &mockSerialPort{infiniteByte: true, infiniteByteVal: 0xAA}
	dev = newTestDevice(port)
	dev.Discard()
}

func TestFolderTrackCounts(t *testing.T) {
	port := &mockSerialPort{
		rxData: []byte{0xFF, 0x00},
		onWriteQueue: [][]byte{
			makeFrame(cmdGetFolderTrackCount, 5),
			makeFrame(cmdError, 0x06),
			makeFrame(cmdGetFolderTrackCount, 8),
		},
	}
	dev := newTestDevice(port)
	var counts [3]uint16
	total := dev.FolderTrackCounts(counts[:])
	if total != 13 {
		t.Fatalf("FolderTrackCounts() total = %d, want 13", total)
	}
	want := [3]uint16{5, 0, 8}
	if counts != want {
		t.Fatalf("FolderTrackCounts() counts = %v, want %v", counts, want)
	}
}

func TestQueryStatus(t *testing.T) {
	tests := []struct {
		name    string
		frame   []byte
		want    Status
		wantErr error
	}{
		{"SD playing", makeFrame(cmdGetStatus, 0x0201), StatusPlaying, nil},
		{"SD paused", makeFrame(cmdGetStatus, 0x0202), StatusPaused, nil},
		{"SD stopped", makeFrame(cmdGetStatus, 0x0200), StatusStopped, nil},
		{"sleeping", makeFrame(cmdGetStatus, 0x1000), StatusSleeping, nil},
		{"SD finished", makeFrame(cmdSDTrackFinished, 1), StatusSDTrackFinished, nil},
		{"USB finished", makeFrame(cmdUSBTrackFinished, 1), StatusUSBTrackFinished, nil},
		{"media in", makeFrame(cmdMediaIn, 0x02), StatusMediaIn, nil},
		{"media out", makeFrame(cmdMediaOut, 0x02), StatusMediaOut, nil},
		{"track not found", makeFrame(cmdError, 0x06), 0, ErrTrackNotFound},
		{"module busy", makeFrame(cmdError, 0x01), 0, ErrModuleBusy},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			port := &mockSerialPort{rxData: tc.frame}
			dev := newTestDevice(port)
			got, _, err := dev.QueryStatus()
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("QueryStatus() err = %v, want %v", err, tc.wantErr)
			}
			if got != tc.want {
				t.Errorf("QueryStatus() = 0x%x, want 0x%x", got, tc.want)
			}
		})
	}
}

type allocFreePort struct {
	rx          [frameSize]byte
	rxPos       int
	autoRespond bool
}

func (p *allocFreePort) Write(b []byte) (int, error) {
	if p.autoRespond {
		p.rxPos = 0
	}
	return len(b), nil
}

func (p *allocFreePort) Read(b []byte) (int, error) {
	if p.rxPos >= len(p.rx) {
		return 0, nil
	}
	n := copy(b, p.rx[p.rxPos:])
	p.rxPos += n
	return n, nil
}

func TestZeroAllocations(t *testing.T) {
	port := &allocFreePort{autoRespond: true}
	copy(port.rx[:], makeFrame(cmdGetVolume, 15))
	dev := New(port)
	dev.minDelayOnWrite = 0
	dev.readTimeout = 20 * time.Millisecond

	if allocs := testing.AllocsPerRun(100, func() {
		if err := dev.SetVolume(15); err != nil {
			t.Fatal(err)
		}
	}); allocs != 0 {
		t.Errorf("SetVolume allocs = %v, want 0", allocs)
	}

	if allocs := testing.AllocsPerRun(100, func() {
		if _, err := dev.GetVolume(); err != nil {
			t.Fatal(err)
		}
	}); allocs != 0 {
		t.Errorf("GetVolume allocs = %v, want 0", allocs)
	}

	copy(port.rx[:], makeFrame(cmdGetStatus, 0x0201))
	if allocs := testing.AllocsPerRun(100, func() {
		if _, _, err := dev.QueryStatus(); err != nil {
			t.Fatal(err)
		}
	}); allocs != 0 {
		t.Errorf("QueryStatus allocs = %v, want 0", allocs)
	}

	copy(port.rx[:], makeFrame(cmdGetFolderTrackCount, 4))
	var counts [1]uint16
	if allocs := testing.AllocsPerRun(100, func() {
		if total := dev.FolderTrackCounts(counts[:]); total != 4 {
			t.Fatalf("FolderTrackCounts() = %d, want 4", total)
		}
	}); allocs != 0 {
		t.Errorf("FolderTrackCounts allocs = %v, want 0", allocs)
	}
}
