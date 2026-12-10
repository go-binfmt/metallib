package g15

import (
	"bufio"
	"encoding/hex"
	"errors"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/go-macos/metallib/isa"
)

// loadCases reads testdata/cases.txt: "<hex> <text>" lines, # comments.
func loadCases(tb testing.TB) (hexes, texts []string) {
	tb.Helper()
	f, err := os.Open("testdata/cases.txt")
	if err != nil {
		tb.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || line[0] == '#' {
			continue
		}
		h, text, ok := strings.Cut(line, " ")
		if !ok {
			tb.Fatalf("bad case line %q", line)
		}
		hexes = append(hexes, h)
		texts = append(texts, text)
	}
	if err := sc.Err(); err != nil {
		tb.Fatal(err)
	}
	return hexes, texts
}

func mustHex(tb testing.TB, s string) []byte {
	tb.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		tb.Fatal(err)
	}
	return b
}

// field is (bit offset, width, value); enc sets them in an n-byte buffer.
type field [3]uint64

func enc(n int, fs ...field) []byte {
	b := make([]byte, n)
	for _, f := range fs {
		for i := uint64(0); i < f[1]; i++ {
			if f[2]>>i&1 != 0 {
				p := f[0] + i
				b[p>>3] |= 1 << (p & 7)
			}
		}
	}
	return b
}

func TestCases(t *testing.T) {
	hexes, texts := loadCases(t)
	if len(hexes) != 15 {
		t.Fatalf("cases.txt holds %d cases, want 15", len(hexes))
	}
	for i, h := range hexes {
		code := mustHex(t, h)
		r, err := Decode(code)
		if err != nil {
			t.Errorf("%s: unexpected error %v", h, err)
		}
		if r.Text != texts[i] || r.Len != len(code) {
			t.Errorf("%s: got %q len %d, want %q len %d", h, r.Text, r.Len, texts[i], len(code))
		}
	}
}

// Instructions the decoder follows with their length only.
func TestLengthOnlyCases(t *testing.T) {
	for _, c := range []struct {
		hex  string
		want int
	}{
		{"fca05006", 4},                      // get_sr
		{"0604060006000600", 8},              // wait_long
		{"67005400061f2000570100404000", 14}, // device_load
		{"0b0001c0", 4},                      // mov
		{"0e000000", 4},                      // stop
		{"e7005400071f2000170000101000", 14}, // device_store
	} {
		code := mustHex(t, c.hex)
		n, err := Length(code)
		if err != nil || n != c.want {
			t.Errorf("Length(%s) = %d, %v; want %d", c.hex, n, err, c.want)
		}
		r, err := Decode(code)
		if !errors.Is(err, ErrUnsupported) || r.Len != c.want || r.Text != "<unsupported instr>" {
			t.Errorf("Decode(%s) = %q, %d, %v; want refusal of length %d", c.hex, r.Text, r.Len, err, c.want)
		}
	}
}

func TestLengthTable(t *testing.T) {
	if len(opLengths) != 97 {
		t.Fatalf("length table has %d entries, want 97", len(opLengths))
	}
	for op, want := range map[uint16]uint8{
		0x19f: 10, 0x11f: 10, 0x09f: 12, 0x01f: 12,
		0x28f: 4, 0x407: 6, 0x007: 8, 0x067: 14, 0x0d7: 16,
	} {
		if got := opLengths[op]; got != want {
			t.Errorf("opLengths[%#x] = %d, want %d", op, got, want)
		}
	}
	if _, err := Length(nil); !errors.Is(err, ErrTruncated) {
		t.Errorf("Length(nil) error = %v, want ErrTruncated", err)
	}
}

func TestErrTruncated(t *testing.T) {
	r, err := Decode(nil)
	if !errors.Is(err, ErrTruncated) || r.Len != 0 {
		t.Errorf("empty: %q %d %v", r.Text, r.Len, err)
	}
	full := mustHex(t, "9f11543e0200f8c81014")
	for n := 1; n < len(full); n++ {
		r, err := Decode(full[:n])
		if !errors.Is(err, ErrTruncated) || r.Len != n || r.Text != "<truncated>" {
			t.Errorf("prefix %d: %q %d %v", n, r.Text, r.Len, err)
		}
	}
}

