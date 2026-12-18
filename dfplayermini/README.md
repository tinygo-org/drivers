# DFRobot DFPlayer Mini

TinyGo driver for the DFRobot DFPlayer Mini (FN-M16P) serial MP3/WAV audio module.

Datasheet [FN-M16P Embedded MP3 Audio Module Datasheet V1.0](https://github.com/DFRobot/DFRobotDFPlayerMini/blob/master/doc/FN-M16P%2BEmbedded%2BMP3%2BAudio%2BModule%2BDatasheet.pdf)

## Usage

Create a device with `New(port)` using any `io.ReadWriter` (such as `machine.UART1`), then call `Configure(DefaultConfig)`.

## SD Card Layout

Format the SD card (up to 32 GB) as FAT16 or FAT32. File and folder names determine which playback commands apply (datasheet section 1.4, pages 2 to 3).

- Root directory (`PlayRootTrack`): `0001.mp3` through `3000.mp3`
- Numbered folders `01` through `99` (`PlayFolderTrack`): `001.mp3` through `255.mp3`
- Numbered folders `01` through `15` (`Play3KFolderTrack`): `0001.mp3` through `3000.mp3`
- `mp3` folder (`PlayMP3FolderTrack`): `0001.mp3` through `3000.mp3`
- `advert` folder (`PlayAdvertFolder`): `0001.mp3` through `3000.mp3`

## Wiring

- `VCC` (pin 1) 3.3V to 5.0V
- `GND` (pin 7 / pin 10) ground
- `RX` (pin 2) MCU UART TX (3.3V TTL, add a 1K series resistor for a 5V MCU, datasheet Figure 5-2 page 20)
- `TX` (pin 3) MCU UART RX (3.3V TTL)
- `SPK1` / `SPK2` (pins 6, 8) mono speaker up to 3W, or `DAC_R` / `DAC_L` (pins 4, 5) to headphones or an external amplifier
- `BUSY` (pin 16, optional) low while playing, high when idle

UART settings are 9600 baud, 8N1.

## Example and Tests

See `examples/dfplayermini/main.go` for a TinyGo example.

Run unit tests with

```
go test ./dfplayermini
```
