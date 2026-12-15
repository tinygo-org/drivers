# MFRC522 RFID Reader

TinyGo driver for the NXP MFRC522 13.56 MHz contactless RFID reader/writer over SPI.

Datasheets:
- [NXP MFRC522](https://www.nxp.com/docs/en/data-sheet/MFRC522.pdf)
- [MIFARE Classic 1K (MF1S50YYX)](https://www.nxp.com/docs/en/data-sheet/MF1S50YYX_V1.pdf)
- [NXP AN10927 (MIFARE UID handling)](https://www.nxp.com/docs/en/application-note/AN10927.pdf)

## Features

- Device configuration and presence check (`New`, `Configure`, `DefaultConfig`, `Connected`)
- Card detection (`Request`, `Wakeup`)
- ISO/IEC 14443-3 anticollision and selection for 4, 7, and 10 byte UIDs (`ReadUID`)
- MIFARE Classic authentication with Key A or Key B (`Authenticate`, `StopCrypto`)
- 16 byte block reads and writes (`ReadBlock`, `WriteBlock`)
- Card halt (`HaltA`) and antenna control (`AntennaOn`, `AntennaOff`, `GetAntennaGain`, `SetAntennaGain`)

## Wiring

- `3.3V`: 3.3V power (do not connect to 5V)
- `GND`: ground
- `SDA` (CS): GPIO configured as output
- `SCK`: SPI clock
- `MOSI`: SPI MOSI
- `MISO`: SPI MISO
- `RST`: GPIO configured as output (or pass `nil` to `New` if tied high)
- `IRQ`: unused

SPI settings are Mode 0, up to 10 MHz (4 MHz is a safe default).

## Example and Tests

See `examples/rc522-dump/main.go` for a TinyGo example that detects MIFARE Classic 1K cards and dumps all 16 sectors.

Run unit tests with:

```
go test ./rc522
```