func TestErrUnknownOpcode(t *testing.T) {
	// Find a first byte pair whose opcode is absent from the table.
	var code []byte
	for b0 := 7; b0 < 256 && code == nil; b0 += 8 { // op 7 opcodes
		for b1 := 0; b1 < 256; b1++ {
			c := []byte{byte(b0), byte(b1), 0, 0, 0, 0, 0, 0}
			if n, err := Length(c); err == nil && n == 0 {
				code = c
				break
			}
		}
	}
	if code == nil {
		t.Fatal("no unknown opcode found; the table covers every op 7 opcode")
	}
	r, err := Decode(code)
	if !errors.Is(err, ErrUnknownOpcode) || r.Len != 2 || r.Text != "<unknown instr>" {
		t.Errorf("Decode(%x) = %q, %d, %v", code, r.Text, r.Len, err)
	}
	r, err = Decode(code[:1])
	if !errors.Is(err, ErrUnknownOpcode) && !errors.Is(err, ErrTruncated) {
		t.Errorf("one byte: %v", err)
	}
	if r.Len != 1 {
		t.Errorf("one byte consumed %d", r.Len)
	}
}

func TestErrUnsupported(t *testing.T) {
	// An iadd whose bits 59-60 and 64 match none of the decoded forms.
	code := mustHex(t, "9f11543e0200f8c81014")
	code[7] |= 1 << 3 // bit 59
	code[7] |= 1 << 4 // bit 60
	r, err := Decode(code)
	if !errors.Is(err, ErrUnsupported) || r.Len != 10 || r.Text != "<unsupported instr>" {
		t.Errorf("iadd with no form: %q %d %v", r.Text, r.Len, err)
	}
	if !strings.Contains(ErrUnsupported.Error(), "unknown opcode for G15") {
		t.Errorf("ErrUnsupported text %q", ErrUnsupported)
	}
}

func TestErrLengthMismatch(t *testing.T) {
	code := mustHex(t, "9f11543e0200f8c81014") // an iadd, 10 bytes
	if _, err := decodeSized(append(code, 0, 0), 12); !errors.Is(err, ErrLengthMismatch) {
		t.Errorf("iadd sized 12: %v", err)
	}
	ffma := mustHex(t, "49050207") // ffma of size 4
	if _, err := decodeSized(append(ffma, 0, 0), 6); !errors.Is(err, ErrLengthMismatch) {
		t.Errorf("ffma sized 6: %v", err)
	}
}

func TestErrUnknownBits(t *testing.T) {
	code := mustHex(t, "9f11543e0200f8c81014")
	code[2] |= 1 << 3 // bit 19, named by no field of iadd
	r, err := Decode(code)
	if !errors.Is(err, ErrUnknownBits) || r.Len != 10 || !strings.HasPrefix(r.Text, "iadd.todo") {
		t.Errorf("got %q %d %v", r.Text, r.Len, err)
	}
}

func TestErrOperand(t *testing.T) {
	// imadd whose destination size field is 3 (no such register size).
	imadd := enc(12, field{0, 7, 0x1f}, field{7, 1, 1}, field{18, 1, 1},
		field{33, 1, 1}, field{77, 1, 1}, field{68, 2, 3})
	r, err := Decode(imadd)
	if !errors.Is(err, ErrOperand) || r.Len != 12 || r.Text != "<bad operand>" {
		t.Errorf("imadd size 3: %q %d %v", r.Text, r.Len, err)
	}
	// iadd to a control register without bit 13 of its number (x3).
	iadd := enc(10, field{0, 7, 0x1f}, field{7, 1, 1}, field{8, 1, 1}, field{18, 1, 1},
		field{64, 1, 1}, field{71, 1, 1})
	r, err = Decode(iadd)
	if !errors.Is(err, ErrOperand) || r.Len != 10 {
		t.Errorf("iadd cr without x3: %q %d %v", r.Text, r.Len, err)
	}
}

func TestDecodeAppendAgree(t *testing.T) {
	for _, h := range []string{"9f11543e0200f8c81014", "fca05006", "49050207", ""} {
		code := mustHex(t, h)
		r, err := Decode(code)
		out, n, aerr := Decoder().AppendDecode([]byte("x"), code)
		if string(out) != "x"+r.Text || n != r.Len || err != aerr {
			t.Errorf("%q: Decode and AppendDecode disagree", h)
		}
	}
}

