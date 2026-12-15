package axs5106

import "time"

// Address is the I2C address, from esp_lcd_touch_axs5106.h in the Waveshare
// demo.
const Address = 0x63

// MaxBaudrate is the highest I2C clock (AXS5106S datasheet 2.1.2, p. 6).
const MaxBaudrate = 400_000

// regReport starts the touch report, byte 1 is the count, bytes 2 to 5 the first point (read_data)
// https://github.com/waveshareteam/ESP32-S3-Touch-LCD-1.47/blob/eaaeaa3aa79828d1a4259a776760083065459817/examples/esp-idf/01_factory/components/esp_lcd_touch_axs5106/esp_lcd_touch_axs5106.c#L121-L157
const (
	regReport = 0x01
	reportLen = 6
)

// Default panel, the 172x320 panel of the Waveshare ESP32-S3-Touch-LCD-1.47.
const (
	defaultWidth  = 172
	defaultHeight = 320
)

const (
	// resetTime is the reset pulse and the wait after it, from the Waveshare
	// demo driver. The datasheet gives no value.
	resetTime = 10 * time.Millisecond
	// registerWait must be over 45 us, datasheet chapter 3, p. 9. Without it
	// 40 of 12000 reads failed on the Waveshare board, with 100 us none.
	registerWait = 100 * time.Microsecond
)
