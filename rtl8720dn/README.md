# RTL8720DN Driver

This package provides a driver to use a separate connected WiFi processor `RTL8720DN` for TCP/UDP communication.

## Using th RTL8720DN Driver

For now, it is only available for the `RTL8720DN` on `Wio Terminal`.
You can try the following command.

```
$ tinygo flash --target wioterminal --size short ./examples/net/webclient/
$ tinygo flash --target wioterminal --size short ./examples/net/tlsclient/
```

## RTL8720DN Firmware

Follow the steps below to update.
The firmware must be version 2.1.2 or later.

https://wiki.seeedstudio.com/Wio-Terminal-Network-Overview/


## CA certificates

Use `SetRootCA` to enable server certificate verification for TLS connections on RTL8720DN.

For `probe.Probe()` on Wio Terminal, add the imports below and embed the PEM file.

```go
import (
	_ "embed"

	"tinygo.org/x/drivers/netlink/probe"
)

//go:embed rootca.pem
var rootCA string
```

In `main`, configure the device returned by `probe.Probe()` before opening a TLS connection.

```go
link, device := probe.Probe()
caSetter, ok := device.(interface{ SetRootCA(string) error })
if !ok {
	panic("network device does not support SetRootCA")
}
if err := caSetter.SetRootCA(rootCA); err != nil {
	panic(err)
}
```

Use `link` to connect to Wi-Fi as in the [TLS client example](../examples/net/tlsclient/). If you construct the RTL8720DN device with `rtl8720dn.New`, call `SetRootCA` directly on the returned device.

The setting applies to newly created TLS sockets. An empty string disables certificate verification for subsequent sockets.

The PEM data may contain multiple concatenated CA certificates, up to **4080 bytes in total**. For example, to obtain SSL.com TLS RSA Root CA 2022 for connecting to `example.com`:

```sh
curl -fL https://ssl.com/repo/certs/SSLcom-TLS-Root-2022-RSA.pem -o rootca.pem
```

**Note:** Some Seeed firmware versions have known TLS certificate memory-management issues. See the [firmware source](https://github.com/Seeed-Studio/seeed-ambd-firmware/blob/86119d870213a441497ac76b70b432ddd0beae6a/src/wifi/wifi_ssl_client.c) for details.
