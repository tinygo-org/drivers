// Package dfplayermini provides a driver for the DFRobot DFPlayer Mini MP3 player.
// Datasheet https://github.com/DFRobot/DFRobotDFPlayerMini/blob/master/doc/FN-M16P%2BEmbedded%2BMP3%2BAudio%2BModule%2BDatasheet.pdf
package dfplayermini // import "tinygo.org/x/drivers/dfplayermini"

import (
	"errors"
	"io"
	"runtime"
	"time"
)

const (
	BaudRate        = 9600
	MaxVolume       = 30
	MaxGain         = 31
	MaxFolders      = 99
	Max3KFolders    = 15
	MaxFolderTracks = 255
	MaxTracks       = 3000
)

// EQ selects the equalizer preset (FN-M16P section 3.6.2 page 10).
type EQ uint8

const (
	EQNormal  EQ = 0x00
	EQPop     EQ = 0x01
	EQRock    EQ = 0x02
	EQJazz    EQ = 0x03
	EQClassic EQ = 0x04
	EQBass    EQ = 0x05
)

// PlaybackSource selects the active storage medium (FN-M16P section 3.6.4 page 11).
type PlaybackSource uint8

const (
	SourceUSB PlaybackSource = 0x01
	SourceSD  PlaybackSource = 0x02
)

// StorageMask is the online storage bitmask returned by GetOnlineStorage (FN-M16P section 3.4 page 7).
type StorageMask uint16

const (
	StorageUSB StorageMask = 0x01
	StorageSD  StorageMask = 0x02
	StoragePC  StorageMask = 0x04
)

// Status represents a playback state or asynchronous module event.
type Status uint8

const (
	StatusStopped          Status = 0x00
	StatusPlaying          Status = 0x01
	StatusPaused           Status = 0x02
	StatusSleeping         Status = 0x10
	StatusMediaIn          Status = 0x3A
	StatusMediaOut         Status = 0x3B
	StatusUSBTrackFinished Status = 0x3C
	StatusSDTrackFinished  Status = 0x3D
)

const (
	frameStartOffset = iota
	frameVersionOffset
	frameLengthOffset
	frameCommandOffset
	frameFeedbackOffset
	frameParamMSBOffset
	frameParamLSBOffset
	frameChecksumMSBOffset
	frameChecksumLSBOffset
	frameEndOffset
	frameSize = frameEndOffset + 1

	startByte           = 0x7E
	versionByte         = 0xFF
	lengthByte          = 0x06
	feedbackNotRequired = 0x00
	endByte             = 0xEF

	cmdPlayNext             = 0x01
	cmdPlayPrevious         = 0x02
	cmdPlayRootTrack        = 0x03
	cmdVolumeUp             = 0x04
	cmdVolumeDown           = 0x05
	cmdVolume               = 0x06
	cmdEQ                   = 0x07
	cmdPlaybackMode         = 0x08
	cmdPlaybackSource       = 0x09
	cmdSleepMode            = 0x0A
	cmdReset                = 0x0C
	cmdResumePlayback       = 0x0D
	cmdPause                = 0x0E
	cmdPlayFolderTrack      = 0x0F
	cmdAmplificationGain    = 0x10
	cmdRepeatPlay           = 0x11
	cmdPlayMP3Folder        = 0x12
	cmdPlayAdvert           = 0x13
	cmdPlayTrack3K          = 0x14
	cmdStopAdvert           = 0x15
	cmdStop                 = 0x16
	cmdRepeatFolder         = 0x17
	cmdPlayRandomAll        = 0x18
	cmdRepeatCurrent        = 0x19
	cmdDAC                  = 0x1A
	cmdMediaIn              = 0x3A
	cmdMediaOut             = 0x3B
	cmdUSBTrackFinished     = 0x3C
	cmdSDTrackFinished      = 0x3D
	cmdQueryStorage         = 0x3F
	cmdError                = 0x40
	cmdGetStatus            = 0x42
	cmdGetVolume            = 0x43
	cmdGetEQ                = 0x44
	cmdGetVersion           = 0x46
	cmdGetUSBRootTrackCount = 0x47
	cmdGetSDRootTrackCount  = 0x48
	cmdGetCurrentUSBTrack   = 0x4B
	cmdGetCurrentSDTrack    = 0x4C
	cmdGetFolderTrackCount  = 0x4E
	cmdGetFolderCount       = 0x4F

	statusSleepMSB = 0x10

	maxDiscardReads  = 64
	maxSkippedFrames = 16
	maxNoiseBytes    = 1024
)

