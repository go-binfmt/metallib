package isa

import (
	"errors"
	"strings"
	"testing"
)

// opISA has one encoding "e" whose single case matches every field value.
// The operand field is 16 bits: reg 0-3, hint 4-5, lu 6, cache 7, mask 8-11,
// count 12-13.
func opISA(props ...Property) *Decoder {
	mod := func(name string, lo, hi int) Modifier {
		return Modifier{Name: name, Kind: "int", Bits: Bits{{lo, hi}}}
	}
	return &Decoder{isa: &ISA{Encodings: []Encoding{{Name: "e", Cases: []EncodingCase{{
		Kind: &Immediate{Name: "reg", Kind: "int", Bits: Bits{{0, 3}}},
		Modifiers: []Modifier{
			mod("hint", 4, 5), mod("lu", 6, 6), mod("cache", 7, 7),
			mod("mask", 8, 11), mod("count", 12, 13),
		},
		Properties: props,
	}}}}}}
}

func renderOp(d *Decoder, field uint64) (string, bool) {
	out, _, ok := d.operand(nil, &Operand{Kind: "e", Bits: Bits{{0, 15}}}, Word{field, 0})
	return string(out), ok
}

// TestOperandErrorPaths asserts each refusal and its exact rendering; Mesa's
// disasm-internal.h reports the same three conditions (:89-92 cache+lu, :131
// odd 32-bit, and "# missing hint" in gen-disasm.py).
func TestOperandErrorPaths(t *testing.T) {
	const hint1 = 1 << 4
	for _, c := range []struct {
		name  string
		props []Property
		field uint64
		want  string
		ok    bool
	}{
		{"hint1", nil, hint1, "r0l", true},
		{"missing-hint", nil, 0, "r0l", false},
		{"hint3-discard", nil, 3<<4 | 1, "^r0h", true},
		{"hint2-cache", nil, 2<<4 | 1, "$r0h", true},
		{"lu-modifier", nil, hint1 | 1<<6, "^r0l", true},
		{"cache-modifier", nil, hint1 | 1<<7, "$r0l", true},
		{"lu+cache-modifiers", nil, hint1 | 1<<6 | 1<<7, "^$r0l", false},
		{"hint3+cache", nil, 3<<4 | 1<<7, "^$r0l", false},
		{"hint2+lu", nil, 2<<4 | 1<<6, "^$r0l", false},
		{"odd-32bit", []Property{{"size32", 1}}, hint1 | 1, "r0", false},
		{"even-32bit", []Property{{"size32", 1}}, hint1 | 2, "r1", true},
		{"odd-64bit", []Property{{"size64", 1}}, hint1 | 1, "dr0", false},
	} {
		got, ok := renderOp(opISA(c.props...), c.field)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: got %q ok=%v, want %q ok=%v", c.name, got, ok, c.want, c.ok)
		}
	}
}

// TestRegisterCount reproduces Mesa's counts: MAX2(count, 1)
// (disasm-internal.h:85), the mask's popcount (gen-disasm.py:103) and the
// count modifier's "?: 4" (gen-disasm.py:105).
func TestRegisterCount(t *testing.T) {
	const hint1 = 1 << 4
	for _, c := range []struct {
		name  string
		props []Property
		field uint64
		want  string
	}{
		{"mask-0-prints-one", nil, hint1, "r0l"},
		{"mask-3", nil, hint1 | 3<<8, "r0l_r0h"},
		{"count-property-0", []Property{{"count", 0}}, hint1, "r0l"},
		{"count-property-2", []Property{{"count", 2}}, hint1, "r0l_r0h"},
	} {
		got, _ := renderOp(opISA(c.props...), c.field)
		if got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}

func TestCountModifierZeroIsFour(t *testing.T) {
	d := &Decoder{isa: &ISA{Encodings: []Encoding{{Name: "e", Cases: []EncodingCase{{
		Kind:      &Immediate{Name: "reg", Kind: "int", Bits: Bits{{0, 3}}},
		Modifiers: []Modifier{{Name: "count", Kind: "int", Bits: Bits{{4, 6}}}},
	}}}}}}
	if got, _ := renderOp(d, 0); got != "r0l_r0h_r1l_r1h" {
		t.Errorf("count 0: %q", got)
	}
	if got, _ := renderOp(d, 2<<4); got != "r0l_r0h" {
		t.Errorf("count 2: %q", got)
	}
}

// Truncation keeps an error found earlier in the same instruction: the first
// error wins, and the text is still bounded.
func TestTruncationKeepsEarlierError(t *testing.T) {
	var srcs []Operand
	for range 100 {
		srcs = append(srcs, Operand{Kind: "e", Bits: Bits{{0, 15}}})
	}
	dec := opISA(Property{"size64", 1})
	dec.isa.Instrs = []Instruction{{
		Name: "big", Display: "big", Length: []int{2}, Sources: srcs,
		Exact: Exact{Mask: Word{0, 0}, Value: Word{0, 0}}, Known: Word{^uint64(0), 0},
	}}
	r, err := dec.Decode([]byte{0x00, 0x0f}) // hint 0: every operand is bad
	if !errors.Is(err, ErrOperand) || len(r.Text) != MaxTextBytes {
		t.Fatalf("len %d err %v", len(r.Text), err)
	}
}

func TestTextIsBounded(t *testing.T) {
	var srcs []Operand
	for range 100 {
		srcs = append(srcs, Operand{Kind: "e", Bits: Bits{{0, 15}}})
	}
	dec := opISA(Property{"size64", 1})
	dec.isa.Instrs = []Instruction{{
		Name: "big", Display: "big", Length: []int{2}, Sources: srcs,
		Exact: Exact{Mask: Word{0, 0}, Value: Word{0, 0}}, Known: Word{^uint64(0), 0},
	}}
	r, err := dec.Decode([]byte{0x10, 0x0f}) // hint 1, mask 0xf: four registers per operand
	if !errors.Is(err, ErrOperand) || len(r.Text) != MaxTextBytes || !strings.HasPrefix(r.Text, "big") {
		t.Fatalf("len %d err %v", len(r.Text), err)
	}
}
