package isa

import (
	"errors"
	"testing"
)

func TestBitRange(t *testing.T) {
	r, err := ParseBitRange("3:5")
	if err != nil || r.Size() != 3 || r.String() != "3:5" {
		t.Fatalf("%v %v", r, err)
	}
	if r, _ := ParseBitRange("7"); r.String() != "7" {
		t.Fatal(r)
	}
	for _, bad := range []string{"", "a", "5:3", "1:b"} {
		if _, err := ParseBitRange(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	// Python floor modulo: -4 in a 48-bit encoding is bit 44.
	if got := (BitRange{-4, -3}).Specialize(48); got != (BitRange{44, 45}) {
		t.Fatal(got)
	}
}

func TestBitsExtract(t *testing.T) {
	b, err := ParseBits("0:1 8:9")
	if err != nil {
		t.Fatal(err)
	}
	w := Word{0x0302, 0}
	if got := b.Extract(w); got != 0b1110 {
		t.Fatalf("extract = %b", got)
	}
	var hi Word
	hi = hi.Set(100)
	hb, _ := ParseBits("100")
	if hb.Extract(hi) != 1 || !hi.Bit(100) || hi.Bit(-1) || hi.Bit(200) {
		t.Fatal("high bit")
	}
	over, _ := ParseBits("0:3 2")
	if over.Validate() == nil {
		t.Fatal("overlap accepted")
	}
	wide, _ := ParseBits("0:40 50:80")
	if wide.Validate() == nil {
		t.Fatal("wide accepted")
	}
	if _, err := ParseBits("0 x"); err == nil {
		t.Fatal("bad list accepted")
	}
}

func TestLowMask(t *testing.T) {
	for _, n := range []int{0, 1, 63, 64, 65, 128, 200} {
		m := LowMask(n)
		for i := 0; i < WordBits; i++ {
			if m.Bit(i) != (i < n) {
				t.Fatalf("LowMask(%d) bit %d", n, i)
			}
		}
	}
}

func TestNewExact(t *testing.T) {
	m, _ := ParseBits("0:1 4")
	mask, _ := m.Mask()
	e, err := NewExact(mask, "101")
	if err != nil {
		t.Fatal(err)
	}
	// MSB first: '1' -> bit 4, '0' -> bit 1, '1' -> bit 0.
	if e.Value[0] != 0b10001 || !e.Match(Word{0b10001, 0}) || e.Match(Word{0b10011, 0}) {
		t.Fatalf("%+v", e)
	}
	if _, err := NewExact(mask, "10"); err == nil {
		t.Fatal("short accepted")
	}
	if _, err := NewExact(mask, "1x1"); err == nil {
		t.Fatal("bad digit accepted")
	}
	if z, _ := NewExact(mask, ""); z.Value != (Word{}) || z.Mask != mask {
		t.Fatal("zero")
	}
}

func tiny() *ISA {
	return &ISA{
		Enums: []Enum{{Kind: "k", Values: []EnumValue{{Value: 1, Name: "one"}}}},
		Encodings: []Encoding{{Name: "e", Cases: []EncodingCase{{
			Kind: &Immediate{Name: "imm", Kind: "int", Bits: Bits{{0, 2}}},
		}}}},
		Instrs: []Instruction{{
			Name: "nop", Display: "nop", Length: []int{2},
			Exact: Exact{Mask: Word{0xff, 0}, Value: Word{0x42, 0}},
			Known: Word{0xff, 0},
		}, {
			Name: "op", Display: "op", Length: []int{2},
			Exact:   Exact{Mask: Word{0xf, 0}, Value: Word{0x7, 0}},
			Known:   Word{0xff, 0},
			Sources: []Operand{{Kind: "e", Bits: Bits{{4, 6}}}},
		}},
	}
}

func TestDecoder(t *testing.T) {
	d, err := New(tiny())
	if err != nil {
		t.Fatal(err)
	}
	if d.ISA() == nil {
		t.Fatal("nil ISA")
	}
	r, err := d.Decode([]byte{0x42, 0})
	if err != nil || r.Text != "nop" || r.Len != 2 {
		t.Fatalf("%+v %v", r, err)
	}
	r, err = d.Decode([]byte{0x57, 0})
	if err != nil || r.Text != "op       5" || r.Len != 2 {
		t.Fatalf("%+v %v", r, err)
	}
	if r, err = d.Decode([]byte{0x17, 0x80}); !errors.Is(err, ErrUnknownBits) || r.Len != 2 {
		t.Fatalf("%+v %v", r, err)
	}
	if r, err = d.Decode([]byte{0xee, 0xee}); !errors.Is(err, ErrUnknown) || r.Len != 2 || r.Text != "<unknown instr>" {
		t.Fatalf("%+v %v", r, err)
	}
	if r, err = d.Decode([]byte{0xee}); !errors.Is(err, ErrUnknown) || r.Len != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	if r, err = d.Decode([]byte{0x42}); !errors.Is(err, ErrTruncated) || r.Len != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	if r, err = d.Decode(nil); !errors.Is(err, ErrTruncated) || r.Len != 0 {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestValidate(t *testing.T) {
	a := tiny()
	a.Instrs[1].Sources[0].Kind = "missing"
	if _, err := New(a); err == nil {
		t.Fatal("unknown encoding accepted")
	}
	b := tiny()
	b.Instrs[0].Length = []int{99}
	if b.Validate() == nil {
		t.Fatal("long length accepted")
	}
	c := tiny()
	c.Instrs[1].Name = "nop"
	if c.Validate() == nil {
		t.Fatal("duplicate accepted")
	}
}

func TestMinifloat(t *testing.T) {
	for n, want := range map[uint8]string{0: "0.0", 0x70: "16.0", 0xf0: "-16.0", 0x01: "0.015625", 0x30: "1.0"} {
		if got := string(AppendMinifloat(nil, n)); got != want {
			t.Errorf("%#x: %s want %s", n, got, want)
		}
	}
}
