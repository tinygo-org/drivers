# JD9853

This package drives a JD9853 TFT LCD controller over 4-line SPI with 16-bit
color. It is tested on the Waveshare ESP32-S3-Touch-LCD-1.47 with its 172x320
panel.

Use `New(bus, reset, dc, cs, bl)`, then call `Configure`. Configure the bus
and set up the pins as outputs first. `reset`, `cs` and `bl` may be nil.
Without a reset pin the driver sends SLPIN and a software reset, which is not
tested on hardware.

The SPI clock must not be higher than `MaxBaudrate`, 62.5 MHz from the 16 ns
write cycle in the datasheet (chapter 10.3.3). Some targets round the
requested frequency up, so check the clock the bus really runs at. On the
ESP32-S3 a request of `MaxBaudrate` gives 40 MHz, faster was not tested.

`Config` sets the panel size and where it sits in the 240x320 frame memory.
With Width and Height both 0 it selects the 172x320 panel at column 34. The
panel of the Waveshare board needs `InvertColors: true` for correct colors,
as in the Waveshare demo.

The driver has no frame buffer. `FillRectangle`, `DrawBitmap` and `SetPixel`
write to the display directly. `Sleep` turns the backlight off and puts the
panel into sleep mode, and the image comes back on wake up.

`SetScrollArea`, `SetScroll` and `StopScroll` scroll the display in hardware,
which `tinyterm` uses. The driver only scrolls vertically (SCR_SEL = 0 in
chapter 9.2.23), which needs MV off, so it scrolls in Rotation0 and
Rotation180 only. In Rotation90 and Rotation270
`SetScroll` fails and the error comes from `Display`; tinyterm ignores it,
so use its `UseSoftwareScroll` there. Changing the rotation ends scrolling.

The init sequence is from the
[Waveshare demo driver](https://github.com/waveshareteam/ESP32-S3-Touch-LCD-1.47/blob/eaaeaa3aa79828d1a4259a776760083065459817/examples/esp-idf/01_factory/components/esp_lcd_jd9853/esp_lcd_jd9853.c#L241-L274)
and is covered by the license in `LICENSE-waveshare`. It is tuned for this
panel. Its vendor registers are not documented in the datasheet.

See the [JD9853 datasheet](https://files.waveshare.com/wiki/common/Jd9853_datasheet.pdf)
for the commands and timings.
