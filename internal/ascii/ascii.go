// Package ascii provides small, allocation-free ASCII parsing, formatting,
// and searching helpers to avoid pulling in strconv and strings tables.
package ascii

// Bytes is the constraint for ASCII byte sequences.
type Bytes interface {
	~string | ~[]byte
}

// Unsigned is the constraint for unsigned integer types.
type Unsigned interface {
	~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 | ~uintptr
}

// IsSpace reports whether c is an ASCII whitespace character.
func IsSpace(c byte) bool {
	return c == ' ' || (c >= '\t' && c <= '\r')
}

// IsDigit reports whether c is an ASCII decimal digit.
func IsDigit(c byte) bool {
	return c >= '0' && c <= '9'
}

// HexNibble converts a single ASCII hex digit to its value 0..15.
func HexNibble(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	default:
		return 0, false
	}
}

// ParseInt parses a base-10 signed ASCII integer with optional '+' or '-' sign.
func ParseInt[T Bytes](s T) (int, bool) {
	if len(s) == 0 {
		return 0, false
	}
	neg := false
	i := 0
	if s[0] == '-' || s[0] == '+' {
		neg = s[0] == '-'
		i = 1
		if len(s) == 1 {
			return 0, false
		}
	}
	limit := ^uint(0) >> 1
	if neg {
		limit++
	}
	var n uint
	for ; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		d := uint(c - '0')
		if n > (limit-d)/10 {
			return 0, false
		}
		n = n*10 + d
	}
	if neg {
		return -int(n), true
	}
	return int(n), true
}

// ParseUint parses a base-10 unsigned ASCII integer.
func ParseUint[T Bytes](s T) (uint, bool) {
	if len(s) == 0 {
		return 0, false
	}
	const limit = ^uint(0)
	var n uint
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		d := uint(c - '0')
		if n > (limit-d)/10 {
			return 0, false
		}
		n = n*10 + d
	}
	return n, true
}

// ParseHex parses an unsigned hexadecimal ASCII integer into U.
// Pick the smallest U that fits, since wide integers are expensive on AVR.
func ParseHex[U Unsigned, T Bytes](s T) (U, bool) {
	if len(s) == 0 {
		return 0, false
	}
	limit := ^U(0)
	var n U
	for i := 0; i < len(s); i++ {
		d, ok := HexNibble(s[i])
		if !ok {
			return 0, false
		}
		if n > limit>>4 {
			return 0, false
		}
		n = n<<4 | U(d)
	}
	return n, true
}

// AppendUint appends the base-10 ASCII representation of v to dst.
func AppendUint(dst []byte, v uint) []byte {
	var tmp [20]byte
	i := len(tmp)
	for {
		i--
		tmp[i] = byte('0' + v%10)
		v /= 10
		if v == 0 {
			break
		}
	}
	return append(dst, tmp[i:]...)
}

// AppendInt appends the base-10 ASCII representation of v to dst.
func AppendInt(dst []byte, v int) []byte {
	u := uint(v)
	if v < 0 {
		dst = append(dst, '-')
		u = -u
	}
	return AppendUint(dst, u)
}

const (
	hexLower = "0123456789abcdef"
	hexUpper = "0123456789ABCDEF"
)

// AppendHex appends the base-16 ASCII representation of v to dst.
func AppendHex[U Unsigned](dst []byte, v U, upper bool) []byte {
	if v == 0 {
		return append(dst, '0')
	}
	digits := hexLower
	if upper {
		digits = hexUpper
	}
	var tmp [16]byte
	i := len(tmp)
	for v > 0 {
		i--
		tmp[i] = digits[v&0xF]
		v >>= 4
	}
	return append(dst, tmp[i:]...)
}

// Itoa returns the base-10 ASCII representation of v.
func Itoa(v int) string {
	var buf [20]byte
	return string(AppendInt(buf[:0], v))
}