func FuzzDecode(f *testing.F) {
	hexes, _ := loadCases(f)
	for _, h := range hexes {
		f.Add(mustHex(f, h))
	}
	f.Fuzz(func(t *testing.T, code []byte) {
		r, err := Decode(code)
		if len(code) == 0 {
			if r.Len != 0 {
				t.Fatalf("empty input consumed %d", r.Len)
			}
			return
		}
		if r.Len < 1 || r.Len > len(code) || r.Len > MaxInstrBytes {
			t.Fatalf("Len %d outside [1,%d]", r.Len, min(len(code), MaxInstrBytes))
		}
		if len(r.Text) > isa.MaxTextBytes {
			t.Fatalf("text of %d bytes exceeds MaxTextBytes", len(r.Text))
		}
		out, n, aerr := Decoder().AppendDecode([]byte("x"), code)
		if string(out) != "x"+r.Text || n != r.Len || (err == nil) != (aerr == nil) {
			t.Fatalf("Decode and AppendDecode disagree: %q/%d/%v vs %q/%d/%v", r.Text, r.Len, err, out, n, aerr)
		}
	})
}

func TestLengthPrefixes(t *testing.T) {
	// Each case: the full instruction, its length, and how many bytes Length
	// must see before it can answer (fewer is ErrTruncated).
	for _, c := range []struct {
		name string
		code []byte
		want int
		need int
	}{
		{"op0 short", enc(4), 4, 3},
		{"op0 long 6", enc(6, field{18, 1, 1}), 6, 5},
		{"op0 long 12 not special", enc(12, field{18, 1, 1}, field{32, 2, 3}), 12, 5},
		{"op1 special", enc(12, field{0, 3, 1}, field{16, 3, 5}, field{33, 1, 1}), 12, 5},
		{"op1 long 6", enc(6, field{0, 3, 1}, field{18, 1, 1}, field{16, 1, 1}), 6, 5},
		{"op1 long 8 not special", enc(8, field{0, 3, 1}, field{18, 1, 1}, field{32, 1, 1}), 8, 5},
		{"op2 6", enc(6, field{0, 3, 2}), 6, 3},
		{"op2 8", enc(8, field{0, 3, 2}, field{16, 1, 1}), 8, 5},
		{"op2 10", enc(10, field{0, 3, 2}, field{16, 1, 1}, field{33, 1, 1}), 10, 5},
		{"op2 14", enc(14, field{0, 3, 2}, field{16, 1, 1}, field{32, 2, 3}), 14, 5},
		{"op3 4", enc(4, field{0, 3, 3}), 4, 3},
		{"op3 10", enc(10, field{0, 3, 3}, field{17, 2, 3}), 10, 3},
		{"op4 2", enc(2, field{0, 3, 4}), 2, 2},
		{"op4 4", enc(4, field{0, 3, 4}, field{15, 1, 1}), 4, 3},
		{"op4 8", enc(8, field{0, 3, 4}, field{15, 1, 1}, field{16, 2, 1}), 8, 3},
		{"op4 10", enc(10, field{0, 3, 4}, field{15, 1, 1}, field{16, 2, 3}), 10, 3},
		{"op5 14", enc(14, field{0, 3, 5}), 14, 10},
		{"op5 20", enc(20, field{0, 3, 5}, field{73, 1, 1}), 20, 10},
	} {
		n, err := Length(c.code)
		if err != nil || n != c.want {
			t.Errorf("%s: Length = %d, %v; want %d", c.name, n, err, c.want)
		}
		for k := 1; k < len(c.code); k++ {
			n, err := Length(c.code[:k])
			if k < c.need {
				if !errors.Is(err, ErrTruncated) || n != 0 {
					t.Errorf("%s: prefix %d = %d, %v; want ErrTruncated", c.name, k, n, err)
				}
			} else if err != nil || n != c.want {
				t.Errorf("%s: prefix %d = %d, %v; want %d", c.name, k, n, err, c.want)
			}
		}
	}
	// Opcode 6: stop, wait, wait_long; a clipped wait_long reads as wait.
	for _, c := range []struct {
		code []byte
		want int
	}{
		{enc(4, field{0, 3, 6}, field{3, 1, 1}), 4},
		{enc(2, field{0, 3, 6}), 2},
		{mustHex(t, "0604060006000600"), 8},
		{mustHex(t, "06040600060006"), 2},
	} {
		if n, err := Length(c.code); err != nil || n != c.want {
			t.Errorf("Length(%x) = %d, %v; want %d", c.code, n, err, c.want)
		}
	}
	// Opcode 7 needs its second byte for the table lookup.
	if _, err := Length([]byte{7}); !errors.Is(err, ErrTruncated) {
		t.Errorf("Length(07) error = %v, want ErrTruncated", err)
	}
	if n, err := Length([]byte{0xe7, 0x00}); err != nil || n != 14 {
		t.Errorf("Length(e700) = %d, %v; want 14", n, err)
	}
}