var (
	ErrTimeout         = errors.New("dfplayermini timeout")
	ErrChecksum        = errors.New("dfplayermini invalid checksum")
	ErrInvalidFrame    = errors.New("dfplayermini invalid frame")
	ErrInvalidConfig   = errors.New("dfplayermini invalid config")
	ErrInvalidVolume   = errors.New("dfplayermini volume out of range")
	ErrInvalidEQ       = errors.New("dfplayermini invalid EQ mode")
	ErrInvalidGain     = errors.New("dfplayermini gain out of range")
	ErrInvalidSource   = errors.New("dfplayermini invalid playback source")
	ErrInvalidFolder   = errors.New("dfplayermini folder out of range")
	ErrInvalidTrack    = errors.New("dfplayermini track out of range")
	ErrUnexpectedReply = errors.New("dfplayermini unexpected response")

	// Module error responses from command 0x40 (FN-M16P section 3.4 page 7).
	ErrModuleBusy      = errors.New("dfplayermini module busy")
	ErrModuleSleeping  = errors.New("dfplayermini module in sleep mode")
	ErrSerialReceive   = errors.New("dfplayermini serial receive error")
	ErrModuleChecksum  = errors.New("dfplayermini module checksum error")
	ErrTrackOutOfScope = errors.New("dfplayermini track out of scope")
	ErrTrackNotFound   = errors.New("dfplayermini track not found")
	ErrInsertion       = errors.New("dfplayermini insertion error")
	ErrSDReadFailed    = errors.New("dfplayermini SD card read failed")
	ErrEnteredSleep    = errors.New("dfplayermini module entered sleep mode")
	ErrModuleUnknown   = errors.New("dfplayermini unknown module error")
)

// Config holds the DFPlayer Mini configuration applied by Configure.
type Config struct {
	Source         PlaybackSource
	Volume         uint8
	EQ             EQ
	DAC            bool
	GainEnable     bool
	Gain           uint8
	Reset          bool
	WriteDelay     time.Duration
	ReadTimeout    time.Duration
	StorageTimeout time.Duration
}

// DefaultConfig contains the recommended DFPlayer Mini configuration.
var DefaultConfig = Config{
	Source:         SourceSD,
	Volume:         15,
	EQ:             EQNormal,
	DAC:            true,
	Reset:          true,
	WriteDelay:     80 * time.Millisecond,
	ReadTimeout:    500 * time.Millisecond,
	StorageTimeout: 3 * time.Second,
}

// Validate checks that all configuration values are within valid datasheet ranges.
func (c Config) Validate() error {
	if c.Source != 0 && c.Source != SourceUSB && c.Source != SourceSD {
		return ErrInvalidSource
	}
	if c.Volume > MaxVolume {
		return ErrInvalidVolume
	}
	if c.EQ > EQBass {
		return ErrInvalidEQ
	}
	if c.Gain > MaxGain {
		return ErrInvalidGain
	}
	if c.WriteDelay < 0 || c.ReadTimeout < 0 || c.StorageTimeout < 0 {
		return ErrInvalidConfig
	}
	return nil
}

// Device wraps a serial connection to a DFPlayer Mini module.
type Device struct {
	port            io.ReadWriter
	minDelayOnWrite time.Duration
	readTimeout     time.Duration
	rx              [frameSize]byte
	tx              [frameSize]byte
	tempRx          [1]byte
}

// New returns a new DFPlayer Mini device without performing I/O.
func New(port io.ReadWriter) *Device {
	d := &Device{
		port:            port,
		minDelayOnWrite: DefaultConfig.WriteDelay,
		readTimeout:     DefaultConfig.ReadTimeout,
	}
	d.tx[frameStartOffset] = startByte
	d.tx[frameVersionOffset] = versionByte
	d.tx[frameLengthOffset] = lengthByte
	d.tx[frameFeedbackOffset] = feedbackNotRequired
	d.tx[frameEndOffset] = endByte
	return d
}

