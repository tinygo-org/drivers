package main

import (
	"errors"
	"machine"
	"time"

	"tinygo.org/x/drivers/p1am"
)

func main() {
	for {
		if err := loop(); err != nil {
			println("loop failed, retrying:", err.Error())
			time.Sleep(500 * time.Millisecond)
		}
	}
}
func loop() error {
	led := machine.LED
	led.Configure(machine.PinConfig{Mode: machine.PinOutput})
	sw := machine.SWITCH
	sw.Configure(machine.PinConfig{Mode: machine.PinInput})

	if err := p1am.Controller.Initialize(); err != nil {
		return errors.New("initializing controller: " + err.Error())
	}

	version, err := p1am.Controller.Version()
	if err != nil {
		return errors.New("fetching base controller version: " + err.Error())
	}
	print("Base controller version: ", version[0], ".", version[1], ".", version[2])
	println()

	for i := 1; i <= p1am.Controller.Slots; i++ {
		slot := p1am.Controller.Slot(i)
		print("Slot ", i, ": ID 0x")
		printHex(slot.ID, 8)
		props := slot.Props
		print(", Props &{ModuleID:", props.ModuleID, " DI:", props.DI, " DO:", props.DO, " AI:", props.AI, " AO:", props.AO,
			" Status:", props.Status, " Config:", props.Config, " DataSize:", props.DataSize, " Name:", props.Name, "}")
		println()
	}

	slot1 := p1am.Controller.Slot(1)
	var lastInput uint32
	state := sw.Get()
	for {
		active, err := p1am.Controller.Active()
		if err != nil {
			return errors.New("controller active: " + err.Error())
		}
		if !active {
			return errors.New("controller not active")
		}
		if state != sw.Get() {
			state = sw.Get()
			println("New switch state:", state)
			if slot1.Props.DO > 0 {
				if err := slot1.Channel(1).WriteDiscrete(state); err != nil {
					return err
				}
			}
		}
		if slot1.Props.DI > 0 {
			sstate, err := slot1.ReadDiscrete()
			if err != nil {
				return errors.New("reading slot: " + err.Error())
			}
			if sstate != lastInput {
				lastInput = sstate
				print("new DI state: ")
				printBinary(sstate)
				println()
			}
		}
		if state {
			led.High()
		} else {
			led.Low()
		}
		time.Sleep(time.Millisecond * 10)
	}
	return nil
}

// printHex prints the lowest digits of v in uppercase hexadecimal.
func printHex(v uint32, digits int) {
	const hex = "0123456789ABCDEF"
	for i := digits - 1; i >= 0; i-- {
		n := v >> (4 * i) & 0xF
		print(hex[n : n+1])
	}
}

// printBinary prints v in base 2 with a 0b prefix and no leading zeros.
func printBinary(v uint32) {
	print("0b")
	i := 31
	for i > 0 && v>>i == 0 {
		i--
	}
	for ; i >= 0; i-- {
		print(v >> i & 1)
	}
}
