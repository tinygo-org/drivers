package unor4wifi

import (
	"bytes"
	"errors"
	"machine"
	"runtime"
	"strconv"
	"time"
)

var (
	errModemError   = errors.New("unor4wifi: modem returned ERROR")
	errModemTimeout = errors.New("unor4wifi: modem response timeout")
	errModemParse   = errors.New("unor4wifi: modem response parse error")
	errInvalidArg   = errors.New("unor4wifi: control character in argument")
	errConnReset    = errors.New("unor4wifi: connection reset")
	errTLSRead      = errors.New("unor4wifi: TLS read error")
)

const (
	tokenOK    = "OK"
	tokenError = "ERROR"
	maxLine    = 256
)

// modem is the AT transport to the ESP32-S3 bridge firmware.
// The protocol is defined in uno-r4-wifi-usb-bridge/UNOR4USBBridge/commands.h.
// Responses have the form "+CMD:<data>\r\nOK\r\n" or "ERROR\r\n".
// Binary responses have the form "+CMD:<len>|<len bytes>OK\r\n".
type modem struct {
	uart    *machine.UART
	timeout time.Duration
	line    [maxLine]byte
	resp    [maxLine]byte
	out     [maxLine]byte
}

func (m *modem) readByte(deadline time.Time) (byte, error) {
	for m.uart.Buffered() == 0 {
		if time.Now().After(deadline) {
			return 0, errModemTimeout
		}
		runtime.Gosched()
	}
	return m.uart.ReadByte()
}

// readLine reads a line without CR LF, returning errModemParse on overflow.
// The returned slice aliases m.line until the next readLine call.
func (m *modem) readLine(deadline time.Time) ([]byte, error) {
	n := 0
	overflow := false
	for {
		c, err := m.readByte(deadline)
		if err != nil {
			return nil, err
		}
		if c == '\n' {
			if overflow {
				return nil, errModemParse
			}
			if n > 0 && m.line[n-1] == '\r' {
				n--
			}
			return m.line[:n], nil
		}
		if n < len(m.line) {
			m.line[n] = c
			n++
		} else {
			overflow = true
		}
	}
}

func (m *modem) flushInput() {
	for m.uart.Buffered() > 0 {
		m.uart.ReadByte()
	}
}

// waitResult reads response lines until OK or ERROR.
// Data lines are joined with "\r\n". The result usually aliases m.resp.
func (m *modem) waitResult(deadline time.Time) ([]byte, error) {
	res := m.resp[:0]
	first := true
	for {
		line, err := m.readLine(deadline)
		if err != nil {
			return nil, err
		}
		if debugging(debugCmd) {
			print("    [<--] ", string(line), "\r\n")
		}
		switch {
		case string(line) == tokenOK:
			return bytes.TrimSpace(res), nil
		case string(line) == tokenError:
			return nil, errModemError
		case first && len(line) > 0 && line[0] == '+':
			isSetCARoot := bytes.HasPrefix(line, []byte("+SETCAROOT:"))
			if i := bytes.IndexAny(line, ":="); i >= 0 {
				line = bytes.TrimLeft(line[i+1:], " ")
			} else {
				line = nil
			}
			// +SETCAROOT omits the line end before OK, see cmds_wifi_SSL.h.
			if isSetCARoot && string(line) == tokenOK {
				return nil, nil
			}
			res = append(res, line...)
			first = false
		case first && len(line) == 0:
			// Skip empty lines before the prompt.
		default:
			if !first {
				res = append(res, "\r\n"...)
			}
			res = append(res, line...)
			first = false
		}
	}
}

// cmd builds prefix followed by comma separated args in m.out.
func (m *modem) cmd(prefix string, args ...int) []byte {
	b := append(m.out[:0], prefix...)
	for i, a := range args {
		if i > 0 {
			b = append(b, ',')
		}
		b = strconv.AppendInt(b, int64(a), 10)
	}
	return b
}

func (m *modem) writeCmd(cmd []byte) {
	m.flushInput()
	if debugging(debugCmd) {
		print("    [-->] ", string(cmd), "\r\n")
	}
	m.uart.Write(cmd)
	m.uart.Write([]byte("\r\n"))
}

func (m *modem) run(cmd []byte, timeout time.Duration) ([]byte, error) {
	m.writeCmd(cmd)
	return m.waitResult(time.Now().Add(timeout))
}

// exec sends prefix and args, see cmd, and returns the response data.
func (m *modem) exec(prefix string, args ...int) (string, error) {
	return m.execTimeout(m.timeout, prefix, args...)
}

func (m *modem) execTimeout(timeout time.Duration, prefix string, args ...int) (string, error) {
	res, err := m.run(m.cmd(prefix, args...), timeout)
	return string(res), err
}

// execInt sends prefix and args and parses the response as an integer.
func (m *modem) execInt(prefix string, args ...int) (int, error) {
	res, err := m.run(m.cmd(prefix, args...), m.timeout)
	if err != nil {
		return 0, err
	}
	n, ok := parseInt(res)
	if !ok {
		return 0, errModemParse
	}
	return n, nil
}

// parseInt parses a decimal int. Unlike strconv.Atoi it takes a byte slice.
func parseInt(b []byte) (int, bool) {
	neg := len(b) > 0 && b[0] == '-'
	if neg {
		b = b[1:]
	}
	// Nine digits cannot overflow a 32-bit int.
	if len(b) == 0 || len(b) > 9 {
		return 0, false
	}
	n := 0
	for _, c := range b {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}
	if neg {
		n = -n
	}
	return n, true
}

// execSend sends cmd followed by raw payload bytes and waits for OK.
func (m *modem) execSend(cmd []byte, payloads ...[]byte) error {
	m.writeCmd(cmd)
	for _, p := range payloads {
		m.uart.Write(p)
	}
	_, err := m.waitResult(time.Now().Add(m.timeout))
	return err
}

// execSized sends cmd whose response carries binary data in the form
// "+CMD:<len>|<len bytes>". The bytes are stored in dst. Returns the count.
func (m *modem) execSized(cmd []byte, dst []byte) (int, error) {
	m.writeCmd(cmd)
	deadline := time.Now().Add(m.timeout)

	// Find the prompt. A bare ERROR line can arrive instead.
	for {
		c, err := m.readByte(deadline)
		if err != nil {
			return 0, err
		}
		if c == '+' {
			break
		}
		if c == 'E' {
			line, err := m.readLine(deadline)
			if err != nil {
				return 0, err
			}
			if string(line) == tokenError[1:] {
				return 0, errModemError
			}
			return 0, errModemParse
		}
	}
	// Skip the command name up to ':'.
	for {
		c, err := m.readByte(deadline)
		if err != nil {
			return 0, err
		}
		if c == ':' || c == '=' {
			break
		}
	}
	// Read the decimal length up to '|'.
	size := 0
	for {
		c, err := m.readByte(deadline)
		if err != nil {
			return 0, err
		}
		if c == '|' {
			break
		}
		if c < '0' || c > '9' {
			if c == ' ' {
				continue
			}
			return 0, errModemParse
		}
		size = size*10 + int(c-'0')
	}
	n := 0
	for i := 0; i < size; i++ {
		c, err := m.readByte(deadline)
		if err != nil {
			return n, err
		}
		if i < len(dst) {
			dst[i] = c
			n++
		}
	}
	_, err := m.waitResult(deadline)
	return n, err
}
