package isa

import (
	"bytes"
	"errors"
	"testing"
)

func TestEncodeErrorText(t *testing.T) {
	if got := (&EncodeError{Mnemonic: "x", Index: 1, Err: ErrOperandRange}).Error(); got != "x: operand 2: "+ErrOperandRange.Error() {
		t.Errorf("indexed: %q", got)
	}
	if got := (&EncodeError{Mnemonic: "x", Index: 0, Err: ErrOperandRange}).Error(); got != "x: operand 1: "+ErrOperandRange.Error() {
		t.Errorf("first operand: %q", got)
	}
	if got := (&EncodeError{Mnemonic: "x", Index: -1, Err: ErrOperandCount}).Error(); got != "x: "+ErrOperandCount.Error() {
		t.Errorf("no operand: %q", got)
	}
}

func TestAllDigits(t *testing.T) {
	for s, want := range map[string]bool{"": false, "0": true, "123": true, "12a": false, "a": false, "-1": false} {
		if allDigits(s) != want {
			t.Errorf("allDigits(%q) = %v", s, !want)
		}
	}
}

func TestEncodeNameRefusal(t *testing.T) {
	e := NewEncoder(refusalDecoder(Instruction{}))
	if _, err := e.EncodeName(nil, "nope"); !errors.Is(err, ErrUnknownMnemonic) {
		t.Errorf("unknown name: %v", err)
	}
	if out, err := e.EncodeName(nil, "x"); err != nil || !bytes.Equal(out, []byte{0, 0}) {
		t.Errorf("known name: %x %v", out, err)
	}
	if !e.Has("x") || e.Has("nope") {
		t.Error("Has")
	}
}

