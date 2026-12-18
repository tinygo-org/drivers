// Package dfplayermini provides a driver for the DFRobot DFPlayer Mini MP3 player.
//
// Datasheet
// https://github.com/DFRobot/DFRobotDFPlayerMini/blob/master/doc/FN-M16P%2BEmbedded%2BMP3%2BAudio%2BModule%2BDatasheet.pdf
package dfplayermini // import "tinygo.org/x/drivers/dfplayermini"

import (
	"runtime"
	"time"
)

const (
	FrameStartByteOffset = iota
	FrameVersionOffset
	FrameLengthOffset
	FrameCommandOffset
	FrameFeedbackOffset
	FrameParamMSBOffset
	FrameParamLSBOffset
	FrameChecksumMSBOffset
	FrameChecksumLSBOffset
	FrameEndByteOffset
	FrameSize = FrameEndByteOffset + 1

	StartByte           = 0x7E
	Version             = 0xFF
	Length              = 0x06
	FeedbackRequired    = 0x01
	FeedbackNotRequired = 0x00
	EndByte             = 0xEF

	EqNormal  = 0x00
	EqPop     = 0x01
	EqRock    = 0x02
	EqJazz    = 0x03
	EqClassic = 0x04
	EqBass    = 0x05

	PlayNextTrack     = 0x01
	PlayPreviousTrack = 0x02
	PlayRootTrack     = 0x03
	VolumeUp          = 0x04
	VolumeDown        = 0x05
	Volume            = 0x06
	Eq                = 0x07
	PlaybackMode      = 0x08
	PlaybackSource    = 0x09
	SleepMode         = 0x0A

	Reset             = 0x0C
	ResumePlayback    = 0x0D
	Pause             = 0x0E
	PlayFolderTrack   = 0x0F
	AmplificationGain = 0x10
	RepeatPlay        = 0x11
	PlayMp3Folder     = 0x12
	PlayAdvert        = 0x13
	PlayTrack3K       = 0x14
	StopAdvert        = 0x15
	Stop              = 0x16
	RepeatFolder      = 0x17
	PlayRandomAll     = 0x18
	RepeatCurrent     = 0x19
	DAC               = 0x1A

	MediaIn  = 0x3A
	MediaOut = 0x3B

	ModuleAsleep = 0x1000

	TrackStopped = 0x00
	TrackPlaying = 0x01
	TrackPaused  = 0x02

	UsbTrackFinished = 0x3C
	SdTrackFinished  = 0x3D

	QueryStorage = 0x3F

	ErrorCondition       = 0x40
	ErrorTrackOutOfScope = 0x05
	ErrorTrackNotFound   = 0x06

	Feedback = 0x41

	GetStatus  = 0x42
	GetVolume  = 0x43
	GetEq      = 0x44
	GetVersion = 0x46

	GetUsbRootTrackCount = 0x47
	GetSdRootTrackCount  = 0x48

	GetCurrentUsbTrackCount = 0x4B
	GetCurrentSdTrack       = 0x4C

	GetFolderTrackCount = 0x4E
	GetFolderCount      = 0x4F

	PlaybackSourceUSB = 0x01
	PlaybackSourceSD  = 0x02

	delayOnWrite          = time.Millisecond * 80
	defaultReadTimeout    = time.Millisecond * 500
	defaultStorageTimeout = time.Second * 3

	maxDiscardReads  = 64
	maxSkippedFrames = 16
	maxNoiseBytes    = 1024

	DebugQuiet  = 0
	DebugLevel1 = 1
	DebugLevel2 = 2
)

// SerialPort abstracts a serial connection to the module.
type SerialPort interface {
	Read(p []byte) (n int, err error)
	Write(p []byte) (n int, err error)
}

