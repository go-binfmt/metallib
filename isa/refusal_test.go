package isa

import (
	"errors"
	"strings"
	"testing"
)

// refusalDecoder describes encodings "e" (valid only with hint 1 in bits 4-5),
// "n" (a case without a kind: the operand is absent) and "c" (a count property
// of 20, past the 16-register bound), and an enum "k" whose value 0 is the
// default and 1 is "one".
func refusalDecoder(ins Instruction) *Decoder {
	hint := Modifier{Name: "hint", Kind: "int", Bits: Bits{{4, 5}}}
	reg := &Immediate{Name: "reg", Kind: "int", Bits: Bits{{0, 3}}}
	ins.Name, ins.Display, ins.Length = "x", "x", []int{2}
	ins.Known = Word{^uint64(0), 0}
	return &Decoder{isa: &ISA{
		Enums: []Enum{{Kind: "k", Values: []EnumValue{{Value: 0, Name: "zero", Default: true}, {Value: 1, Name: "one"}}}},
		Encodings: []Encoding{
			{Name: "e", Cases: []EncodingCase{{Kind: reg, Modifiers: []Modifier{hint}}}},
			{Name: "n", Cases: []EncodingCase{{}}},
			{Name: "c", Cases: []EncodingCase{{Kind: reg, Modifiers: []Modifier{hint}, Properties: []Property{{"count", 20}}}}},
		},
		Instrs: []Instruction{ins},
	}}
}

func TestEachOperandKindReportsErrOperand(t *testing.T) {
	op := func(kind string) []Operand { return []Operand{{Kind: kind, Bits: Bits{{0, 15}}}} }
	field := Bits{{0, 3}}
	pad := "x" + strings.Repeat(" ", 8)
	const good, bad = 0x10, 0x00 // hint 1 is valid, hint 0 is "missing hint"
	for _, c := range []struct {
		name string
		ins  Instruction
		code byte
		want string
		err  error
	}{
		{"dest-ok", Instruction{Dests: op("e")}, good, pad + "r0l", nil},
		{"dest-bad", Instruction{Dests: op("e")}, bad, pad + "r0l", ErrOperand},
		{"dest-absent", Instruction{Dests: op("n")}, good, pad + "_", nil},
		{"source-ok", Instruction{Sources: op("e")}, good, pad + "r0l", nil},
		{"source-bad", Instruction{Sources: op("e")}, bad, pad + "r0l", ErrOperand},
		{"source-absent", Instruction{Sources: op("n")}, good, "x", nil},
		{"imm-one", Instruction{Immediates: []Immediate{{Name: "i", Kind: "k", Bits: field}}}, 1, pad + "one", nil},
		{"imm-unknown", Instruction{Immediates: []Immediate{{Name: "i", Kind: "k", Bits: field}}}, 9, pad + "unk9", ErrOperand},
		{"imm-default-prints-nothing", Instruction{Immediates: []Immediate{{Name: "i", Kind: "k", Bits: field}}}, 0, "x", nil},
		{"modifier-one", Instruction{Modifiers: []Modifier{{Name: "m", Kind: "k", Bits: field}}}, 1, pad + "one", nil},
		{"modifier-unknown", Instruction{Modifiers: []Modifier{{Name: "m", Kind: "k", Bits: field}}}, 9, pad + "unk9", ErrOperand},
		{"count-past-16", Instruction{Sources: op("c")}, good,
			pad + "r0l_r0h_r1l_r1h_r2l_r2h_r3l_r3h_r4l_r4h_r5l_r5h_r6l_r6h_r7l_r7h", ErrOperand},
	} {
		r, err := refusalDecoder(c.ins).Decode([]byte{c.code, 0})
		if r.Text != c.want || !errors.Is(err, c.err) || (c.err == nil && err != nil) {
			t.Errorf("%s: got %q err %v, want %q err %v", c.name, r.Text, err, c.want, c.err)
		}
	}
}
