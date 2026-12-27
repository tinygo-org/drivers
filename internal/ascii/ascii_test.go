package ascii

import (
	"strconv"
	"testing"
)

func TestIsSpaceAndDigit(t *testing.T) {
	for c := 0; c < 256; c++ {
		b := byte(c)
		wantSpace := b == ' ' || b == '\t' || b == '\n' || b == '\v' || b == '\f' || b == '\r'
		if got := IsSpace(b); got != wantSpace {
			t.Errorf("IsSpace(0x%02x) = %v, want %v", b, got, wantSpace)
		}
		wantDigit := b >= '0' && b <= '9'
		if got := IsDigit(b); got != wantDigit {
			t.Errorf("IsDigit(0x%02x) = %v, want %v", b, got, wantDigit)
		}
	}
}

func TestHexNibble(t *testing.T) {
	for c := 0; c < 256; c++ {
		b := byte(c)
		got, ok := HexNibble(b)
		var want byte
		wantOK := true
		switch {
		case b >= '0' && b <= '9':
			want = b - '0'
		case b >= 'a' && b <= 'f':
			want = b - 'a' + 10
		case b >= 'A' && b <= 'F':
			want = b - 'A' + 10
		default:
			wantOK = false
		}
		if ok != wantOK || (ok && got != want) {
			t.Errorf("HexNibble(%q) = (%d, %v), want (%d, %v)", b, got, ok, want, wantOK)
		}
	}
}