// Device wraps a connection to a DFPlayer Mini module.
type Device struct {
	rx               [FrameSize]byte
	tx               [FrameSize]byte
	tempRx           [1]byte
	port             SerialPort
	debug            uint
	statusErrorCount int64
	minDelayOnWrite  time.Duration
	readTimeout      time.Duration
	trackRuntime     time.Duration
}

// New creates and initializes a DFPlayer Mini device.
func New(port SerialPort, dbg uint) Device {
	dev := Device{}
	dev.Init(port, dbg)
	return dev
}

// Init initializes internal data structures.
func (d *Device) Init(port SerialPort, dbg uint) {
	d.minDelayOnWrite = delayOnWrite
	d.readTimeout = defaultReadTimeout
	d.debug = dbg
	d.port = port
	d.tx[FrameStartByteOffset] = StartByte
	d.tx[FrameVersionOffset] = Version
	d.tx[FrameLengthOffset] = Length
	d.tx[FrameFeedbackOffset] = FeedbackNotRequired
	d.tx[FrameEndByteOffset] = EndByte
}

func (d *Device) GetDebugLevel() uint {
	return d.debug
}

func (d *Device) SetDebugLevel(level uint) {
	d.debug = level
}

// PlayNextTrack plays the next track in the internal track list.
func (d *Device) PlayNextTrack() {
	d.tx[FrameCommandOffset] = PlayNextTrack
	d.setUInt16(FrameParamMSBOffset, 0)
	d.write()
}

// PlayPreviousTrack plays the previous track in the internal track list.
func (d *Device) PlayPreviousTrack() {
	d.tx[FrameCommandOffset] = PlayPreviousTrack
	d.setUInt16(FrameParamMSBOffset, 0)
	d.write()
}

// PlayRootTrack plays a track (1 to 3000) in the root directory.
func (d *Device) PlayRootTrack(track uint16) {
	d.tx[FrameCommandOffset] = PlayRootTrack
	d.setUInt16(FrameParamMSBOffset, track)
	d.write()
}

// PlayFolderTrack plays a track (1 to 255) in a numbered folder (1 to 99).
func (d *Device) PlayFolderTrack(folder, track uint8) {
	if folder >= 1 && folder <= 99 && track >= 1 {
		d.tx[FrameCommandOffset] = PlayFolderTrack
		d.tx[FrameParamMSBOffset] = folder
		d.tx[FrameParamLSBOffset] = track
		d.write()
	}
}

// Play3KFolderTrack plays a track (1 to 3000) in a numbered folder (1 to 15).
func (d *Device) Play3KFolderTrack(folder uint8, track uint16) bool {
	if folder >= 1 && folder <= 15 && track >= 1 && track <= 3000 {
		param := (uint16(folder) << 12) | (track & 0xfff)
		d.tx[FrameCommandOffset] = PlayTrack3K
		d.setUInt16(FrameParamMSBOffset, param)
		d.write()
		return true
	}
	return false
}

// PlayMP3FolderTrack plays a track (1 to 3000) in the mp3 folder.
func (d *Device) PlayMP3FolderTrack(track uint16) {
	d.tx[FrameCommandOffset] = PlayMp3Folder
	d.setUInt16(FrameParamMSBOffset, track)
	d.write()
}

// PlayAdvertFolder plays an advertisement track (1 to 3000) in the advert folder.
func (d *Device) PlayAdvertFolder(track uint16) {
	d.tx[FrameCommandOffset] = PlayAdvert
	d.setUInt16(FrameParamMSBOffset, track)
	d.write()
}

// StopAdvert stops the active advertisement and resumes the interrupted track.
func (d *Device) StopAdvert() {
	d.tx[FrameCommandOffset] = StopAdvert
	d.setUInt16(FrameParamMSBOffset, 0)
	d.write()
}

// Stop stops all playback.
func (d *Device) Stop() {
	d.tx[FrameCommandOffset] = Stop
	d.setUInt16(FrameParamMSBOffset, 0)
	d.write()
}

