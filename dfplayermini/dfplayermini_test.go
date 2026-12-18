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
		StartByte,
		Version,
		Length,
		cmd,
		FeedbackNotRequired,
		uint8(param >> 8),
		uint8(param & 0xFF),
		0,
		0,
		EndByte,
	}
	var sum uint16
	for i := 1; i <= 6; i++ {
		sum += uint16(frame[i])
	}
	csum := 0xffff - sum + 1
	frame[FrameChecksumMSBOffset] = uint8(csum >> 8)
	frame[FrameChecksumLSBOffset] = uint8(csum & 0xFF)
	return frame
}

func newTestDevice(port *mockSerialPort) Device {
	dev := New(port, DebugQuiet)
	dev.minDelayOnWrite = 0
	dev.readTimeout = 20 * time.Millisecond
	return dev
}

func TestCommandFrames(t *testing.T) {
	tests := []struct {
		name  string
		call  func(d *Device)
		cmd   uint8
		param uint16
	}{
		{"PlayNextTrack", func(d *Device) { d.PlayNextTrack() }, PlayNextTrack, 0},
		{"PlayPreviousTrack", func(d *Device) { d.PlayPreviousTrack() }, PlayPreviousTrack, 0},
		{"PlayRootTrack", func(d *Device) { d.PlayRootTrack(42) }, PlayRootTrack, 42},
		{"PlayFolderTrack", func(d *Device) { d.PlayFolderTrack(2, 5) }, PlayFolderTrack, 0x0205},
		{"Play3KFolderTrack", func(d *Device) { d.Play3KFolderTrack(10, 3000) }, PlayTrack3K, (10 << 12) | 3000},
		{"PlayMP3FolderTrack", func(d *Device) { d.PlayMP3FolderTrack(7) }, PlayMp3Folder, 7},
		{"PlayAdvertFolder", func(d *Device) { d.PlayAdvertFolder(3) }, PlayAdvert, 3},
		{"StopAdvert", func(d *Device) { d.StopAdvert() }, StopAdvert, 0},
		{"Stop", func(d *Device) { d.Stop() }, Stop, 0},
		{"SetVolume", func(d *Device) { d.SetVolume(15) }, Volume, 15},
		{"SetAmplificationGain", func(d *Device) { d.SetAmplificationGain(true, 10) }, AmplificationGain, 0x010A},
		{"VolumeUp", func(d *Device) { d.VolumeUp() }, VolumeUp, 0},
		{"VolumeDown", func(d *Device) { d.VolumeDown() }, VolumeDown, 0},
		{"SetEQ", func(d *Device) { d.SetEQ(EqBass) }, Eq, EqBass},
		{"LoopTrack", func(d *Device) { d.LoopTrack(9) }, PlaybackMode, 9},
		{"Sleep", func(d *Device) { d.Sleep() }, SleepMode, 0},
		{"Reset", func(d *Device) { d.Reset() }, Reset, 0},
		{"Resume", func(d *Device) { d.Resume() }, ResumePlayback, 0},
		{"Pause", func(d *Device) { d.Pause() }, Pause, 0},
		{"StartRepeatPlayback", func(d *Device) { d.StartRepeatPlayback() }, RepeatPlay, 1},
		{"StopRepeatPlayback", func(d *Device) { d.StopRepeatPlayback() }, RepeatPlay, 0},
		{"RepeatFolder", func(d *Device) { d.RepeatFolder(4) }, RepeatFolder, 4},
		{"RandomPlaybackAll", func(d *Device) { d.RandomPlaybackAll() }, PlayRandomAll, 0},
		{"StartRepeatCurrentTrack", func(d *Device) { d.StartRepeatCurrentTrack() }, RepeatCurrent, 0},
		{"StopRepeatCurrentTrack", func(d *Device) { d.StopRepeatCurrentTrack() }, RepeatCurrent, 1},
		{"StartDAC", func(d *Device) { d.StartDAC() }, DAC, 0},
		{"StopDAC", func(d *Device) { d.StopDAC() }, DAC, 1},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			port := &mockSerialPort{}
			dev := newTestDevice(port)
			tc.call(&dev)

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

	dev.PlayFolderTrack(0, 1)
	dev.PlayFolderTrack(100, 1)
	dev.PlayFolderTrack(1, 0)
	dev.RepeatFolder(0)
	dev.RepeatFolder(100)
	if dev.Play3KFolderTrack(0, 1) {
		t.Error("expected Play3KFolderTrack(0, 1) to return false")
	}
	if dev.Play3KFolderTrack(16, 1) {
		t.Error("expected Play3KFolderTrack(16, 1) to return false")
	}
	if dev.Play3KFolderTrack(1, 0) {
		t.Error("expected Play3KFolderTrack(1, 0) to return false")
	}
	if dev.Play3KFolderTrack(1, 3001) {
		t.Error("expected Play3KFolderTrack(1, 3001) to return false")
	}
	if dev.SetAmplificationGain(true, 32) {
		t.Error("expected SetAmplificationGain(true, 32) to return false")
	}
	dev.SetEQ(6)

	if port.txBuf.Len() != 0 {
		t.Errorf("expected no bytes written for invalid args, got %x", port.txBuf.Bytes())
	}

	dev.SetVolume(35)
	want := makeFrame(Volume, 30)
	if !bytes.Equal(port.txBuf.Bytes(), want) {
		t.Errorf("SetVolume(35) tx = %x, want %x", port.txBuf.Bytes(), want)
	}
}

func TestQueries(t *testing.T) {
	port := &mockSerialPort{rxData: makeFrame(GetVolume, 20)}
	dev := newTestDevice(port)
	vol, ok := dev.GetVolume()
	if !ok || vol != 20 {
		t.Fatalf("GetVolume() = (%d, %v), want (20, true)", vol, ok)
	}

	port = &mockSerialPort{rxData: makeFrame(GetSdRootTrackCount, 123)}
	dev = newTestDevice(port)
	tracks, ok := dev.GetSDTrackCount()
	if !ok || tracks != 123 {
		t.Fatalf("GetSDTrackCount() = (%d, %v), want (123, true)", tracks, ok)
	}

	port = &mockSerialPort{rxData: makeFrame(GetFolderTrackCount, 12)}
	dev = newTestDevice(port)
	ftracks, ok := dev.GetFolderTrackCount(1)
	if !ok || ftracks != 12 {
		t.Fatalf("GetFolderTrackCount(1) = (%d, %v), want (12, true)", ftracks, ok)
	}

	port = &mockSerialPort{rxData: makeFrame(ErrorCondition, ErrorTrackNotFound)}
	dev = newTestDevice(port)
	if _, ok := dev.GetFolderTrackCount(99); ok {
		t.Fatal("expected GetFolderTrackCount on error response to return false")
	}

	port = &mockSerialPort{rxData: makeFrame(ErrorCondition, 0x01)}
	dev = newTestDevice(port)
	if _, ok := dev.GetVolume(); ok {
		t.Fatal("expected GetVolume on error response to return false")
	}

	port = &mockSerialPort{rxData: makeFrame(SdTrackFinished, 5)}
	dev = newTestDevice(port)
	if _, ok := dev.GetSDTrackCount(); ok {
		t.Fatal("expected GetSDTrackCount on mismatched async frame to return false")
	}

	rx := append(makeFrame(SdTrackFinished, 2), makeFrame(GetCurrentSdTrack, 2)...)
	port = &mockSerialPort{rxData: rx}
	dev = newTestDevice(port)
	if track, ok := dev.GetCurrentSDTrack(); !ok || track != 2 {
		t.Fatalf("GetCurrentSDTrack() after async frame = (%d, %v), want (2, true)", track, ok)
	}
}

func TestNonBlockingReadAndTimeouts(t *testing.T) {
	port := &mockSerialPort{
		rxData:     makeFrame(GetEq, EqRock),
		emptyReads: 3,
	}
	dev := newTestDevice(port)
	eq, ok := dev.GetEQ()
	if !ok || eq != EqRock {
		t.Fatalf("GetEQ() with empty reads = (%d, %v), want (%d, true)", eq, ok, EqRock)
	}

	port = &mockSerialPort{}
	dev = newTestDevice(port)
	if _, ok := dev.GetEQ(); ok {
		t.Fatal("expected GetEQ() to fail on empty read timeout")
	}

	// Continuous non-StartByte noise must still honor readTimeout.
	port = &mockSerialPort{infiniteByte: true, infiniteByteVal: 0xFF}
	dev = newTestDevice(port)
	if _, ok := dev.GetEQ(); ok {
		t.Fatal("expected GetEQ() to time out on continuous garbage bytes")
	}

	// Continuous unsolicited async frames must still honor overall readTimeout.
	port = &mockSerialPort{infiniteFrame: makeFrame(SdTrackFinished, 1)}
	dev = newTestDevice(port)
	if _, ok := dev.GetEQ(); ok {
		t.Fatal("expected GetEQ() to time out on continuous async frames")
	}
}

func TestWaitStorageReady(t *testing.T) {
	port := &mockSerialPort{
		rxData:    []byte{0xFF, 0x00},
		onWriteRx: makeFrame(QueryStorage, PlaybackSourceSD),
	}
	dev := newTestDevice(port)
	if !dev.WaitStorageReady(50 * time.Millisecond) {
		t.Fatal("expected WaitStorageReady to return true when storage responds")
	}

	port = &mockSerialPort{}
	dev = newTestDevice(port)
	if dev.WaitStorageReady(15 * time.Millisecond) {
		t.Fatal("expected WaitStorageReady to return false on timeout")
	}
}

func TestReadAndWriteErrors(t *testing.T) {
	port := &mockSerialPort{writeErr: errors.New("write failed")}
	dev := newTestDevice(port)
	if _, ok := dev.GetVolume(); ok {
		t.Fatal("expected GetVolume() to fail on write error")
	}

	port = &mockSerialPort{readErr: errors.New("read failed")}
	dev = newTestDevice(port)
	if _, ok := dev.GetVolume(); ok {
		t.Fatal("expected GetVolume() to fail on read error")
	}
}

func TestFrameSyncAndInvalidFrames(t *testing.T) {
	orig := makeFrame(GetSdRootTrackCount, 0x007E)
	withGarbage := append([]byte{0x00, 0x12, StartByte, 0x00, StartByte, Version, 0x05}, orig...)

	port := &mockSerialPort{rxData: withGarbage}
	dev := newTestDevice(port)
	tracks, ok := dev.GetSDTrackCount()
	if !ok || tracks != 0x007E {
		t.Fatalf("GetSDTrackCount() with leading garbage = (0x%x, %v), want (0x7e, true)", tracks, ok)
	}

	badCsum := makeFrame(GetVolume, 10)
	badCsum[FrameChecksumLSBOffset] ^= 0xFF
	port = &mockSerialPort{rxData: badCsum}
	dev = newTestDevice(port)
	if _, ok := dev.GetVolume(); ok {
		t.Fatal("expected bad checksum frame to be rejected")
	}

	badEnd := makeFrame(GetVolume, 10)
	badEnd[FrameEndByteOffset] = 0x00
	port = &mockSerialPort{rxData: badEnd}
	dev = newTestDevice(port)
	if _, ok := dev.GetVolume(); ok {
		t.Fatal("expected bad end byte frame to be rejected")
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
			makeFrame(GetFolderTrackCount, 5),
			makeFrame(ErrorCondition, ErrorTrackNotFound),
			makeFrame(GetFolderTrackCount, 8),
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

func TestCheckTrackStatus(t *testing.T) {
	tests := []struct {
		name  string
		frame []byte
		want  uint
	}{
		{"SD playing", makeFrame(GetStatus, 0x0201), TrackPlaying},
		{"SD paused", makeFrame(GetStatus, 0x0202), TrackPaused},
		{"SD stopped", makeFrame(GetStatus, 0x0200), TrackStopped},
		{"SD finished", makeFrame(SdTrackFinished, 1), SdTrackFinished},
		{"USB finished", makeFrame(UsbTrackFinished, 1), UsbTrackFinished},
		{"Track not found", makeFrame(ErrorCondition, ErrorTrackNotFound), ErrorTrackNotFound},
		{"Media out", makeFrame(MediaOut, 0x02), MediaOut},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			port := &mockSerialPort{rxData: tc.frame}
			dev := newTestDevice(port)
			if got := dev.CheckTrackStatus(0, 0); got != tc.want {
				t.Errorf("CheckTrackStatus() = 0x%x, want 0x%x", got, tc.want)
			}
		})
	}
}

type allocFreePort struct {
	rx          [FrameSize]byte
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
	copy(port.rx[:], makeFrame(GetVolume, 15))
	dev := New(port, DebugQuiet)
	dev.minDelayOnWrite = 0
	dev.readTimeout = 20 * time.Millisecond

	if allocs := testing.AllocsPerRun(100, func() {
		dev.SetVolume(15)
	}); allocs != 0 {
		t.Errorf("SetVolume allocs = %v, want 0", allocs)
	}

	if allocs := testing.AllocsPerRun(100, func() {
		if _, ok := dev.GetVolume(); !ok {
			t.Fatal("GetVolume failed")
		}
	}); allocs != 0 {
		t.Errorf("GetVolume allocs = %v, want 0", allocs)
	}

	copy(port.rx[:], makeFrame(GetStatus, 0x0201))
	if allocs := testing.AllocsPerRun(100, func() {
		if _, _, ok := dev.QueryStatus(); !ok {
			t.Fatal("QueryStatus failed")
		}
	}); allocs != 0 {
		t.Errorf("QueryStatus allocs = %v, want 0", allocs)
	}

	copy(port.rx[:], makeFrame(GetFolderTrackCount, 4))
	var counts [1]uint16
	if allocs := testing.AllocsPerRun(100, func() {
		if total := dev.FolderTrackCounts(counts[:]); total != 4 {
			t.Fatalf("FolderTrackCounts() = %d, want 4", total)
		}
	}); allocs != 0 {
		t.Errorf("FolderTrackCounts allocs = %v, want 0", allocs)
	}
}