// Configure validates and applies the configuration to the module.
func (d *Device) Configure(cfg Config) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	if cfg.WriteDelay > 0 {
		d.minDelayOnWrite = cfg.WriteDelay
	} else {
		d.minDelayOnWrite = DefaultConfig.WriteDelay
	}
	if cfg.ReadTimeout > 0 {
		d.readTimeout = cfg.ReadTimeout
	} else {
		d.readTimeout = DefaultConfig.ReadTimeout
	}
	storageTimeout := cfg.StorageTimeout
	if storageTimeout == 0 {
		storageTimeout = DefaultConfig.StorageTimeout
	}

	if cfg.Reset {
		if err := d.Reset(); err != nil {
			return err
		}
		if err := d.WaitStorageReady(storageTimeout); err != nil {
			return err
		}
	}
	if cfg.Source != 0 {
		if err := d.SelectPlaybackSource(cfg.Source); err != nil {
			return err
		}
	}
	if err := d.SetVolume(cfg.Volume); err != nil {
		return err
	}
	if err := d.SetEQ(cfg.EQ); err != nil {
		return err
	}
	if cfg.DAC {
		if err := d.StartDAC(); err != nil {
			return err
		}
	} else {
		if err := d.StopDAC(); err != nil {
			return err
		}
	}
	return d.SetAmplificationGain(cfg.GainEnable, cfg.Gain)
}

// Connected reports whether the module responds to a status query.
func (d *Device) Connected() bool {
	_, err := d.GetVolume()
	return err == nil
}

// PlayNextTrack plays the next track in the internal track list.
func (d *Device) PlayNextTrack() error {
	return d.writeCommand16(cmdPlayNext, 0)
}

// PlayPreviousTrack plays the previous track in the internal track list.
func (d *Device) PlayPreviousTrack() error {
	return d.writeCommand16(cmdPlayPrevious, 0)
}

// PlayRootTrack plays a track (1 to 3000) in the root directory.
func (d *Device) PlayRootTrack(track uint16) error {
	if track < 1 || track > MaxTracks {
		return ErrInvalidTrack
	}
	return d.writeCommand16(cmdPlayRootTrack, track)
}

// PlayFolderTrack plays a track (1 to 255) in a numbered folder (1 to 99).
func (d *Device) PlayFolderTrack(folder, track uint8) error {
	if folder < 1 || folder > MaxFolders {
		return ErrInvalidFolder
	}
	if track < 1 {
		return ErrInvalidTrack
	}
	return d.writeCommand(cmdPlayFolderTrack, folder, track)
}

// Play3KFolderTrack plays a track (1 to 3000) in a numbered folder (1 to 15).
func (d *Device) Play3KFolderTrack(folder uint8, track uint16) error {
	if folder < 1 || folder > Max3KFolders {
		return ErrInvalidFolder
	}
	if track < 1 || track > MaxTracks {
		return ErrInvalidTrack
	}
	param := (uint16(folder) << 12) | (track & 0x0FFF)
	return d.writeCommand16(cmdPlayTrack3K, param)
}

// PlayMP3FolderTrack plays a track (1 to 3000) in the mp3 folder.
func (d *Device) PlayMP3FolderTrack(track uint16) error {
	if track < 1 || track > MaxTracks {
		return ErrInvalidTrack
	}
	return d.writeCommand16(cmdPlayMP3Folder, track)
}

// PlayAdvertFolder plays an advertisement track (1 to 3000) in the advert folder.
func (d *Device) PlayAdvertFolder(track uint16) error {
	if track < 1 || track > MaxTracks {
		return ErrInvalidTrack
	}
	return d.writeCommand16(cmdPlayAdvert, track)
}

// StopAdvert stops the active advertisement and resumes the interrupted track.
func (d *Device) StopAdvert() error {
	return d.writeCommand16(cmdStopAdvert, 0)
}

// Stop stops all playback.
func (d *Device) Stop() error {
	return d.writeCommand16(cmdStop, 0)
}

// SetVolume sets the playback volume (0 to 30).
func (d *Device) SetVolume(vol uint8) error {
	if vol > MaxVolume {
		return ErrInvalidVolume
	}
	return d.writeCommand16(cmdVolume, uint16(vol))
}