// SetVolume sets the playback volume (0 to 30).
func (d *Device) SetVolume(vol uint8) {
	if vol > 30 {
		vol = 30
	}
	d.tx[FrameCommandOffset] = Volume
	d.setUInt16(FrameParamMSBOffset, uint16(vol))
	d.write()
}

// SetAmplificationGain configures amplification gain (0 to 31).
func (d *Device) SetAmplificationGain(enable bool, gain uint8) bool {
	if gain <= 31 {
		d.tx[FrameCommandOffset] = AmplificationGain
		if enable {
			d.tx[FrameParamMSBOffset] = 0x01
		} else {
			d.tx[FrameParamMSBOffset] = 0x00
		}
		d.tx[FrameParamLSBOffset] = gain
		d.write()
		return true
	}
	return false
}

// VolumeUp increments the volume by one step.
func (d *Device) VolumeUp() {
	d.tx[FrameCommandOffset] = VolumeUp
	d.setUInt16(FrameParamMSBOffset, 0)
	d.write()
}

// VolumeDown decrements the volume by one step.
func (d *Device) VolumeDown() {
	d.tx[FrameCommandOffset] = VolumeDown
	d.setUInt16(FrameParamMSBOffset, 0)
	d.write()
}

// SetEQ sets the equalizer mode (0 to 5).
func (d *Device) SetEQ(eq uint8) {
	if eq <= 5 {
		d.tx[FrameCommandOffset] = Eq
		d.setUInt16(FrameParamMSBOffset, uint16(eq))
		d.write()
	}
}

// LoopTrack plays a single track repeatedly.
func (d *Device) LoopTrack(track uint16) {
	d.tx[FrameCommandOffset] = PlaybackMode
	d.setUInt16(FrameParamMSBOffset, track)
	d.write()
}

// SelectPlaybackSource selects the active storage device and waits 200ms per FN-M16P section 3.6.4 page 11.
func (d *Device) SelectPlaybackSource(src uint8) {
	d.tx[FrameCommandOffset] = PlaybackSource
	d.setUInt16(FrameParamMSBOffset, uint16(src))
	d.write()
	time.Sleep(time.Millisecond * 200)
}

// Sleep enters sleep mode.
func (d *Device) Sleep() {
	d.tx[FrameCommandOffset] = SleepMode
	d.setUInt16(FrameParamMSBOffset, 0)
	d.write()
}

// Reset resets the player module.
func (d *Device) Reset() {
	d.tx[FrameCommandOffset] = Reset
	d.setUInt16(FrameParamMSBOffset, 0)
	d.write()
}

// Resume resumes paused playback.
func (d *Device) Resume() {
	d.tx[FrameCommandOffset] = ResumePlayback
	d.setUInt16(FrameParamMSBOffset, 0)
	d.write()
}

// Pause pauses playback.
func (d *Device) Pause() {
	d.tx[FrameCommandOffset] = Pause
	d.setUInt16(FrameParamMSBOffset, 0)
	d.write()
}

// StartRepeatPlayback enables repeat playback across all tracks.
func (d *Device) StartRepeatPlayback() {
	d.tx[FrameCommandOffset] = RepeatPlay
	d.setUInt16(FrameParamMSBOffset, 1)
	d.write()
}

// StopRepeatPlayback disables repeat playback across all tracks.
func (d *Device) StopRepeatPlayback() {
	d.tx[FrameCommandOffset] = RepeatPlay
	d.setUInt16(FrameParamMSBOffset, 0)
	d.write()
}

// RepeatFolder repeats playback of a numbered folder (1 to 99).
func (d *Device) RepeatFolder(folder uint8) {
	if folder >= 1 && folder <= 99 {
		d.tx[FrameCommandOffset] = RepeatFolder
		d.setUInt16(FrameParamMSBOffset, uint16(folder))
		d.write()
	}
}

