package espat

type errCode string

const (
	errTimeout   errCode = "espat: response timeout"
	errResponse  errCode = "espat: command failed"
	errOverflow  errCode = "espat: response too long"
	errMalformed errCode = "espat: malformed +IPD header"
	errNoAddr    errCode = "espat: no IP address"
	errNoMAC     errCode = "espat: no MAC address"
	errDNS       errCode = "espat: DNS lookup failed"
	errReset     errCode = "espat: device reset"
)

const (
	// ErrTimeout is returned when the ESP8266/ESP32 did not finish a
	// response before the timeout expired.
	ErrTimeout = errTimeout

	// ErrResponse is returned when the ESP8266/ESP32 answered a command
	// with ERROR or FAIL.
	ErrResponse = errResponse

	// ErrDNS is returned when a hostname lookup did not return an address.
	ErrDNS = errDNS

	// ErrReset is returned by Recv when the ESP8266/ESP32 restarted and
	// dropped the connection.
	ErrReset = errReset
)

func (e errCode) Error() string { return string(e) }

// respError is an errCode with the text the ESP8266/ESP32 sent back. It
// unwraps to the code, so errors.Is(err, espat.ErrTimeout) still works.
type respError struct {
	code errCode
	resp string
}

func (e *respError) Error() string { return string(e.code) + ": " + e.resp }

func (e *respError) Unwrap() error { return e.code }

// withResp returns code annotated with the response text resp. The text
// is trimmed, and the plain code is returned if nothing is left.
func withResp(code errCode, resp []byte) error {
	s := trimResp(string(resp))
	if s == "" {
		return code
	}
	return &respError{code: code, resp: s}
}

func trimResp(s string) string {
	for len(s) > 0 && (s[0] == ' ' || s[0] == '\r' || s[0] == '\n') {
		s = s[1:]
	}
	for len(s) > 0 && (s[len(s)-1] == ' ' || s[len(s)-1] == '\r' || s[len(s)-1] == '\n') {
		s = s[:len(s)-1]
	}
	return s
}