// SetAmplificationGain configures amplification gain (0 to 31).
func (d *Device) SetAmplificationGain(enable bool, gain uint8) error {
	if gain > MaxGain {
		return ErrInvalidGain
	}
	var msb uint8
	if enable {
		msb = 0x01
	}
	return d.writeCommand(cmdAmplificationGain, msb, gain)
}

// VolumeUp increments the volume by one step.
func (d *Device) VolumeUp() error {
	return d.writeCommand16(cmdVolumeUp, 0)
}

// VolumeDown decrements the volume by one step.
func (d *Device) VolumeDown() error {
	return d.writeCommand16(cmdVolumeDown, 0)
}

// SetEQ sets the equalizer preset.
func (d *Device) SetEQ(eq EQ) error {
	if eq > EQBass {
		return ErrInvalidEQ
	}
	return d.writeCommand16(cmdEQ, uint16(eq))
}

// LoopTrack plays a single track (1 to 3000) repeatedly.
func (d *Device) LoopTrack(track uint16) error {
	if track < 1 || track > MaxTracks {
		return ErrInvalidTrack
	}
	return d.writeCommand16(cmdPlaybackMode, track)
}

// SelectPlaybackSource selects the storage device and waits 200ms per FN-M16P section 3.6.4 page 11.
func (d *Device) SelectPlaybackSource(src PlaybackSource) error {
	if src != SourceUSB && src != SourceSD {
		return ErrInvalidSource
	}
	if err := d.writeCommand16(cmdPlaybackSource, uint16(src)); err != nil {
		return err
	}
	time.Sleep(200 * time.Millisecond)
	return nil
}

// Sleep enters sleep mode.
func (d *Device) Sleep() error {
	return d.writeCommand16(cmdSleepMode, 0)
}

// Reset resets the player module.
func (d *Device) Reset() error {
	return d.writeCommand16(cmdReset, 0)
}

// Resume resumes paused playback.
func (d *Device) Resume() error {
	return d.writeCommand16(cmdResumePlayback, 0)
}

// Pause pauses playback.
func (d *Device) Pause() error {
	return d.writeCommand16(cmdPause, 0)
}

// StartRepeatPlayback enables repeat playback across all tracks.
func (d *Device) StartRepeatPlayback() error {
	return d.writeCommand16(cmdRepeatPlay, 1)
}

// StopRepeatPlayback disables repeat playback across all tracks.
func (d *Device) StopRepeatPlayback() error {
	return d.writeCommand16(cmdRepeatPlay, 0)
}

// RepeatFolder repeats playback of a numbered folder (1 to 99).
func (d *Device) RepeatFolder(folder uint8) error {
	if folder < 1 || folder > MaxFolders {
		return ErrInvalidFolder
	}
	return d.writeCommand16(cmdRepeatFolder, uint16(folder))
}

// RandomPlaybackAll starts random playback across all tracks on the storage device.
func (d *Device) RandomPlaybackAll() error {
	return d.writeCommand16(cmdPlayRandomAll, 0)
}

// StartRepeatCurrentTrack repeats the currently playing track.
func (d *Device) StartRepeatCurrentTrack() error {
	return d.writeCommand16(cmdRepeatCurrent, 0)
}

// StopRepeatCurrentTrack stops repeating the current track.
func (d *Device) StopRepeatCurrentTrack() error {
	return d.writeCommand16(cmdRepeatCurrent, 1)
}

// StartDAC enables the DAC output.
func (d *Device) StartDAC() error {
	return d.writeCommand16(cmdDAC, 0)
}

// StopDAC disables the DAC output (high impedance).
func (d *Device) StopDAC() error {
	return d.writeCommand16(cmdDAC, 1)
}

// QueryStatus queries the module status and returns the status, raw parameter, and any error.
func (d *Device) QueryStatus() (Status, uint16, error) {
	respCmd, param, err := d.query(cmdGetStatus, 0, 0)
	if err != nil {
		return 0, 0, err
	}
	switch respCmd {
	case cmdError:
		return 0, param, moduleError(param)
	case cmdMediaIn:
		return StatusMediaIn, param, nil
	case cmdMediaOut:
		return StatusMediaOut, param, nil
	case cmdUSBTrackFinished:
		return StatusUSBTrackFinished, param, nil
	case cmdSDTrackFinished:
		return StatusSDTrackFinished, param, nil
	case cmdGetStatus:
		if uint8(param>>8) == statusSleepMSB {
			return StatusSleeping, param, nil
		}
		switch Status(param & 0x00FF) {
		case StatusStopped:
			return StatusStopped, param, nil
		case StatusPlaying:
			return StatusPlaying, param, nil
		case StatusPaused:
			return StatusPaused, param, nil
		}
	}
	return 0, param, ErrUnexpectedReply
}