// RandomPlaybackAll starts random playback across all tracks on the storage device.
func (d *Device) RandomPlaybackAll() {
	d.tx[FrameCommandOffset] = PlayRandomAll
	d.setUInt16(FrameParamMSBOffset, 0)
	d.write()
}

// StartRepeatCurrentTrack repeats the currently playing track.
func (d *Device) StartRepeatCurrentTrack() {
	d.tx[FrameCommandOffset] = RepeatCurrent
	d.setUInt16(FrameParamMSBOffset, 0)
	d.write()
}

// StopRepeatCurrentTrack stops repeating the current track.
func (d *Device) StopRepeatCurrentTrack() {
	d.tx[FrameCommandOffset] = RepeatCurrent
	d.setUInt16(FrameParamMSBOffset, 1)
	d.write()
}

// StartDAC enables the DAC output.
func (d *Device) StartDAC() {
	d.tx[FrameCommandOffset] = DAC
	d.setUInt16(FrameParamMSBOffset, 0)
	d.write()
}

// StopDAC disables the DAC output (high impedance).
func (d *Device) StopDAC() {
	d.tx[FrameCommandOffset] = DAC
	d.setUInt16(FrameParamMSBOffset, 1)
	d.write()
}

// QueryStatus queries the module status and returns the response command, parameter, and ok flag.
func (d *Device) QueryStatus() (uint8, uint16, bool) {
	cmd, result, ok := d.query(GetStatus, 0, 0)
	if ok {
		return cmd, result, true
	}
	return 0, 0, false
}

// GetOnlineStorage returns the online storage bitmask.
func (d *Device) GetOnlineStorage() (uint16, bool) {
	return d.queryExpected(QueryStorage, 0, 0)
}

// GetVolume returns the current volume setting.
func (d *Device) GetVolume() (uint8, bool) {
	result, ok := d.queryExpected(GetVolume, 0, 0)
	if ok {
		return uint8(result), true
	}
	return 0, false
}

// GetEQ returns the current equalizer setting.
func (d *Device) GetEQ() (uint8, bool) {
	result, ok := d.queryExpected(GetEq, 0, 0)
	if ok {
		return uint8(result), true
	}
	return 0, false
}

// GetVersion returns the module firmware version.
func (d *Device) GetVersion() (uint16, bool) {
	return d.queryExpected(GetVersion, 0, 0)
}

// GetUSBTrackCount returns the total track count on the USB drive.
func (d *Device) GetUSBTrackCount() (uint16, bool) {
	return d.queryExpected(GetUsbRootTrackCount, 0, 0)
}

// GetSDTrackCount returns the total track count on the SD card.
func (d *Device) GetSDTrackCount() (uint16, bool) {
	return d.queryExpected(GetSdRootTrackCount, 0, 0)
}

// GetCurrentUSBTrack returns the physical index of the current USB track.
func (d *Device) GetCurrentUSBTrack() (uint16, bool) {
	return d.queryExpected(GetCurrentUsbTrackCount, 0, 0)
}

// GetCurrentSDTrack returns the physical index of the current SD card track.
func (d *Device) GetCurrentSDTrack() (uint16, bool) {
	return d.queryExpected(GetCurrentSdTrack, 0, 0)
}

// GetFolderTrackCount returns the number of tracks in a numbered folder (1 to 99).
func (d *Device) GetFolderTrackCount(folder uint8) (uint16, bool) {
	return d.queryExpected(GetFolderTrackCount, 0, folder)
}

// GetFolderCount returns the number of root folders on the current storage device.
func (d *Device) GetFolderCount() (uint16, bool) {
	return d.queryExpected(GetFolderCount, 0, 0)
}

// Discard drains pending unread bytes from the serial port.
func (d *Device) Discard() {
	for retries := maxDiscardReads; retries > 0; retries-- {
		n, err := d.port.Read(d.rx[:])
		if n == 0 || err != nil {
			return
		}
		runtime.Gosched()
	}
}