func TestAppendDecodeEmpty(t *testing.T) {
	out, n, err := Decoder().AppendDecode([]byte("x"), nil)
	if string(out) != "x" || n != 0 || !errors.Is(err, ErrTruncated) {
		t.Errorf("AppendDecode(nil) = %q, %d, %v", out, n, err)
	}
}

// An instruction whose opcode says ffma but whose constant bits match no form.
func TestErrUnsupportedFFMA(t *testing.T) {
	r, err := Decode([]byte{1, 0, 0, 0})
	if !errors.Is(err, ErrUnsupported) || r.Len != 4 || r.Text != "<unsupported instr>" {
		t.Errorf("got %q %d %v", r.Text, r.Len, err)
	}
}

// decode_float_immediate of applegpu.py:925: sign * f / 64 for exponent 0,
// sign * (16|f) * 2**(e-7) otherwise, printed as Python prints a float.
func TestFloatImmediate(t *testing.T) {
	for n, want := range map[uint64]string{
		0x00: "0.0", 0x80: "-0.0", 0x01: "0.015625", 0x81: "-0.015625",
		0x10: "0.25", 0x90: "-0.25", 0x70: "16.0", 0xff: "-31.0",
	} {
		if got := floatImmediate(n); got != want {
			t.Errorf("floatImmediate(%#x) = %q, want %q", n, got, want)
		}
	}
}

// A stack destination of size field 3 is 64-bit, as upstream decodes it; a
// register or uniform of that size is still refused.
func TestStackSizeThreeIs64Bit(t *testing.T) {
	if s, err := regName("st", 3, 6, 0); err != nil || s != "st3_st4" {
		t.Errorf("st size 3: %q %v", s, err)
	}
	if _, err := regName("r", 3, 6, 0); !errors.Is(err, ErrOperand) {
		t.Errorf("r size 3: %v", err)
	}
}

// Allocations are exact under load. Each bound is the measured count, so a
// regression that builds more strings fails.
func TestAllocsPerDecode(t *testing.T) {
	for _, c := range []struct {
		hex string
		max float64
	}{
		{"9f11543e0200f8c81014", 7},
		{"9f00040802081840d0212a00", 8},
		{"49050207", 7},
		{"49040606030a020000000001", 9},
	} {
		code := mustHex(t, c.hex)
		buf := make([]byte, 0, isa.MaxTextBytes)
		got := testing.AllocsPerRun(100, func() { Decoder().AppendDecode(buf[:0], code) })
		t.Logf("%s: %v allocs", c.hex, got)
		if got > c.max {
			t.Errorf("%s: %v allocs, bound %v", c.hex, got, c.max)
		}
	}
}

// maxTextInUse is set while a test holds the maxText override.
var maxTextInUse atomic.Bool

// setMaxText lowers the package variable maxText for the calling test and
// restores it when the test ends. maxText is process-wide, so callers must
// not run in parallel. Two overlapping overrides panic, so two parallel
// tests that both call setMaxText fail loudly. The guard does NOT cover a
// parallel test that only decodes: it reads maxText unguarded and races
// with an override, which only `go test -race` reports. Keep every test of
// this package sequential.
func setMaxText(t *testing.T, n int) {
	t.Helper()
	if !maxTextInUse.CompareAndSwap(false, true) {
		panic("g15: overlapping setMaxText; tests that override maxText must not be parallel")
	}
	old := maxText
	maxText = n
	t.Cleanup(func() {
		maxText = old
		maxTextInUse.Store(false)
	})
}