// ParseDecimal parses an ASCII decimal number into mant * 10^exp.
// For example, "4807.038" returns (4807038, -3, true).
func ParseDecimal[T Bytes](s T) (mant int64, exp int, ok bool) {
	if len(s) == 0 {
		return 0, 0, false
	}
	neg := false
	i := 0
	if s[0] == '-' || s[0] == '+' {
		neg = s[0] == '-'
		i = 1
	}

	const maxMant = uint64(1<<63 - 1)
	var u uint64
	digits := 0
	seenDot := false
	fracDigits := 0
	truncated := false

	for ; i < len(s); i++ {
		c := s[i]
		if c == '.' {
			if seenDot {
				return 0, 0, false
			}
			seenDot = true
			continue
		}
		if c < '0' || c > '9' {
			break
		}
		digits++
		d := uint64(c - '0')
		if !truncated && u <= (maxMant-d)/10 {
			u = u*10 + d
			if seenDot {
				fracDigits++
			}
		} else {
			truncated = true
			if !seenDot {
				exp++
			}
		}
	}
	if digits == 0 {
		return 0, 0, false
	}

	exp -= fracDigits

	if i < len(s) {
		if s[i] != 'e' && s[i] != 'E' {
			return 0, 0, false
		}
		i++
		if i == len(s) {
			return 0, 0, false
		}
		expNeg := false
		if s[i] == '-' || s[i] == '+' {
			expNeg = s[i] == '-'
			i++
			if i == len(s) {
				return 0, 0, false
			}
		}
		const maxExp = 10000
		e := 0
		for ; i < len(s); i++ {
			c := s[i]
			if c < '0' || c > '9' {
				return 0, 0, false
			}
			if e < maxExp {
				e = e*10 + int(c-'0')
			}
		}
		if expNeg {
			exp -= e
		} else {
			exp += e
		}
	}

	if u == 0 {
		return 0, 0, true
	}
	if neg {
		return -int64(u), exp, true
	}
	return int64(u), exp, true
}

// Equal reports whether b and s contain the same bytes.
func Equal[T Bytes](b T, s string) bool {
	if len(b) != len(s) {
		return false
	}
	for i := 0; i < len(b); i++ {
		if b[i] != s[i] {
			return false
		}
	}
	return true
}

// HasPrefix reports whether s begins with prefix.
func HasPrefix[T Bytes](s T, prefix string) bool {
	if len(s) < len(prefix) {
		return false
	}
	for i := 0; i < len(prefix); i++ {
		if s[i] != prefix[i] {
			return false
		}
	}
	return true
}

// HasSuffix reports whether s ends with suffix.
func HasSuffix[T Bytes](s T, suffix string) bool {
	if len(s) < len(suffix) {
		return false
	}
	off := len(s) - len(suffix)
	for i := 0; i < len(suffix); i++ {
		if s[off+i] != suffix[i] {
			return false
		}
	}
	return true
}

// IndexByte returns the index of the first instance of c in s, or -1 if not present.
func IndexByte[T Bytes](s T, c byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == c {
			return i
		}
	}
	return -1
}

// Index returns the index of the first instance of sub in s, or -1 if not present.
func Index[T Bytes](s T, sub string) int {
	n := len(sub)
	if n == 0 {
		return 0
	}
	if n > len(s) {
		return -1
	}
	first := sub[0]
	limit := len(s) - n
	for i := 0; i <= limit; i++ {
		if s[i] != first {
			continue
		}
		match := true
		for j := 1; j < n; j++ {
			if s[i+j] != sub[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

// Contains reports whether sub is within s.
func Contains[T Bytes](s T, sub string) bool {
	return Index(s, sub) >= 0
}

// TrimLeftSpace returns s with leading ASCII whitespace removed.
func TrimLeftSpace[T Bytes](s T) T {
	i := 0
	for i < len(s) && IsSpace(s[i]) {
		i++
	}
	return s[i:]
}

// TrimSpace returns s with leading and trailing ASCII whitespace removed.
func TrimSpace[T Bytes](s T) T {
	start := 0
	for start < len(s) && IsSpace(s[start]) {
		start++
	}
	end := len(s)
	for end > start && IsSpace(s[end-1]) {
		end--
	}
	return s[start:end]
}

// TrimByte returns s with leading and trailing occurrences of c removed.
func TrimByte[T Bytes](s T, c byte) T {
	start := 0
	for start < len(s) && s[start] == c {
		start++
	}
	end := len(s)
	for end > start && s[end-1] == c {
		end--
	}
	return s[start:end]
}

// Cut slices s around the first instance of sep.
func Cut[T Bytes](s T, sep byte) (before, after T, ok bool) {
	if i := IndexByte(s, sep); i >= 0 {
		return s[:i], s[i+1:], true
	}
	var zero T
	return s, zero, false
}

// NextField splits off the next sep-delimited field from s.
// If sep is not present, field is s and rest is empty.
func NextField[T Bytes](s T, sep byte) (field, rest T) {
	if i := IndexByte(s, sep); i >= 0 {
		return s[:i], s[i+1:]
	}
	var empty T
	return s, empty
}