// FolderTrackCounts queries numbered folders starting at 1 into dst (dst[0] is folder 1)
// up to 99 folders and returns the total track count.
func (d *Device) FolderTrackCounts(dst []uint16) uint16 {
	d.Discard()
	limit := len(dst)
	if limit > 99 {
		limit = 99
	}
	var total uint16
	for i := 0; i < limit; i++ {
		files, ok := d.GetFolderTrackCount(uint8(i + 1))
		if ok {
			dst[i] = files
			total += files
		} else {
			dst[i] = 0
		}
	}
	d.Discard()
	return total
}

// CheckTrackStatus polls QueryStatus and returns TrackPlaying, TrackPaused, TrackStopped,
// SdTrackFinished, UsbTrackFinished, MediaOut, ErrorTrackNotFound, or ErrorCondition.
func (d *Device) CheckTrackStatus(trackPlaytimeIncrement, minTrackPlaybackTime time.Duration) uint {
	cmd, param, ok := d.QueryStatus()
	if ok {
		switch cmd {
		case ErrorCondition:
			if param == ErrorTrackOutOfScope || param == ErrorTrackNotFound {
				return ErrorTrackNotFound
			}

		case MediaOut:
			return MediaOut

		case UsbTrackFinished:
			if d.trackRuntime >= minTrackPlaybackTime {
				if d.debug > 0 {
					println("USB track finished playing:", param)
				}
				d.trackRuntime = 0
				return UsbTrackFinished
			}

		case SdTrackFinished:
			if d.trackRuntime >= minTrackPlaybackTime {
				if d.debug > 0 {
					println("SD card track finished playing:", param)
				}
				d.trackRuntime = 0
				return SdTrackFinished
			}

		case GetStatus:
			switch param & 0x00FF {
			case TrackPlaying:
				d.trackRuntime = d.trackRuntime + trackPlaytimeIncrement
				time.Sleep(trackPlaytimeIncrement)
				return TrackPlaying
			case TrackStopped:
				return TrackStopped
			case TrackPaused:
				return TrackPaused
			}
		}
	} else {
		d.statusErrorCount++
		if d.debug > 0 {
			println("QueryStatus() error count:", d.statusErrorCount)
		}
	}
	return ErrorCondition
}

// WaitStorageReady waits up to timeout for online storage to be reported after a reset.
func (d *Device) WaitStorageReady(timeout time.Duration) bool {
	if timeout <= 0 {
		timeout = defaultStorageTimeout
	}
	const pollInterval = 100 * time.Millisecond
	deadline := time.Now().Add(timeout)
	maxRetries := int(timeout/pollInterval) + 2
	if maxRetries < 10 {
		maxRetries = 10
	}
	d.Discard()
	for retries := maxRetries; retries > 0; retries-- {
		_, ok := d.GetOnlineStorage()
		if ok {
			return true
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return false
		}
		if remaining < pollInterval {
			time.Sleep(remaining)
		} else {
			time.Sleep(pollInterval)
		}
	}
	return false
}

func (d *Device) query(cmd, msb, lsb uint8) (uint8, uint16, bool) {
	d.tx[FrameCommandOffset] = cmd
	d.tx[FrameParamMSBOffset] = msb
	d.tx[FrameParamLSBOffset] = lsb
	if err := d.write(); err != nil {
		return 0, 0, false
	}

	respCmd, param, valid := d.readMp3Response(time.Now().Add(d.readTimeout))
	if valid {
		return respCmd, param, true
	}
	return 0, 0, false
}