func TestParseInt(t *testing.T) {
	maxInt := int(^uint(0) >> 1)
	minInt := -maxInt - 1

	tests := []struct {
		in   string
		want int
		ok   bool
	}{
		{"0", 0, true},
		{"-0", 0, true},
		{"+0", 0, true},
		{"42", 42, true},
		{"+42", 42, true},
		{"-42", -42, true},
		{"007", 7, true},
		{strconv.Itoa(maxInt), maxInt, true},
		{strconv.Itoa(minInt), minInt, true},
		// Overflow by 1 on both ends.
		{strconv.FormatUint(uint64(maxInt)+1, 10), 0, false},
		{"-" + strconv.FormatUint(uint64(maxInt)+2, 10), 0, false},
		{"99999999999999999999999", 0, false},
		{"-99999999999999999999999", 0, false},
		{"", 0, false},
		{"+", 0, false},
		{"-", 0, false},
		{" 1", 0, false},
		{"1 ", 0, false},
		{"12a", 0, false},
		{"--1", 0, false},
	}

	for _, tc := range tests {
		got, ok := ParseInt(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Errorf("ParseInt(%q) = (%d, %v), want (%d, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
		gotB, okB := ParseInt([]byte(tc.in))
		if okB != tc.ok || gotB != tc.want {
			t.Errorf("ParseInt([]byte(%q)) = (%d, %v), want (%d, %v)", tc.in, gotB, okB, tc.want, tc.ok)
		}
	}
}

func TestParseUint(t *testing.T) {
	maxUint := ^uint(0)

	tests := []struct {
		in   string
		want uint
		ok   bool
	}{
		{"0", 0, true},
		{"12345", 12345, true},
		{"00042", 42, true},
		{strconv.FormatUint(uint64(maxUint), 10), maxUint, true},
		{"99999999999999999999999", 0, false},
		{"", 0, false},
		{"+1", 0, false},
		{"-1", 0, false},
		{"1a", 0, false},
	}

	for _, tc := range tests {
		got, ok := ParseUint(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Errorf("ParseUint(%q) = (%d, %v), want (%d, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
		gotB, okB := ParseUint([]byte(tc.in))
		if okB != tc.ok || gotB != tc.want {
			t.Errorf("ParseUint([]byte(%q)) = (%d, %v), want (%d, %v)", tc.in, gotB, okB, tc.want, tc.ok)
		}
	}

	// Overflow by 1.
	over := strconv.FormatUint(uint64(maxUint), 10)
	overBytes := []byte(over)
	overBytes[len(overBytes)-1]++ // last digit of 2^32-1 (5) or 2^64-1 (5) -> 6
	if got, ok := ParseUint(overBytes); ok || got != 0 {
		t.Errorf("ParseUint(%q) = (%d, %v), want (0, false)", overBytes, got, ok)
	}
}

func TestParseHex(t *testing.T) {
	tests := []struct {
		in   string
		want uint32
		ok   bool
	}{
		{"0", 0, true},
		{"00000000", 0, true},
		{"000000000001", 1, true},
		{"deadbeef", 0xdeadbeef, true},
		{"DEADBEEF", 0xdeadbeef, true},
		{"7f", 0x7f, true},
		{"FFFFFFFF", 0xffffffff, true},
		{"100000000", 0, false},
		{"", 0, false},
		{"0x10", 0, false},
		{"g", 0, false},
	}

	for _, tc := range tests {
		got, ok := ParseHex[uint32](tc.in)
		if ok != tc.ok || got != tc.want {
			t.Errorf("ParseHex(%q) = (0x%x, %v), want (0x%x, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
		gotB, okB := ParseHex[uint32]([]byte(tc.in))
		if okB != tc.ok || gotB != tc.want {
			t.Errorf("ParseHex([]byte(%q)) = (0x%x, %v), want (0x%x, %v)", tc.in, gotB, okB, tc.want, tc.ok)
		}
	}
}

func TestParseHexWidths(t *testing.T) {
	if v, ok := ParseHex[uint8]("ff"); !ok || v != 0xff {
		t.Errorf("ParseHex[uint8](ff) = (0x%x, %v)", v, ok)
	}
	if _, ok := ParseHex[uint8]("100"); ok {
		t.Error("ParseHex[uint8](100) did not fail")
	}
	if v, ok := ParseHex[uint16]("FFFF"); !ok || v != 0xffff {
		t.Errorf("ParseHex[uint16](FFFF) = (0x%x, %v)", v, ok)
	}
	if _, ok := ParseHex[uint16]("10000"); ok {
		t.Error("ParseHex[uint16](10000) did not fail")
	}
	if v, ok := ParseHex[uint64]("ffffffffffffffff"); !ok || v != 1<<64-1 {
		t.Errorf("ParseHex[uint64](ffffffffffffffff) = (0x%x, %v)", v, ok)
	}
	if _, ok := ParseHex[uint64]("10000000000000000"); ok {
		t.Error("ParseHex[uint64](10000000000000000) did not fail")
	}
}

func TestAppendIntUintHexItoa(t *testing.T) {
	maxInt := int(^uint(0) >> 1)
	minInt := -maxInt - 1

	for _, v := range []int{0, 1, -1, 9, 10, -10, 42, -123456, maxInt, minInt} {
		want := strconv.Itoa(v)
		if got := string(AppendInt(nil, v)); got != want {
			t.Errorf("AppendInt(%d) = %q, want %q", v, got, want)
		}
		if got := Itoa(v); got != want {
			t.Errorf("Itoa(%d) = %q, want %q", v, got, want)
		}
	}

	for _, v := range []uint{0, 1, 9, 10, 255, 65535, ^uint(0)} {
		want := strconv.FormatUint(uint64(v), 10)
		if got := string(AppendUint(nil, v)); got != want {
			t.Errorf("AppendUint(%d) = %q, want %q", v, got, want)
		}
	}

	for _, v := range []uint64{0, 1, 9, 10, 255, 65535, 1<<32 - 1, 1<<64 - 1} {
		wantHexLo := strconv.FormatUint(v, 16)
		if got := string(AppendHex(nil, v, false)); got != wantHexLo {
			t.Errorf("AppendHex(%d, false) = %q, want %q", v, got, wantHexLo)
		}
		var wantHexHi []byte
		for i := 0; i < len(wantHexLo); i++ {
			c := wantHexLo[i]
			if c >= 'a' && c <= 'f' {
				c -= 'a' - 'A'
			}
			wantHexHi = append(wantHexHi, c)
		}
		if got := string(AppendHex(nil, v, true)); got != string(wantHexHi) {
			t.Errorf("AppendHex(%d, true) = %q, want %q", v, got, string(wantHexHi))
		}
	}

	// Appends preserve existing prefix in dst.
	buf := []byte("id=")
	buf = AppendInt(buf, -7)
	buf = append(buf, ',')
	buf = AppendUint(buf, 99)
	buf = append(buf, ',')
	buf = AppendHex(buf, uint8(0x2a), true)
	if string(buf) != "id=-7,99,2A" {
		t.Errorf("appended = %q, want %q", string(buf), "id=-7,99,2A")
	}
}

func TestParseDecimal(t *testing.T) {
	tests := []struct {
		in   string
		mant int64
		exp  int
		ok   bool
	}{
		{"4807.038", 4807038, -3, true},
		{"0", 0, 0, true},
		{"-0.000", 0, 0, true},
		{"+12.5", 125, -1, true},
		{"-12.5", -125, -1, true},
		{".5", 5, -1, true},
		{"5.", 5, 0, true},
		{"123", 123, 0, true},
		{"1e3", 1, 3, true},
		{"1.5e-2", 15, -3, true},
		{"-2.25E+4", -225, 2, true},
		{"000.0050", 50, -4, true},
		// More than 19 digits truncates mantissa and adjusts exponent.
		{"1234567890123456789000", 1234567890123456789, 3, true},
		{"1.23456789012345678999", 1234567890123456789, -18, true},
		// Invalid inputs.
		{"", 0, 0, false},
		{".", 0, 0, false},
		{"+", 0, 0, false},
		{"-", 0, 0, false},
		{"1.2.3", 0, 0, false},
		{"1e", 0, 0, false},
		{"1e+", 0, 0, false},
		{"1e-", 0, 0, false},
		{"1e2a", 0, 0, false},
		{"abc", 0, 0, false},
		{" 1.0", 0, 0, false},
	}

	for _, tc := range tests {
		mant, exp, ok := ParseDecimal(tc.in)
		if ok != tc.ok || mant != tc.mant || exp != tc.exp {
			t.Errorf("ParseDecimal(%q) = (%d, %d, %v), want (%d, %d, %v)",
				tc.in, mant, exp, ok, tc.mant, tc.exp, tc.ok)
		}
		mantB, expB, okB := ParseDecimal([]byte(tc.in))
		if okB != tc.ok || mantB != tc.mant || expB != tc.exp {
			t.Errorf("ParseDecimal([]byte(%q)) = (%d, %d, %v), want (%d, %d, %v)",
				tc.in, mantB, expB, okB, tc.mant, tc.exp, tc.ok)
		}
	}
}

func TestSearchAndCompare(t *testing.T) {
	if !Equal("OK", "OK") || !Equal([]byte("OK"), "OK") {
		t.Error("Equal failed for matching values")
	}
	if Equal("OK", "NO") || Equal([]byte("OK!"), "OK") {
		t.Error("Equal matched unequal values")
	}

	if !HasPrefix("+IPD,12:abc", "+IPD,") || !HasPrefix([]byte("+IPD,12:abc"), "+IPD,") {
		t.Error("HasPrefix failed")
	}
	if HasPrefix("ab", "abc") || HasPrefix([]byte("+ERR"), "+IPD") {
		t.Error("HasPrefix matched non-prefix")
	}

	if !HasSuffix("hello\r\n", "\r\n") || !HasSuffix([]byte("hello\r\n"), "\r\n") {
		t.Error("HasSuffix failed")
	}
	if HasSuffix("\n", "\r\n") || HasSuffix([]byte("hello"), "\r\n") {
		t.Error("HasSuffix matched non-suffix")
	}

	if got := IndexByte([]byte("a,b,c"), ','); got != 1 {
		t.Errorf("IndexByte = %d, want 1", got)
	}
	if got := IndexByte("abc", ','); got != -1 {
		t.Errorf("IndexByte missing = %d, want -1", got)
	}

	indexTests := []struct {
		s, sub string
		want   int
	}{
		{"hello", "", 0},
		{"", "", 0},
		{"", "a", -1},
		{"abc", "abcd", -1},
		{"+IPD,5:hello", "+IPD,", 0},
		{"\r\n+IPD,5:hello", "+IPD,", 2},
		{"aabaaab", "aaab", 3},
		{"OK\r\n", "ERROR", -1},
	}
	for _, tc := range indexTests {
		if got := Index(tc.s, tc.sub); got != tc.want {
			t.Errorf("Index(%q, %q) = %d, want %d", tc.s, tc.sub, got, tc.want)
		}
		if got := Index([]byte(tc.s), tc.sub); got != tc.want {
			t.Errorf("Index([]byte(%q), %q) = %d, want %d", tc.s, tc.sub, got, tc.want)
		}
		if got := Contains([]byte(tc.s), tc.sub); got != (tc.want >= 0) {
			t.Errorf("Contains(%q, %q) = %v, want %v", tc.s, tc.sub, got, tc.want >= 0)
		}
	}
}

func TestTrim(t *testing.T) {
	if got := TrimSpace(" \t\r\nOK \r\n"); got != "OK" {
		t.Errorf("TrimSpace = %q, want %q", got, "OK")
	}
	if got := string(TrimSpace([]byte("  \t\n"))); got != "" {
		t.Errorf("TrimSpace all spaces = %q, want empty", got)
	}
	if got := TrimLeftSpace("  \t+OK  "); got != "+OK  " {
		t.Errorf("TrimLeftSpace = %q, want %q", got, "+OK  ")
	}
	if got := string(TrimLeftSpace([]byte("   "))); got != "" {
		t.Errorf("TrimLeftSpace all spaces = %q, want empty", got)
	}
	if got := TrimByte(`"192.168.1.1"`, '"'); got != "192.168.1.1" {
		t.Errorf("TrimByte = %q, want %q", got, "192.168.1.1")
	}
	if got := string(TrimByte([]byte(`"""`), '"')); got != "" {
		t.Errorf("TrimByte all quotes = %q, want empty", got)
	}
}

func TestCutAndNextField(t *testing.T) {
	before, after, ok := Cut("key:value:extra", ':')
	if !ok || before != "key" || after != "value:extra" {
		t.Errorf("Cut = (%q, %q, %v), want (%q, %q, true)", before, after, ok, "key", "value:extra")
	}
	bBefore, bAfter, bOK := Cut([]byte("nosep"), ':')
	if bOK || string(bBefore) != "nosep" || bAfter != nil {
		t.Errorf("Cut missing = (%q, %v, %v), want (%q, nil, false)", bBefore, bAfter, bOK, "nosep")
	}

	// Walk comma-separated fields including empty fields.
	rest := "$GPGGA,123519,,4807.038,N"
	want := []string{"$GPGGA", "123519", "", "4807.038", "N"}
	for i, w := range want {
		var f string
		f, rest = NextField(rest, ',')
		if f != w {
			t.Errorf("NextField[%d] = %q, want %q", i, f, w)
		}
	}
	if rest != "" {
		t.Errorf("trailing rest = %q, want empty", rest)
	}
	// Empty trailing field after final comma.
	f, rest := NextField("a,", ',')
	if f != "a" || rest != "" {
		t.Errorf("NextField(\"a,\") = (%q, %q), want (\"a\", \"\")", f, rest)
	}
	// Byte slice variant.
	bf, brest := NextField([]byte("10,20"), ',')
	if string(bf) != "10" || string(brest) != "20" {
		t.Errorf("NextField([]byte) = (%q, %q), want (\"10\", \"20\")", bf, brest)
	}
}

func TestNoAllocations(t *testing.T) {
	line := []byte("  +IPD,12:4807.038,1a2b  \r\n")
	var dst [64]byte

	allocs := testing.AllocsPerRun(100, func() {
		trimmed := TrimSpace(line)
		if !HasPrefix(trimmed, "+IPD,") {
			t.Fatal("prefix")
		}
		if !Contains(trimmed, "4807") {
			t.Fatal("contains")
		}
		_, payload, ok := Cut(trimmed, ':')
		if !ok {
			t.Fatal("cut")
		}
		f1, rest := NextField(payload, ',')
		if _, _, ok := ParseDecimal(f1); !ok {
			t.Fatal("decimal")
		}
		if _, ok := ParseHex[uint32](rest); !ok {
			t.Fatal("hex")
		}
		if _, ok := ParseInt([]byte("-42")); !ok {
			t.Fatal("int")
		}
		if _, ok := ParseUint([]byte("42")); !ok {
			t.Fatal("uint")
		}
		b := dst[:0]
		b = AppendInt(b, -42)
		b = AppendUint(b, 42)
		b = AppendHex(b, uint32(0xdeadbeef), true)
		if len(b) == 0 {
			t.Fatal("append")
		}
	})
	if allocs != 0 {
		t.Errorf("got %v allocs/run, want 0", allocs)
	}
}
