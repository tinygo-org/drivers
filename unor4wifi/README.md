# unor4wifi

WiFi network driver for the Arduino UNO R4 WiFi.

The board has a Renesas RA4M1 main MCU and an ESP32-S3 WiFi module. The
ESP32-S3 runs the Arduino [uno-r4-wifi-usb-bridge][bridge] firmware. The
RA4M1 talks to it over UART (SCI1, `machine.UART3`) with an AT style
protocol. This driver speaks that protocol and implements the
[netlink](../netlink) and [netdev](../netdev) interfaces, so the standard
`net` and `crypto/tls` packages work.

Keep the stock bridge firmware on the ESP32-S3. Do not flash the ESP32-S3.

## Supported

- WiFi station mode (`ConnectModeSTA`) with WPA2 or open networks
- WiFi access point mode (`ConnectModeAP`)
- TCP client and TCP server
- TLS client (offloaded to the ESP32-S3 with its built-in CA bundle or a custom `Config.RootCA`)
- UDP
- DNS lookup

## Not supported

- TLS server
- Client certificates (mTLS)
- Socket options (`SetSockOpt` returns `netdev.ErrNotSupported`).
- BLE. The bridge has HCI pass-through commands, but this driver does not
  use them.

## Usage

```go
import (
	"tinygo.org/x/drivers/netlink"
	"tinygo.org/x/drivers/netlink/probe"
)

link, _ := probe.Probe()
err := link.NetConnect(&netlink.ConnectParams{
	Ssid:       "my-ssid",
	Passphrase: "my-passphrase",
})
```

Then use `net.Dial`, `net.Listen`, `tls.Dial` and so on. To configure a custom
CA certificate in `Config.RootCA`, construct the driver with `unor4wifi.New`
and register it with `netdev.UseNetdev` instead of calling `probe.Probe`.

TLS notes:

- The `tls.Config` passed to `tls.Dial` is ignored. The ESP32-S3 always
  verifies the server certificate and host name.
- `Config.RootCA` replaces the built-in CA bundle for every TLS connection,
  so servers signed by other CAs fail while it is set.
- Every TLS failure (bad certificate, wrong host, timeout) returns
  `netlink.ErrConnectFailed`. The bridge reports no reason.
- A read on a TLS connection returns `io.EOF` when the server closes the
  connection, with or without a TLS close_notify, and an error when the
  connection is reset.
- A TLS connect can take up to about 2 minutes, because the bridge allows
  120 s for the handshake. A typical handshake takes about 3 s.

Set `WatchdogTimeout` in `ConnectParams` to detect link loss in station
mode. The driver then polls the link status at that interval, reports
`EventNetDown` and `EventNetUp` through `NetNotify`, and reconnects. The
watchdog runs in its own goroutine. With the default of zero, link loss is
not detected.

An unknown SSID fails with `ErrConnectFailed` after about 4 s. The bridge
reports a wrong password only after roughly 10 s, so with the default
`ConnectTimeout` it still returns `ErrConnectTimeout`.

The RA4M1 has 256 KB of flash. The `net/http` package does not fit.
Use the `net` package directly, or a small client such as the `ntpclient`
or `tcpclient` examples. For an HTTP server, the heapless `httphi` router
from [lneto][lneto] fits, see the `webserver-httphi` and `webstatic-httphi`
examples.

Build with `-target=arduino-uno-r4-wifi -stack-size 4kb`. The RA4M1 has
32 KB of RAM and each goroutine gets a stack of the given size, so a much
larger stack size leaves too little heap. With 2 KB the `ntpclient` example
overflows the stack while connecting. The network examples that fit in flash
(`socket`, `tcpclient`, `tcpecho`, `ntpclient`, `tlsclient`, `webclient`,
`webserver-httphi`, `webstatic-httphi`) carry the `arduino_uno_r4_wifi`
build tag.

Socket send, receive and close do not allocate on the heap, and neither
does polling while a `Read` or `Accept` waits for data. Opening a
connection allocates a few hundred bytes.

Do not use `io.Copy` with a `net.TCPConn` on this board. It allocates a
32 KB buffer. Use a `Read`/`Write` loop with a small buffer instead.

## Protocol

Commands and response formats are defined in the bridge firmware:

- [commands.h][commands]
- [cmds_wifi_netif.h][netif] (TCP client and server)
- [cmds_wifi_SSL.h][ssl] (TLS client)
- [cmds_wifi_udp.h][udp]

Text responses look like `+CMD:<data>\r\nOK\r\n`. Binary responses from
`+CLIENTRECEIVE`, `+SSLCLIENTRECEIVE`, and `+UDPREAD` look like
`+CMD:<len>|<len bytes>OK\r\n`. Payload for `+CLIENTSEND`, `+SSLCLIENTSEND`,
`+SETCAROOT` (custom CA), and `+UDPWRITE` follows the command line as raw
bytes.

[bridge]: https://github.com/arduino/uno-r4-wifi-usb-bridge
[lneto]: https://github.com/soypat/lneto
[commands]: https://github.com/arduino/uno-r4-wifi-usb-bridge/blob/main/UNOR4USBBridge/commands.h
[netif]: https://github.com/arduino/uno-r4-wifi-usb-bridge/blob/main/UNOR4USBBridge/cmds_wifi_netif.h
[ssl]: https://github.com/arduino/uno-r4-wifi-usb-bridge/blob/main/UNOR4USBBridge/cmds_wifi_SSL.h
[udp]: https://github.com/arduino/uno-r4-wifi-usb-bridge/blob/main/UNOR4USBBridge/cmds_wifi_udp.h
