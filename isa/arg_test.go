package isa

import (
	"errors"
	"strings"
	"testing"
)

// TestParseArgCanonical asserts that each canonical listing token parses to
// the operand its constructor builds, and prints back unchanged.
func TestParseArgCanonical(t *testing.T) {
	for _, c := range []struct {
		tok  string
		want Arg
	}{
		{"_", Blank()},
		{"sat", Mod("sat")},
		{"auto_lod", Mod("auto_lod")},
		{"r0", Reg(0)},
		{"r5l", RegLo(5)},
		{"r5h", RegHi(5)},
		{"dr4", Reg64(4)},
		{"r4_r5_r6_r7", Regs(4, 4)},
		{"r0l_r0h", Arg{Kind: KindReg, Num: 0, Size: 16, Count: 2}},
		{"dr2_dr4", Arg{Kind: KindReg, Num: 4, Size: 64, Count: 2}},
		{"u3", Uni(3)},
		{"u3l", UniLo(3)},
		{"u3h", UniHi(3)},
		{"du2", Uni64(2)},
		{"^r1", Reg(1).Discard()},
		{"$r1", Reg(1).Cache()},
		{"^$r1l.abs.neg", RegLo(1).Discard().Cache().Abs().Neg()},
		{"r2.sx", Reg(2).Sx()},
		{"12", Imm(12)},
		{"-3", Imm(-3)},
		{"0", Imm(0)},
		{"cf12", CF(12)},
		{"ts3", TS(3)},
		{"ss0", SS(0)},
	} {
		got, err := ParseArg(c.tok)
		if err != nil {
			t.Errorf("%q: %v", c.tok, err)
			continue
		}
		if got.key() != c.want.key() {
			t.Errorf("%q: got %+v want %+v", c.tok, got, c.want)
		}
		if got.Name != c.tok {
			t.Errorf("%q: Name %q, want the token", c.tok, got.Name)
		}
		if s := got.String(); s != c.tok {
			t.Errorf("%q prints back as %q", c.tok, s)
		}
	}
}

// TestParseArgFlagOrder asserts that suffixes and prefixes are accepted in
// any order and repetition, and print in the canonical one.
func TestParseArgFlagOrder(t *testing.T) {
	got, err := ParseArg("$^r1.neg.abs")
	if err != nil {
		t.Fatal(err)
	}
	if want := Reg(1).Discard().Cache().Abs().Neg(); got.key() != want.key() {
		t.Fatalf("got %+v want %+v", got, want)
	}
	if s := got.String(); s != "^$r1.abs.neg" {
		t.Fatalf("prints %q", s)
	}
}

// TestParseArgMinifloat asserts that every one of the 256 minifloat bytes
// prints to a token that parses back to a minifloat with the same spelling.
func TestParseArgMinifloat(t *testing.T) {
	for n := 0; n < 256; n++ {
		tok := FImm(uint8(n)).String()
		got, err := ParseArg(tok)
		if err != nil {
			t.Errorf("byte %d %q: %v", n, tok, err)
			continue
		}
		if got.Kind != KindFimm || got.String() != tok {
			t.Errorf("byte %d %q: got %+v", n, tok, got)
		}
	}
}

const sixteen = "r0_r1_r2_r3_r4_r5_r6_r7_r8_r9_r10_r11_r12_r13_r14_r15"

// TestParseBodyRefusals asserts each refusal of the operand grammar. Most of
// these tokens are made of name characters, so ParseArg would take them as
// modifier names; the grammar is asserted where it refuses them.
func TestParseBodyRefusals(t *testing.T) {
	if a, ok := parseBody(sixteen); !ok || a.Count != 16 {
		t.Fatalf("16-register group: %+v %v", a, ok)
	}
	for _, s := range []string{
		"",               // empty
		"d",              // width only
		"r",              // no number
		"rx",             // not a number
		"r1x",            // trailing junk
		"r1234567890",    // ten digits
		"r0_",            // trailing separator
		"r0__r1",         // empty item
		"_r0",            // empty first item
		"r0_r2",          // not consecutive
		"r0_u1",          // mixed kinds
		"r0_r1l",         // mixed widths
		"dr0l",           // 64-bit half
		"12x",            // bad number
		"-",              // sign only
		"1.25x",          // not a minifloat
		"cfx",            // cf without a number
		sixteen + "_r16", // 17 registers
	} {
		if a, ok := parseBody(s); ok || a != (Arg{}) {
			t.Errorf("%q: got %+v ok=%v, want a refusal", s, a, ok)
		}
	}
}

// A decimal that overflows int64 is an operand of its own kind, refused later
// as out of range, never a register or a name.
func TestParseBodyOverflowIsBig(t *testing.T) {
	for _, s := range []string{"99999999999999999999", "-99999999999999999999"} {
		if a, ok := parseBody(s); !ok || a.Kind != KindBig {
			t.Errorf("%q: got %+v ok=%v, want KindBig", s, a, ok)
		}
	}
}

// TestParseArgRefusals asserts each refusal of ParseArg: a token that is
// neither an operand nor a bare name.
func TestParseArgRefusals(t *testing.T) {
	for _, tok := range []string{
		"",        // empty
		"^",       // prefix only
		"$^",      // prefixes only
		"-",       // sign only
		"1.25x",   // not a minifloat, not a name
		"^sat",    // decorated name
		"sat.abs", // decorated name
		"^r0_r2",  // decorated non-operand
		"a-b",     // not a name
		"r0 r1",   // space
	} {
		a, err := ParseArg(tok)
		if !errors.Is(err, ErrSyntax) {
			t.Errorf("%q: got %+v err=%v, want ErrSyntax", tok, a, err)
		}
		if a != (Arg{}) {
			t.Errorf("%q: refusal returned %+v, want the zero Arg", tok, a)
		}
	}
	if _, err := ParseArg(""); err == nil || !strings.Contains(err.Error(), "empty token") {
		t.Errorf("empty token: %v", err)
	}
}