// queryExpected skips unsolicited async frames until the expected response,
// an error frame, or the overall readTimeout is reached.
func (d *Device) queryExpected(cmd, msb, lsb uint8) (uint16, bool) {
	d.tx[FrameCommandOffset] = cmd
	d.tx[FrameParamMSBOffset] = msb
	d.tx[FrameParamLSBOffset] = lsb
	if err := d.write(); err != nil {
		return 0, false
	}

	deadline := time.Now().Add(d.readTimeout)
	for retries := maxSkippedFrames; retries > 0; retries-- {
		respCmd, param, valid := d.readMp3Response(deadline)
		if !valid {
			return 0, false
		}
		if respCmd == cmd {
			return param, true
		}
		if respCmd == ErrorCondition {
			return 0, false
		}
	}
	return 0, false
}

func (d *Device) write() error {
	sum := d.computeChecksum(d.tx[:])
	d.setUInt16(FrameChecksumMSBOffset, sum)
	if d.debug >= 2 {
		printHex("tx: ", d.tx[:])
	}
	_, err := d.port.Write(d.tx[:])
	if err != nil {
		if d.debug > 0 {
			println("tx err:", err.Error())
		}
		return err
	}
	if d.minDelayOnWrite > 0 {
		time.Sleep(d.minDelayOnWrite)
	}
	return nil
}

// readMp3Response reads and validates one 10-byte response frame before deadline.
func (d *Device) readMp3Response(deadline time.Time) (uint8, uint16, bool) {
	for i := range d.rx {
		d.rx[i] = 0
	}
	maxEmptyReads := int(time.Until(deadline)/time.Millisecond) + 16
	if maxEmptyReads < 16 {
		maxEmptyReads = 16
	}
	emptyReads := 0
	noiseBytes := 0
	byteCount := 0
	for byteCount < FrameSize && emptyReads < maxEmptyReads && noiseBytes < maxNoiseBytes {
		if time.Now().After(deadline) {
			return 0, 0, false
		}
		var n int
		var err error
		if byteCount < 3 {
			n, err = d.port.Read(d.tempRx[:])
		} else {
			n, err = d.port.Read(d.rx[byteCount:FrameSize])
		}
		if err != nil {
			if d.debug > 0 {
				println("rx err:", err.Error())
			}
			return 0, 0, false
		}
		if n == 0 {
			emptyReads++
			time.Sleep(time.Millisecond)
			continue
		}
		if byteCount >= 3 {
			byteCount += n
			continue
		}
		b := d.tempRx[0]
		switch byteCount {
		case FrameStartByteOffset:
			if b != StartByte {
				noiseBytes++
				runtime.Gosched()
				continue
			}
		case FrameVersionOffset:
			if b != Version {
				noiseBytes++
				if b == StartByte {
					d.rx[0] = StartByte
					byteCount = 1
				} else {
					byteCount = 0
				}
				runtime.Gosched()
				continue
			}
		case FrameLengthOffset:
			if b != Length {
				noiseBytes++
				if b == StartByte {
					d.rx[0] = StartByte
					byteCount = 1
				} else {
					byteCount = 0
				}
				runtime.Gosched()
				continue
			}
		}
		d.rx[byteCount] = b
		byteCount++
	}
	if byteCount < FrameSize {
		return 0, 0, false
	}

	if d.debug >= 2 {
		printHex("rx: ", d.rx[:])
	}
	if d.validateChecksum() {
		if d.debug > DebugQuiet {
			d.decodeResponse()
		}
		return d.rx[FrameCommandOffset], d.getUInt16(FrameParamMSBOffset), true
	}
	if d.debug > 0 {
		printHex("bad checksum rx: ", d.rx[:])
	}

	return 0, 0, false
}

func (d *Device) validateChecksum() bool {
	if d.rx[FrameStartByteOffset] != StartByte ||
		d.rx[FrameVersionOffset] != Version ||
		d.rx[FrameLengthOffset] != Length ||
		d.rx[FrameEndByteOffset] != EndByte {
		return false
	}

	csum := d.computeChecksum(d.rx[:])
	rsum := d.getUInt16(FrameChecksumMSBOffset)
	if d.debug >= 2 {
		println("checksum calc:", csum, "rx:", rsum)
	}
	return csum == rsum
}

