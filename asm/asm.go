// Package asm assembles Apple GPU machine code.
//
// An Assembler is created for one GPU generation (NewAssembler) and appends one
// instruction per call: a typed method per mnemonic (Imadd, Ldimm, StackAdjust,
// ... generated from the same ISA description as the decoder), or Emit / Asm for
// a mnemonic or a whole listing line chosen at run time. Operands are the typed
// isa.Arg values (isa.Reg, isa.Uni, isa.Imm, isa.Mod, ...) in the order the listing
// prints them; a refusal is a *isa.EncodeError wrapping isa.ErrUnknownMnemonic,
// isa.ErrOperandRange, isa.ErrBadOperand, isa.ErrOperandCount or
// isa.ErrUnsupportedModifier, and leaves the buffer unchanged.
//
// Only G13 (Apple M1) is described today; NewAssembler refuses the others.
package asm

//go:generate go run ../internal/gen --xml ../isa/g13/AGX2.xml --asm-out g13_gen.go

import (
	"errors"
	"fmt"

	"github.com/go-macos/metallib/isa"
	"github.com/go-macos/metallib/isa/g13"
)

// Gen names a GPU generation.
type Gen int

// The generations of the Apple GPU instruction set.
const (
	G13 Gen = 13 // Apple M1
	G15 Gen = 15 // Apple M3
)

func (g Gen) String() string { return fmt.Sprintf("g%d", int(g)) }

// ErrUnsupportedGeneration is returned by NewAssembler for a generation that
// has no instruction description.
var ErrUnsupportedGeneration = errors.New("asm: generation not supported")

// GenerationError is the typed form of ErrUnsupportedGeneration.
type GenerationError struct{ Gen Gen }

func (e *GenerationError) Error() string {
	return fmt.Sprintf("asm: generation %s not supported (only g13)", e.Gen)
}

// Unwrap lets errors.Is(err, ErrUnsupportedGeneration) match.
func (e *GenerationError) Unwrap() error { return ErrUnsupportedGeneration }

// Assembler appends encoded instructions to an internal buffer.
type Assembler struct {
	gen Gen
	enc *isa.Encoder
	buf []byte
}

// NewAssembler returns an assembler for gen. Only G13 is supported; any other
// generation is refused with a *GenerationError.
func NewAssembler(gen Gen) (*Assembler, error) {
	if gen != G13 {
		return nil, &GenerationError{Gen: gen}
	}
	return &Assembler{gen: gen, enc: g13.Encoder()}, nil
}

// Gen returns the generation the assembler was created for.
func (a *Assembler) Gen() Gen { return a.gen }

func (a *Assembler) emit(mnemonic string, ops []isa.Arg) error {
	out, err := a.enc.Encode(a.buf, mnemonic, ops...)
	if err != nil {
		return err
	}
	a.buf = out
	return nil
}

// Emit assembles the instruction printed as mnemonic with operands ops. It is
// what the generated per-mnemonic methods call.
func (a *Assembler) Emit(mnemonic string, ops ...isa.Arg) error {
	return a.emit(mnemonic, ops)
}

// Asm assembles one line of listing syntax ("imadd r0, r1, r2, r3").
func (a *Assembler) Asm(line string) error {
	var buf [isa.MaxArgs]isa.Arg
	m, args, err := isa.ParseLine(line, buf[:0])
	if err != nil {
		return err
	}
	return a.emit(m, args)
}

// Bytes returns the code assembled so far. It aliases the internal buffer and
// is valid until the next call that appends or resets.
func (a *Assembler) Bytes() []byte { return a.buf }

// Len returns the number of bytes assembled so far.
func (a *Assembler) Len() int { return len(a.buf) }

// Reset discards the assembled code and keeps the buffer's capacity.
func (a *Assembler) Reset() { a.buf = a.buf[:0] }