// TestParseArgName asserts that a token which is no operand spelling, and
// only such a token, becomes a modifier name.
func TestParseArgName(t *testing.T) {
	for _, tok := range []string{"cfx", "sat", "Lod_2", "_x", "r0_r2", "12x"} {
		a, err := ParseArg(tok)
		if err != nil || a.Kind != KindName || a.Name != tok {
			t.Errorf("%q: got %+v %v, want a name", tok, a, err)
		}
	}
}

func TestParseLine(t *testing.T) {
	mn, args, err := ParseLine("  fadd r0, r1.neg, 1.5 ", nil)
	if err != nil || mn != "fadd" {
		t.Fatalf("got %q %v", mn, err)
	}
	want := []Arg{Reg(0), Reg(1).Neg()}
	if len(args) != 3 || args[0].key() != want[0].key() || args[1].key() != want[1].key() ||
		args[2].Kind != KindFimm || args[2].String() != "1.5" {
		t.Fatalf("args %+v", args)
	}

	mn, args, err = ParseLine("nop", nil)
	if err != nil || mn != "nop" || len(args) != 0 {
		t.Fatalf("nop: %q %+v %v", mn, args, err)
	}

	for _, line := range []string{"", "   "} {
		if _, _, err := ParseLine(line, nil); !errors.Is(err, ErrSyntax) {
			t.Errorf("%q: %v, want ErrSyntax", line, err)
		}
	}

	mn, args, err = ParseLine("fadd r0, 1-x, r2", nil)
	if !errors.Is(err, ErrSyntax) || !strings.Contains(err.Error(), `"1-x"`) {
		t.Fatalf("bad operand: %v", err)
	}
	if mn != "fadd" || len(args) != 1 {
		t.Fatalf("bad operand: %q %+v, want the operands before it", mn, args)
	}
}

// TestParseLineMaxArgs asserts the operand bound on both sides.
func TestParseLineMaxArgs(t *testing.T) {
	ops := make([]string, MaxArgs+1)
	for i := range ops {
		ops[i] = "r0"
	}
	line := "op " + strings.Join(ops[:MaxArgs], ", ")
	if _, args, err := ParseLine(line, nil); err != nil || len(args) != MaxArgs {
		t.Fatalf("%d operands: %d %v", MaxArgs, len(args), err)
	}
	line = "op " + strings.Join(ops, ", ")
	_, args, err := ParseLine(line, nil)
	if !errors.Is(err, ErrSyntax) || !strings.Contains(err.Error(), "more than") {
		t.Fatalf("%d operands: %v", MaxArgs+1, err)
	}
	if len(args) != MaxArgs {
		t.Fatalf("%d operands: kept %d", MaxArgs+1, len(args))
	}
}

// TestParseLineReusesBuf asserts the documented reuse: a buffer with room
// means a parse allocates nothing.
func TestParseLineReusesBuf(t *testing.T) {
	buf := make([]Arg, 0, MaxArgs)
	allocs := testing.AllocsPerRun(100, func() {
		if _, _, err := ParseLine("fadd ^$r0l.abs, r4_r5_r6_r7, 1.5, cf3, sat", buf); err != nil {
			t.Fatal(err)
		}
	})
	if allocs != 0 {
		t.Fatalf("%v allocations per parse, want 0", allocs)
	}
}

// TestArgAgreesWithDecoder asserts that the operand model and the decoder's
// rendering agree on every value of a 16-bit operand field, including the
// validity verdict: the assembler and the disassembler read one description.
func TestArgAgreesWithDecoder(t *testing.T) {
	for _, props := range [][]Property{nil, {{"size32", 1}}, {{"size64", 1}}, {{"count", 2}}} {
		d := opISA(props...)
		enc := &d.isa.Encodings[0]
		for field := uint64(0); field < 1<<16; field++ {
			text, present, ok := d.operand(nil, &Operand{Kind: "e", Bits: Bits{{0, 15}}}, Word{field, 0})
			ds, found := fieldDesc(enc, Word{field, 0})
			if !found {
				t.Fatalf("field %#x: no case", field)
			}
			a, aPresent, aOK := ds.arg()
			if aPresent != present || aOK != ok || a.String() != string(text) {
				t.Fatalf("props %v field %#x: arg %q present=%v ok=%v, decoder %q present=%v ok=%v",
					props, field, a, aPresent, aOK, text, present, ok)
			}
		}
	}
}

// TestAbsentOperand asserts the "none" case on both sides: an encoding case
// without a kind renders nothing, is absent, and is not an error.
func TestAbsentOperand(t *testing.T) {
	d := &Decoder{isa: &ISA{Encodings: []Encoding{{Name: "e", Cases: []EncodingCase{{}}}}}}
	out, present, ok := d.operand([]byte("x"), &Operand{Kind: "e", Bits: Bits{{0, 3}}}, Word{5, 0})
	if string(out) != "x" || present || !ok {
		t.Fatalf("decoder: %q present=%v ok=%v", out, present, ok)
	}
	ds, found := fieldDesc(&d.isa.Encodings[0], Word{5, 0})
	if !found {
		t.Fatal("no case")
	}
	if a, present, ok := ds.arg(); a != (Arg{}) || present || !ok {
		t.Fatalf("arg: %+v present=%v ok=%v", a, present, ok)
	}
}