// The text bound is enforced at run time, as in package g13.
func TestTextBoundIsEnforced(t *testing.T) {
	setMaxText(t, 8)
	out, n, err := Decoder().AppendDecode([]byte("x"), mustHex(t, "49050207"))
	if !errors.Is(err, ErrOperand) || n != 4 || string(out) != "xffma    " {
		t.Errorf("got %q %d %v", out, n, err)
	}
}

func TestTextBoundExactlyFits(t *testing.T) {
	setMaxText(t, 17+len("r4, r2, r3, r4")) // exactly the text: not truncated
	if _, _, err := Decoder().AppendDecode(nil, mustHex(t, "49050207")); err != nil {
		t.Errorf("text of exactly the bound: %v", err)
	}
}

// Operands the table cases do not reach; the texts are what the descriptors
// give (descriptor-derived, not hardware).
func TestOperandForms(t *testing.T) {
	ffma8 := func(fs ...field) []byte {
		return enc(8, append([]field{{0, 3, 1}, {16, 2, 2}, {18, 1, 1}, {32, 2, 1}}, fs...)...)
	}
	iadd := func(fs ...field) []byte {
		return enc(10, append([]field{{0, 7, 0x1f}, {7, 1, 1}, {8, 1, 1}, {18, 1, 1}, {64, 1, 1}}, fs...)...)
	}
	for _, c := range []struct {
		name string
		code []byte
		want string
	}{
		{"ffma dst control register", ffma8(field{54, 1, 1}, field{21, 1, 1}), "ffma             cr0, r0l, r0l, r0l"},
		{"ffma src float immediate", ffma8(field{55, 1, 1}, field{15, 1, 1}, field{9, 6, 8}), "ffma             r0l, 0.25, r0l, r0l"},
		{"ffma src uniform", ffma8(field{55, 1, 1}, field{9, 6, 8}), "ffma             r0l, u8l, r0l, r0l"},
		{"imadd immediate sources", enc(12, field{0, 7, 0x1f}, field{7, 1, 1}, field{18, 1, 1}, field{41, 8, 5}), "imadd.first      st0l, 5, 0, 0, group 0"},
		{"imadd dst 64-bit stack", enc(12, field{0, 7, 0x1f}, field{7, 1, 1}, field{18, 1, 1}, field{68, 2, 3}), "imadd.first      st0_st1, 0, 0, 0, group 0"},
		// The trailing space of the bare "wait " is deliberate: upstream
		// applegpu.py:1012-1018 prefixes 'wait ' before it appends any
		// digit, so the form with no digit keeps the space, and the
		// comparison with the oracle stays exact.
		{"ffma negative zero immediate", mustHex(t, "31921681B5718EEA"), "ffma             r3h, 0.296875, -0.0, u120.neg, wait "},
		{"iadd dst stack", iadd(), "iadd.first       st0l, 0, 0, group 0"},
		{"iadd dst cached register", iadd(field{32, 1, 1}, field{33, 1, 1}, field{68, 1, 1}), "iadd.first       r0l.cache, 0, 0"},
	} {
		r, err := Decode(c.code)
		if err != nil || r.Text != c.want {
			t.Errorf("%s: %q, %v; want %q", c.name, r.Text, err, c.want)
		}
	}
	// 64-bit iadd whose first (then second) source has register size 3.
	for _, c := range []struct {
		name string
		code []byte
	}{
		{"source a", enc(10, field{0, 7, 0x1f}, field{7, 1, 1}, field{8, 1, 1}, field{18, 1, 1}, field{60, 1, 1}, field{61, 2, 3}, field{65, 1, 1})},
		{"source b", enc(10, field{0, 7, 0x1f}, field{7, 1, 1}, field{8, 1, 1}, field{18, 1, 1}, field{60, 1, 1}, field{63, 2, 3}, field{66, 1, 1})},
	} {
		r, err := Decode(c.code)
		if !errors.Is(err, ErrOperand) || r.Text != "<bad operand>" || r.Len != 10 {
			t.Errorf("64-bit iadd %s size 3: %q %d %v", c.name, r.Text, r.Len, err)
		}
	}
}
