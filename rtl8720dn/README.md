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

## BLE

The module can also act as a BLE controller. `BLE()` returns a thin interface over the BLE RPCs of the module, the layer under
[tinygo-org/bluetooth](https://github.com/tinygo-org/bluetooth), which implements the GAP and GATT logic on top of it.
The firmware needs the Seeed RPC BLE support (rpcBLE).

The driver sends the RPCs, reads what the module sends and answers its callbacks.
The callbacks are passed to a `BLECallbackHandler` that is registered with `SetBLECallbackHandler`, and
the `Decode` functions turn their raw C structs into Go values.
`Poll` serves the callbacks that are waiting. The module blocks on every callback until the host answers, so call it regularly.
A handler runs while the driver reads from the module and must not call the driver.

The discovery calls, `ReadAttr` and `WriteAttr` with a write request return `ErrBLEMTUPending` until the ATT MTU exchange
of the link is over, which the driver sees as `GAPMsgConnMTUInfo`. The module drops the link if it gets them earlier.
See `examples/rtl8720dn/blescan` for a complete scan.

```go
b := rtl8720dn.New(cfg).BLE()
b.PowerOn()
b.SetBLECallbackHandler(handler)
b.Init()
b.ServerInit(rtl8720dn.MaxServerApps)
b.ClientInit(rtl8720dn.MaxClientApps)
b.Start()
for {
    b.Poll()
}
```
