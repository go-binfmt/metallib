// Package isa is a generation-neutral model of bit-field instruction
// descriptions for Apple GPU (AGX) machine code, and the decoder that
// interprets it.
//
// The model follows Mesa's src/asahi/isa/isa.py (MIT, Copyright 2025 Valve
// Corporation; see NOTICE): an instruction is an exact-match pattern plus
// operands, immediates and modifiers, each one a list of bit ranges that are
// concatenated, least significant range first. Per-generation tables are
// generated into sub-packages (isa/g13) by internal/gen.
package isa

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Word is a 128-bit little-endian instruction word: bit i of the instruction
// is bit i%64 of Word[i/64]. The longest AGX instruction known is 12 bytes.
type Word [2]uint64

// WordBits is the number of bits in a Word.
const WordBits = 128

// Or returns the bitwise union of w and o.
func (w Word) Or(o Word) Word { return Word{w[0] | o[0], w[1] | o[1]} }

// And returns the bitwise intersection of w and o.
func (w Word) And(o Word) Word { return Word{w[0] & o[0], w[1] & o[1]} }

// Overlaps reports whether w and o share a set bit.
func (w Word) Overlaps(o Word) bool { return w[0]&o[0] != 0 || w[1]&o[1] != 0 }

// Bit reports whether bit i is set; bits outside [0, 128) are clear.
func (w Word) Bit(i int) bool {
	if i < 0 || i >= WordBits {
		return false
	}
	return w[i>>6]>>(uint(i)&63)&1 != 0
}

// Set returns w with bit i set.
func (w Word) Set(i int) Word {
	w[i>>6] |= 1 << (uint(i) & 63)
	return w
}

// LowMask returns a Word with the low n bits set (0 <= n <= 128).
func LowMask(n int) Word {
	var w Word
	switch {
	case n >= 128:
		w = Word{^uint64(0), ^uint64(0)}
	case n >= 64:
		w = Word{^uint64(0), 1<<(uint(n)-64) - 1}
	case n > 0:
		w = Word{1<<uint(n) - 1, 0}
	}
	return w
}

// field returns size bits of w starting at start, size <= 64.
func (w Word) field(start, size uint) uint64 {
	var v uint64
	if start < 64 {
		v = w[0]>>start | w[1]<<(64-start)
	} else {
		v = w[1] >> (start - 64)
	}
	if size < 64 {
		v &= 1<<size - 1
	}
	return v
}

// BitRange is an inclusive range of bit positions. A negative position is
// relative to the end of the longest encoding of an instruction and must be
// specialized (see Specialize) before use.
type BitRange struct{ Start, End int }

// ParseBitRange parses "N" or "N:M".
func ParseBitRange(spec string) (BitRange, error) {
	a, b, found := strings.Cut(spec, ":")
	s, err := strconv.Atoi(a)
	if err != nil {
		return BitRange{}, fmt.Errorf("isa: bad bit range %q", spec)
	}
	e := s
	if found {
		if e, err = strconv.Atoi(b); err != nil {
			return BitRange{}, fmt.Errorf("isa: bad bit range %q", spec)
		}
	}
	if s > e {
		return BitRange{}, fmt.Errorf("isa: bit range %q is reversed", spec)
	}
	return BitRange{s, e}, nil
}

// Size is the number of bits in the range.
func (r BitRange) Size() int { return r.End - r.Start + 1 }

// Specialize maps a range with negative positions onto an encoding of length
// bits, using the floor modulo of Python (as Mesa does).
func (r BitRange) Specialize(length int) BitRange {
	mod := func(x int) int { return ((x % length) + length) % length }
	return BitRange{mod(r.Start), mod(r.End)}
}

// String renders the range as it is written in the XML.
func (r BitRange) String() string {
	if r.Start == r.End {
		return strconv.Itoa(r.Start)
	}
	return fmt.Sprintf("%d:%d", r.Start, r.End)
}

// Bits is an ordered list of ranges whose bits are concatenated, the first
// range supplying the least significant bits of the value.
type Bits []BitRange

// ParseBits parses a space-separated list of ranges.
func ParseBits(spec string) (Bits, error) {
	var b Bits
	for _, f := range strings.Fields(spec) {
		r, err := ParseBitRange(f)
		if err != nil {
			return nil, err
		}
		b = append(b, r)
	}
	return b, nil
}

// Size is the total number of bits.
func (b Bits) Size() int {
	n := 0
	for _, r := range b {
		n += r.Size()
	}
	return n
}

// Mask is the union of the ranges. It is an error for ranges to overlap or
// to leave [0, 128).
func (b Bits) Mask() (Word, error) {
	var m Word
	for _, r := range b {
		if r.Start < 0 || r.End >= WordBits {
			return m, fmt.Errorf("isa: bit range %v outside [0,%d)", r, WordBits)
		}
		rm := LowMask(r.End + 1).And(notWord(LowMask(r.Start)))
		if m.Overlaps(rm) {
			return m, fmt.Errorf("isa: overlapping bit ranges in %v", b)
		}
		m = m.Or(rm)
	}
	return m, nil
}

func notWord(w Word) Word { return Word{^w[0], ^w[1]} }