// GetOnlineStorage returns the online storage bitmask.
func (d *Device) GetOnlineStorage() (StorageMask, error) {
	result, err := d.queryExpected(cmdQueryStorage, 0, 0)
	if err != nil {
		return 0, err
	}
	return StorageMask(result), nil
}

// GetVolume returns the current volume setting.
func (d *Device) GetVolume() (uint8, error) {
	result, err := d.queryExpected(cmdGetVolume, 0, 0)
	if err != nil {
		return 0, err
	}
	return uint8(result), nil
}

// GetEQ returns the current equalizer preset.
func (d *Device) GetEQ() (EQ, error) {
	result, err := d.queryExpected(cmdGetEQ, 0, 0)
	if err != nil {
		return 0, err
	}
	return EQ(result), nil
}

// GetVersion returns the module firmware version.
func (d *Device) GetVersion() (uint16, error) {
	return d.queryExpected(cmdGetVersion, 0, 0)
}

// GetUSBTrackCount returns the total track count on the USB drive.
func (d *Device) GetUSBTrackCount() (uint16, error) {
	return d.queryExpected(cmdGetUSBRootTrackCount, 0, 0)
}

// GetSDTrackCount returns the total track count on the SD card.
func (d *Device) GetSDTrackCount() (uint16, error) {
	return d.queryExpected(cmdGetSDRootTrackCount, 0, 0)
}

// GetCurrentUSBTrack returns the physical index of the current USB track.
func (d *Device) GetCurrentUSBTrack() (uint16, error) {
	return d.queryExpected(cmdGetCurrentUSBTrack, 0, 0)
}

// GetCurrentSDTrack returns the physical index of the current SD card track.
func (d *Device) GetCurrentSDTrack() (uint16, error) {
	return d.queryExpected(cmdGetCurrentSDTrack, 0, 0)
}

// GetFolderTrackCount returns the number of tracks in a numbered folder (1 to 99).
func (d *Device) GetFolderTrackCount(folder uint8) (uint16, error) {
	if folder < 1 || folder > MaxFolders {
		return 0, ErrInvalidFolder
	}
	return d.queryExpected(cmdGetFolderTrackCount, 0, folder)
}

