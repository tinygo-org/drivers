#!/bin/bash
# Show a line of text and a running clock on a Freetronics LCD & Keypad Shield
# on an EtherTen, through the telnet register REPL.
#
# usage: lcd-keypad.sh [line1]
#
# COUNT=n stops after n clock updates. Without it the clock runs until Ctrl-C.
#
# HD44780 in 4-bit mode: RS on D8 (PB0), E on D9 (PB1), data on D4-D7 (PD4-PD7),
# backlight on D3 (PD3). Timing from the HD44780U datasheet, table 6 and figure 24.
host=${HOST:-10.0.0.177}
line1=${1:-TinyGo EtherTen}
count=${COUNT:--1}

# nib puts a 4-bit value on PD4-PD7, then pulses E.
nib() { printf '[2b]@[0f]&[%x0]|[25]@[02]|[fd]&' "$1"; }
byte() { nib $(($1 >> 4)); nib $(($1 & 15)); }
cmd() { printf '[25]@[fe]&'; byte "$1"; }
text() {
	printf '[25]@[01]|'
	for c in $(printf %s "$1" | od -An -tu1); do byte "$c"; done
}

exec 3<>"/dev/tcp/$host/23" || exit 1
{
	# Outputs, backlight on, RS and E low.
	printf '[24]@[03]|[2a]@[f8]|[2b]@[08]|[25]@[fc]&'
	sleep 0.05
	nib 3; sleep 0.01
	nib 3; sleep 0.01
	nib 3; sleep 0.01
	nib 2; sleep 0.01
	cmd 0x28 # 4-bit, 2 lines, 5x8 font
	cmd 0x0c # display on, no cursor
	cmd 0x01 # clear
	sleep 0.01
	cmd 0x06 # increment, no shift
	text "$line1"
	cmd 0xc0 # line 2
	text "Time"
	while [ "$count" -ne 0 ]; do
		cmd 0xc5 # line 2, column 6
		text "$(date +%H:%M:%S)"
		count=$((count - 1))
		sleep 1
	done
} >&3
exec 3>&-
