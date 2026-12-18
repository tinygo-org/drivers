package main

import (
	"machine"
	"time"

	df "tinygo.org/x/drivers/dfplayermini"
)

const (
	mp3Tx = machine.GPIO4
	mp3Rx = machine.GPIO5
)

func main() {
	mp3Serial := machine.UART1
	err := mp3Serial.Configure(machine.UARTConfig{BaudRate: df.BaudRate, TX: mp3Tx, RX: mp3Rx})
	if err != nil {
		println("UART config failed:", err.Error())
		panic(err)
	}

	time.Sleep(500 * time.Millisecond)

	player := df.New(mp3Serial)

	cfg := df.DefaultConfig
	cfg.Volume = 3
	cfg.EQ = df.EQBass
	cfg.GainEnable = true
	cfg.Gain = 2
	if err := player.Configure(cfg); err != nil {
		panic(err)
	}
	if err := player.StopRepeatPlayback(); err != nil {
		panic(err)
	}
	if err := player.PlayFolderTrack(1, 1); err != nil {
		panic(err)
	}

	for {
		status, _, err := player.QueryStatus()
		if err != nil {
			if err == df.ErrTrackNotFound {
				panic(err)
			}
			time.Sleep(100 * time.Millisecond)
			continue
		}
		switch status {
		case df.StatusSDTrackFinished:
			goto EXIT
		case df.StatusMediaOut:
			panic("Media out")
		case df.StatusPlaying:
			time.Sleep(time.Second)
		default:
			time.Sleep(100 * time.Millisecond)
		}
	}

EXIT:
	_ = player.Stop()
	_ = player.StopDAC()
	_ = player.Sleep()
}