// Specialize specializes every range.
func (b Bits) Specialize(length int) Bits {
	out := make(Bits, len(b))
	for i, r := range b {
		out[i] = r.Specialize(length)
	}
	return out
}

// Extract concatenates the ranges' bits of w. Ranges must lie in [0, 128)
// and Size must not exceed 64 (both checked by Validate at generation time;
// out-of-contract input yields garbage, never a panic).
func (b Bits) Extract(w Word) uint64 {
	var acc uint64
	var n uint
	for _, r := range b {
		if r.Start < 0 || r.Start >= WordBits || r.Size() <= 0 || r.Size() > 64 {
			continue
		}
		acc |= w.field(uint(r.Start), uint(r.Size())) << (n & 63)
		n += uint(r.Size())
	}
	return acc
}

// Validate reports whether the bits are usable by Extract and Mask.
func (b Bits) Validate() error {
	if b.Size() > 64 {
		return fmt.Errorf("isa: field %v wider than 64 bits", b)
	}
	_, err := b.Mask()
	return err
}

// Exact is a pattern: an instruction (or encoding case) matches a value v
// when v&Mask == Value.
type Exact struct{ Mask, Value Word }

// Union merges o into e.
func (e *Exact) Union(o Exact) {
	e.Mask = e.Mask.Or(o.Mask)
	e.Value = e.Value.Or(o.Value)
}

// Match reports whether v matches the pattern.
func (e Exact) Match(v Word) bool { return v.And(e.Mask) == e.Value }

// NewExact parses a string of '0' and '1' written most significant bit
// first, and deposits its bits into the set bits of mask, lowest first (x86
// pdep), as Mesa's parse_bitstring and deposit_bits do. An empty string
// means all zeros (Mesa's <zero> element).
func NewExact(mask Word, bitstring string) (Exact, error) {
	if bitstring == "" {
		return Exact{Mask: mask}, nil
	}
	n := 0
	for i := 0; i < WordBits; i++ {
		if mask.Bit(i) {
			n++
		}
	}
	if len(bitstring) != n {
		return Exact{}, fmt.Errorf("isa: bitstring %q does not fit a mask of %d bits", bitstring, n)
	}
	var v Word
	idx := len(bitstring) - 1 // reversed: the last character is value bit 0
	for i := 0; i < WordBits; i++ {
		if !mask.Bit(i) {
			continue
		}
		switch bitstring[idx] {
		case '1':
			v = v.Set(i)
		case '0':
		default:
			return Exact{}, fmt.Errorf("isa: bad bit %q in %q", bitstring[idx], bitstring)
		}
		idx--
	}
	return Exact{Mask: mask, Value: v}, nil
}

// EnumValue is one named value of an Enum.
type EnumValue struct {
	Value   int
	Name    string
	Default bool // a default value prints nothing
}

// Enum names the values of a field.
type Enum struct {
	Kind   string
	Values []EnumValue
}

// Lookup returns the value named v.
func (e *Enum) Lookup(v uint64) (EnumValue, bool) {
	for _, x := range e.Values {
		if uint64(x.Value) == v {
			return x, true
		}
	}
	return EnumValue{}, false
}

// Immediate is a numeric field. Kind is "int", "signed", or the Kind of an
// Enum.
type Immediate struct {
	Name  string
	Kind  string
	Bits  Bits
	Shift int
}

// Modifier is a field printed by name. Kind is "int" (a flag printing Display
// when set) or the Kind of an Enum.
type Modifier struct {
	Name    string
	Display string
	Kind    string
	Bits    Bits
}

// Operand refers to an Encoding (by Kind) whose value sits in Bits.
type Operand struct {
	Kind   string
	Bits   Bits
	IsDest bool
}

// Property is a constant attached to an encoding case.
type Property struct {
	Name  string
	Value int
}

// EncodingCase is one alternative of an Encoding.
type EncodingCase struct {
	Exact      Exact
	Modifiers  []Modifier
	Kind       *Immediate // what the operand is: reg, uniform, imm, fimm, cf, ts, ss, signed...
	Properties []Property
}

// Encoding describes how an operand field is decoded: the first matching
// case wins.
type Encoding struct {
	Name  string
	Cases []EncodingCase
}

// Instruction is one entry of the instruction table. Length has one entry
// (fixed) or two (short and long, selected by the bit at LengthBit).
type Instruction struct {
	Name       string
	Display    string
	Length     []int
	LengthBit  int // bit selecting Length[1] when len(Length) == 2
	Exact      Exact
	Known      Word // every bit the description accounts for
	Modifiers  []Modifier
	Dests      []Operand
	Sources    []Operand
	Immediates []Immediate
}

// ISA is a complete description of one generation.
type ISA struct {
	Enums     []Enum
	Encodings []Encoding
	Instrs    []Instruction
}

// Errors reported by Decode alongside a Result that still makes progress.
var (
	ErrTruncated   = errors.New("isa: truncated instruction")
	ErrUnknown     = errors.New("isa: unknown instruction")
	ErrUnknownBits = errors.New("isa: bits set that the description does not know")
	ErrOperand     = errors.New("isa: invalid operand encoding")
)
