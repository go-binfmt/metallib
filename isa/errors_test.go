package isa

import (
	"strings"
	"testing"
)

func TestParseBitRangeRejectsEachHalf(t *testing.T) {
	for _, s := range []string{"x", "x:3", "3:y", "5:2"} {
		if _, err := ParseBitRange(s); err == nil {
			t.Errorf("%q accepted", s)
		}
	}
	if _, err := ParseBitRange("3:y"); err == nil || !strings.Contains(err.Error(), "bad bit range") {
		t.Errorf("3:y: %v", err)
	}
}

func TestMaskBounds(t *testing.T) {
	for _, b := range []Bits{{{-1, 3}}, {{0, WordBits}}} {
		if _, err := b.Mask(); err == nil || !strings.Contains(err.Error(), "outside") {
			t.Errorf("%v: %v", b, err)
		}
	}
	if _, err := (Bits{{0, 0}, {WordBits - 1, WordBits - 1}}).Mask(); err != nil {
		t.Errorf("edge bits refused: %v", err)
	}
}

func TestSignExtendBounds(t *testing.T) {
	if signExtend(0xff, 0) != 255 || signExtend(0xff, -3) != 255 {
		t.Error("non-positive size must not extend")
	}
	if signExtend(1<<63, 64) != -1<<63 || signExtend(5, 70) != 5 {
		t.Error("size >= 64 must pass through")
	}
	if signExtend(0xff, 8) != -1 || signExtend(0x7f, 8) != 127 {
		t.Error("8-bit extension")
	}
}

func TestAppendValueUnknownEnum(t *testing.T) {
	d := &Decoder{isa: &ISA{Enums: []Enum{{Kind: "k", Values: []EnumValue{{Value: 1, Name: "one"}}}}}}
	out, present, ok := d.appendValue(nil, 9, "k", 4)
	if string(out) != "unk9" || !present || ok {
		t.Errorf("unknown value: %q %v %v", out, present, ok)
	}
	out, present, ok = d.appendValue(nil, 1, "k", 4)
	if string(out) != "one" || !present || !ok {
		t.Errorf("known value: %q %v %v", out, present, ok)
	}
}

func TestOperandWithoutEncodingOrCase(t *testing.T) {
	d := &Decoder{isa: &ISA{Encodings: []Encoding{{
		Name:  "e",
		Cases: []EncodingCase{{Exact: Exact{Mask: Word{1, 0}, Value: Word{1, 0}}}},
	}}}}
	for _, c := range []struct {
		kind string
		w    Word
	}{{"missing", Word{1, 0}}, {"e", Word{0, 0}}} {
		out, present, ok := d.operand([]byte("x"), &Operand{Kind: c.kind, Bits: Bits{{0, 0}}}, c.w)
		if string(out) != "x" || present || ok {
			t.Errorf("%s: %q %v %v", c.kind, out, present, ok)
		}
	}
}

func TestValidateNamesItsCause(t *testing.T) {
	bad := Bits{{0, 70}}
	enc := func(c EncodingCase) []Encoding { return []Encoding{{Name: "e", Cases: []EncodingCase{c}}} }
	ins := func(i Instruction) []Instruction {
		if i.Length == nil {
			i.Length = []int{2}
		}
		return []Instruction{i}
	}
	cases := []struct {
		name string
		a    ISA
		want string
	}{
		{"dup-encoding", ISA{Encodings: append(enc(EncodingCase{}), enc(EncodingCase{})...)}, "duplicate encoding"},
		{"enc-modifier", ISA{Encodings: enc(EncodingCase{Modifiers: []Modifier{{Name: "m", Bits: bad}}})}, "modifier m"},
		{"enc-kind", ISA{Encodings: enc(EncodingCase{Kind: &Immediate{Bits: bad}})}, "encoding e"},
		{"dup-ins", ISA{Instrs: append(ins(Instruction{Name: "a"}), ins(Instruction{Name: "a"})...)}, "multiple instructions"},
		{"no-length", ISA{Instrs: ins(Instruction{Name: "a", Length: []int{}})}, "bad length list"},
		{"three-lengths", ISA{Instrs: ins(Instruction{Name: "a", Length: []int{2, 4, 6}})}, "bad length list"},
		{"length-range", ISA{Instrs: ins(Instruction{Name: "a", Length: []int{MaxInstrBytes + 1}})}, "out of range"},
		{"unknown-encoding", ISA{Instrs: ins(Instruction{Name: "a", Sources: []Operand{{Kind: "zz"}}})}, "unknown encoding"},
		{"operand-bits", ISA{Encodings: enc(EncodingCase{}), Instrs: ins(Instruction{Name: "a", Dests: []Operand{{Kind: "e", Bits: bad}}})}, "wider than 64"},
		{"immediate-bits", ISA{Instrs: ins(Instruction{Name: "a", Immediates: []Immediate{{Bits: bad}}})}, "wider than 64"},
		{"modifier-bits", ISA{Instrs: ins(Instruction{Name: "a", Modifiers: []Modifier{{Bits: bad}}})}, "wider than 64"},
	}
	for _, c := range cases {
		err := c.a.Validate()
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
}