func (d *Device) computeChecksum(a []byte) uint16 {
	var sum uint16
	for i := 1; i <= 6; i++ {
		sum = sum + uint16(a[i])
	}
	sum = 0xffff - (sum) + 1
	return sum
}

func (d *Device) setUInt16(offset uint8, i uint16) {
	d.tx[offset] = uint8(i >> 8)
	d.tx[offset+1] = uint8(i & 0xff)
}

func (d *Device) getUInt16(offset uint8) uint16 {
	var i uint16
	i = uint16(d.rx[offset])
	i = i << 8
	i = i | uint16(d.rx[offset+1])
	return i
}

func printHex(prefix string, b []byte) {
	const hexDigits = "0123456789abcdef"
	print(prefix)
	for _, v := range b {
		hi := v >> 4
		lo := v & 0x0f
		print(hexDigits[hi:hi+1], hexDigits[lo:lo+1])
	}
	println()
}

func (d *Device) decodeResponse() {
	if d.debug < 2 && !(d.rx[FrameCommandOffset] == ErrorCondition && d.debug >= 1) {
		return
	}
	param := d.getUInt16(FrameParamMSBOffset)
	switch d.rx[FrameCommandOffset] {
	case ErrorCondition:
		switch param {
		case 0x01:
			println("!! Module busy. Initialization in progress.")
		case 0x02:
			println("!! Module is in Sleep Mode")
		case 0x03:
			println("!! Serial receiving error. Incomplete frame.")
		case 0x04:
			println("!! Incorrect checksum")
		case 0x05:
			println("!! Specified track is out of scope")
		case 0x06:
			println("!! Specified track is not found")
		case 0x07:
			println("!! Insertion error")
		case 0x08:
			println("!! SD card read operation failed")
		case 0x0A:
			println("!! Module entered Sleep Mode")
		default:
			println("!! Unknown error:", param)
		}
	case Feedback:
		println("!! Module feedback. Unsupported")
	case GetVolume, GetEq, GetUsbRootTrackCount, GetSdRootTrackCount, GetCurrentUsbTrackCount, GetCurrentSdTrack, GetFolderTrackCount, GetFolderCount:
		// Query responses
	case GetStatus:
		msb := uint8(param >> 8)
		lsb := uint8(param & 0xFF)
		switch msb {
		case 0x01:
			print(">> USB track")
		case 0x02:
			print(">> SD track")
		case 0x10:
			println(">> Module in sleep mode")
			return
		default:
			println("-> unexpected 'device' MSB param:", msb)
			return
		}
		switch lsb {
		case 0x00:
			println(" stopped")
		case 0x01:
			println(" playing")
		case 0x02:
			println(" paused")
		case 0x11:
			println()
		default:
			println(" -> unexpected LSB param:", lsb)
		}
	case MediaIn:
		switch param {
		case 0x01:
			println(">> USB flash drive is plugged in")
		case 0x02:
			println(">> SD card is plugged in")
		case 0x04:
			println(">> USB cable connected to PC is plugged in")
		}
	case MediaOut:
		switch param {
		case 0x01:
			println(">> USB flash drive removed")
		case 0x02:
			println(">> SD card removed")
		case 0x04:
			println(">> USB cable disconnected from PC")
		}
	case UsbTrackFinished:
		println(">> USB track finished playing")
	case SdTrackFinished:
		println(">> SD card track finished playing")
	case QueryStorage:
		switch param & 0x07 {
		case 0x01:
			println(">> USB flash drive online")
		case 0x02:
			println(">> SD card online")
		case 0x03:
			println(">> USB flash drive + SD card online")
		case 0x04:
			println(">> PC online")
		case 0x07:
			println(">> USB flash drive + SD card + PC online")
		}
	default:
		println(">> Unexpected command:", d.rx[FrameCommandOffset])
	}
}