// GetFolderCount returns the number of root folders on the current storage device.
func (d *Device) GetFolderCount() (uint16, error) {
	return d.queryExpected(cmdGetFolderCount, 0, 0)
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
// up to MaxFolders and returns the total track count.
func (d *Device) FolderTrackCounts(dst []uint16) uint16 {
	d.Discard()
	limit := len(dst)
	if limit > MaxFolders {
		limit = MaxFolders
	}
	var total uint16
	for i := 0; i < limit; i++ {
		files, err := d.GetFolderTrackCount(uint8(i + 1))
		if err == nil {
			dst[i] = files
			total += files
		} else {
			dst[i] = 0
		}
	}
	d.Discard()
	return total
}

// WaitStorageReady waits up to timeout for online storage to be reported after a reset.
func (d *Device) WaitStorageReady(timeout time.Duration) error {
	if timeout <= 0 {
		timeout = DefaultConfig.StorageTimeout
	}
	const pollInterval = 100 * time.Millisecond
	deadline := time.Now().Add(timeout)
	maxRetries := int(timeout/pollInterval) + 2
	if maxRetries < 10 {
		maxRetries = 10
	}
	d.Discard()
	for retries := maxRetries; retries > 0; retries-- {
		if _, err := d.GetOnlineStorage(); err == nil {
			return nil
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return ErrTimeout
		}
		if remaining < pollInterval {
			time.Sleep(remaining)
		} else {
			time.Sleep(pollInterval)
		}
	}
	return ErrTimeout
}

func (d *Device) writeCommand(cmd, msb, lsb uint8) error {
	d.tx[frameCommandOffset] = cmd
	d.tx[frameParamMSBOffset] = msb
	d.tx[frameParamLSBOffset] = lsb
	return d.write()
}

func (d *Device) writeCommand16(cmd uint8, param uint16) error {
	d.tx[frameCommandOffset] = cmd
	d.setUint16(frameParamMSBOffset, param)
	return d.write()
}

func (d *Device) query(cmd, msb, lsb uint8) (uint8, uint16, error) {
	if err := d.writeCommand(cmd, msb, lsb); err != nil {
		return 0, 0, err
	}
	return d.readFrame(time.Now().Add(d.readTimeout))
}

func (d *Device) queryExpected(cmd, msb, lsb uint8) (uint16, error) {
	if err := d.writeCommand(cmd, msb, lsb); err != nil {
		return 0, err
	}

	deadline := time.Now().Add(d.readTimeout)
	for retries := maxSkippedFrames; retries > 0; retries-- {
		respCmd, param, err := d.readFrame(deadline)
		if err != nil {
			return 0, err
		}
		if respCmd == cmd {
			return param, nil
		}
		if respCmd == cmdError {
			return 0, moduleError(param)
		}
	}
	return 0, ErrTimeout
}

func (d *Device) write() error {
	sum := computeChecksum(d.tx[:])
	d.setUint16(frameChecksumMSBOffset, sum)
	_, err := d.port.Write(d.tx[:])
	if err != nil {
		return err
	}
	if d.minDelayOnWrite > 0 {
		time.Sleep(d.minDelayOnWrite)
	}
	return nil
}

func (d *Device) readFrame(deadline time.Time) (uint8, uint16, error) {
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
	for byteCount < frameSize && emptyReads < maxEmptyReads && noiseBytes < maxNoiseBytes {
		if time.Now().After(deadline) {
			return 0, 0, ErrTimeout
		}
		var n int
		var err error
		if byteCount < 3 {
			n, err = d.port.Read(d.tempRx[:])
		} else {
			n, err = d.port.Read(d.rx[byteCount:frameSize])
		}
		if err != nil {
			return 0, 0, err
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
		case frameStartOffset:
			if b != startByte {
				noiseBytes++
				runtime.Gosched()
				continue
			}
		case frameVersionOffset:
			if b != versionByte {
				noiseBytes++
				if b == startByte {
					d.rx[0] = startByte
					byteCount = 1
				} else {
					byteCount = 0
				}
				runtime.Gosched()
				continue
			}
		case frameLengthOffset:
			if b != lengthByte {
				noiseBytes++
				if b == startByte {
					d.rx[0] = startByte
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

	if byteCount < frameSize {
		return 0, 0, ErrTimeout
	}
	if err := d.validateFrame(); err != nil {
		return 0, 0, err
	}
	return d.rx[frameCommandOffset], d.getUint16(frameParamMSBOffset), nil
}

func (d *Device) validateFrame() error {
	if d.rx[frameStartOffset] != startByte ||
		d.rx[frameVersionOffset] != versionByte ||
		d.rx[frameLengthOffset] != lengthByte ||
		d.rx[frameEndOffset] != endByte {
		return ErrInvalidFrame
	}
	if computeChecksum(d.rx[:]) != d.getUint16(frameChecksumMSBOffset) {
		return ErrChecksum
	}
	return nil
}

func computeChecksum(a []byte) uint16 {
	var sum uint16
	for i := 1; i <= 6; i++ {
		sum += uint16(a[i])
	}
	return 0xFFFF - sum + 1
}

func (d *Device) setUint16(offset uint8, v uint16) {
	d.tx[offset] = uint8(v >> 8)
	d.tx[offset+1] = uint8(v & 0xFF)
}

func (d *Device) getUint16(offset uint8) uint16 {
	return uint16(d.rx[offset])<<8 | uint16(d.rx[offset+1])
}

func moduleError(param uint16) error {
	switch param {
	case 0x01:
		return ErrModuleBusy
	case 0x02:
		return ErrModuleSleeping
	case 0x03:
		return ErrSerialReceive
	case 0x04:
		return ErrModuleChecksum
	case 0x05:
		return ErrTrackOutOfScope
	case 0x06:
		return ErrTrackNotFound
	case 0x07:
		return ErrInsertion
	case 0x08:
		return ErrSDReadFailed
	case 0x0A:
		return ErrEnteredSleep
	default:
		return ErrModuleUnknown
	}
}
