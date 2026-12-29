# AXS5106

This package reads touch points from an AXS5106 capacitive touch controller
over I2C. It is tested on the Waveshare ESP32-S3-Touch-LCD-1.47, which uses
the AXS5106L.

Use `New(bus, reset)`, then call `Configure`. Configure the bus at up to
`MaxBaudrate` (400 kHz) and the reset pin as an output first. `reset` may be nil. `Config` sets the range of the raw coordinates.
Values below 2 select the 172x320 panel of the Waveshare board.

`Read` returns the touch point in raw panel coordinates. The controller on
the Waveshare board reports one point only, with two fingers it reports one
of them. A single read can fail now and then, so skip it and read again.
`ReadTouchPoint` implements `touch.Pointer` with X and Y scaled to 0 to
0xFFFF. Mapping the points to the display rotation is left to the application.

`UseInterrupt` makes `Read` talk to the controller only after the INT pin
signals a new report. Configure INT as an input with pull-up. The datasheet
says INT stays active until the host reads the report (chapter 3). On the
Waveshare board it goes low for about 1 ms per report instead, about every
13.5 ms while touched, whether the report is read or not.

The I2C address and the report layout are from the
[Waveshare demo driver](https://github.com/waveshareteam/ESP32-S3-Touch-LCD-1.47/tree/eaaeaa3aa79828d1a4259a776760083065459817/examples/esp-idf/01_factory/components/esp_lcd_touch_axs5106).
The [AXS5106S datasheet](https://files.waveshare.com/wiki/common/AXS5106_DataSheet_EN.pdf)
gives the bus speed and the wait between register write and read.