func TestEncodeRefusalClasses(t *testing.T) {
	op := func(kind string) []Operand { return []Operand{{Kind: kind, Bits: Bits{{0, 15}}}} }
	nib := Bits{{0, 3}}
	uimm := []Immediate{{Name: "i", Kind: "uint", Bits: nib}}
	simm := []Immediate{{Name: "i", Kind: "signed", Bits: nib}}
	eimm := []Immediate{{Name: "i", Kind: "k", Bits: nib}}
	flag := []Modifier{{Name: "m", Kind: "int", Display: "sat", Bits: Bits{{0, 0}}}}
	emod := []Modifier{{Name: "m", Kind: "k", Bits: nib}}
	lenmod := []Modifier{{Name: "length", Kind: "int", Display: "len", Bits: Bits{{0, 0}}}}
	for _, c := range []struct {
		name string
		ins  Instruction
		args []Arg
		want []byte
		err  error
		idx  int
	}{
		{"uimm-ok", Instruction{Immediates: uimm}, []Arg{Imm(15)}, []byte{15, 0}, nil, 0},
		{"uimm-high", Instruction{Immediates: uimm}, []Arg{Imm(16)}, nil, ErrOperandRange, 0},
		{"uimm-neg", Instruction{Immediates: uimm}, []Arg{Imm(-1)}, nil, ErrOperandRange, 0},
		{"uimm-name", Instruction{Immediates: uimm}, []Arg{Mod("foo")}, nil, ErrUnsupportedModifier, 0},
		{"uimm-reg", Instruction{Immediates: uimm}, []Arg{Reg(0)}, nil, ErrBadOperand, 0},
		{"uimm-missing", Instruction{Immediates: uimm}, nil, nil, ErrOperandCount, -1},
		{"uimm-extra-num", Instruction{Immediates: uimm}, []Arg{Imm(1), Imm(2)}, nil, ErrOperandCount, 1},
		{"uimm-extra-name", Instruction{Immediates: uimm}, []Arg{Imm(1), Mod("foo")}, nil, ErrUnsupportedModifier, 1},
		{"simm-min", Instruction{Immediates: simm}, []Arg{Imm(-8)}, []byte{8, 0}, nil, 0},
		{"simm-max", Instruction{Immediates: simm}, []Arg{Imm(7)}, []byte{7, 0}, nil, 0},
		{"simm-high", Instruction{Immediates: simm}, []Arg{Imm(8)}, nil, ErrOperandRange, 0},
		{"simm-low", Instruction{Immediates: simm}, []Arg{Imm(-9)}, nil, ErrOperandRange, 0},
		{"enum-imm-ok", Instruction{Immediates: eimm}, []Arg{Mod("one")}, []byte{1, 0}, nil, 0},
		{"enum-imm-default", Instruction{Immediates: eimm}, nil, []byte{0, 0}, nil, 0},
		{"enum-imm-bad-name", Instruction{Immediates: eimm}, []Arg{Mod("nope")}, nil, ErrUnsupportedModifier, 0},
		// An omittable slot is skipped when the operand does not fit, and the
		// operand is then left over.
		{"enum-imm-reg", Instruction{Immediates: eimm}, []Arg{Reg(0)}, nil, ErrOperandCount, 0},
		{"enum-imm-blank", Instruction{Immediates: eimm}, []Arg{Blank()}, nil, ErrOperandCount, 0},
		{"enum-imm-num", Instruction{Immediates: eimm}, []Arg{Imm(1)}, nil, ErrOperandCount, 0},
		{"flag-set", Instruction{Modifiers: flag}, []Arg{Mod("sat")}, []byte{1, 0}, nil, 0},
		{"flag-clear", Instruction{Modifiers: flag}, nil, []byte{0, 0}, nil, 0},
		{"flag-bad-name", Instruction{Modifiers: flag}, []Arg{Mod("nope")}, nil, ErrUnsupportedModifier, 0},
		{"flag-num", Instruction{Modifiers: flag}, []Arg{Imm(1)}, nil, ErrOperandCount, 0},
		{"enum-mod-ok", Instruction{Modifiers: emod}, []Arg{Mod("one")}, []byte{1, 0}, nil, 0},
		{"enum-mod-bad-name", Instruction{Modifiers: emod}, []Arg{Mod("nope")}, nil, ErrUnsupportedModifier, 0},
		{"length-modifier", Instruction{Modifiers: lenmod}, []Arg{Mod("len")}, nil, ErrUnsupportedModifier, 0},
		{"src-ok", Instruction{Sources: op("e")}, []Arg{RegLo(0)}, []byte{0x10, 0}, nil, 0},
		{"src-num", Instruction{Sources: op("e")}, []Arg{Imm(0)}, nil, ErrOperandRange, 0},
		{"src-cf", Instruction{Sources: op("e")}, []Arg{CF(0)}, nil, ErrBadOperand, 0},
		{"src-reg-far", Instruction{Sources: op("e")}, []Arg{Reg(99)}, nil, ErrBadOperand, 0},
		{"src-name", Instruction{Sources: op("e")}, []Arg{Mod("a")}, nil, ErrUnsupportedModifier, 0},
		{"src-blank", Instruction{Sources: op("e")}, []Arg{Blank()}, nil, ErrBadOperand, 0},
		{"src-absent-ok", Instruction{Sources: op("n")}, nil, []byte{0, 0}, nil, 0},
		{"src-required", Instruction{Sources: op("e")}, nil, nil, ErrOperandCount, -1},
		{"src-blank-absent", Instruction{Sources: op("n")}, []Arg{Blank()}, nil, ErrOperandCount, 0},
		{"dst-blank", Instruction{Dests: op("n")}, []Arg{Blank()}, []byte{0, 0}, nil, 0},
		{"dst-blank-no-absent", Instruction{Dests: op("e")}, []Arg{Blank()}, nil, ErrBadOperand, 0},
		{"dst-omitted", Instruction{Dests: op("n")}, nil, nil, ErrOperandCount, -1},
		{"unknown-kind", Instruction{Sources: op("zz")}, []Arg{Reg(0)}, nil, ErrBadOperand, 0},
		{"unknown-kind-omitted", Instruction{Sources: op("zz")}, nil, nil, ErrOperandCount, -1},
		{"too-wide", Instruction{Immediates: []Immediate{{Name: "i", Kind: "uint", Bits: Bits{{16, 19}}}}}, []Arg{Imm(1)}, nil, ErrNotEncodable, -1},
	} {
		d := refusalDecoder(c.ins)
		out, err := NewEncoder(d).Encode(nil, "x", c.args...)
		if !errors.Is(err, c.err) || (c.err == nil && err != nil) {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.err)
			continue
		}
		if c.err == nil {
			if !bytes.Equal(out, c.want) {
				t.Errorf("%s: %x, want %x", c.name, out, c.want)
			}
			continue
		}
		var ee *EncodeError
		if !errors.As(err, &ee) || ee.Index != c.idx || len(out) != 0 {
			t.Errorf("%s: %v index %d (want %d), wrote %x", c.name, err, ee.Index, c.idx, out)
		}
	}
}

// An instruction that decodes as another one is not encodable.
func TestEncodeShadowedInstruction(t *testing.T) {
	d := refusalDecoder(Instruction{})
	d.isa.Instrs = append(d.isa.Instrs, Instruction{Name: "y", Display: "y", Length: []int{2}, Known: Word{^uint64(0), 0}})
	e := NewEncoder(d)
	if _, err := e.EncodeName(nil, "y"); !errors.Is(err, ErrNotEncodable) {
		t.Errorf("shadowed: %v", err)
	}
	if out, err := e.EncodeName(nil, "x"); err != nil || len(out) != 2 {
		t.Errorf("first: %x %v", out, err)
	}
}
