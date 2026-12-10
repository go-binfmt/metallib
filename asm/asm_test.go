package asm

import (
	"bytes"
	"errors"
	"reflect"
	"testing"

	"github.com/go-macos/metallib/isa"
	"github.com/go-macos/metallib/isa/g13"
)

func TestNewAssemblerRefusesG15(t *testing.T) {
	for _, g := range []Gen{G15, 0, 14, -1} {
		a, err := NewAssembler(g)
		if a != nil || !errors.Is(err, ErrUnsupportedGeneration) {
			t.Errorf("NewAssembler(%v) = %v, %v; want nil and ErrUnsupportedGeneration", g, a, err)
		}
		var ge *GenerationError
		if !errors.As(err, &ge) || ge.Gen != g || ge.Error() == "" {
			t.Errorf("NewAssembler(%v): error %v is not a *GenerationError for it", g, err)
		}
	}
	a, err := NewAssembler(G13)
	if err != nil || a.Gen() != G13 {
		t.Fatalf("NewAssembler(G13) = %v, %v", a, err)
	}
	if G13.String() != "g13" {
		t.Errorf("G13.String() = %q", G13.String())
	}
}

// The typed methods, Emit and Asm assemble the same bytes.
func TestTypedMethodsAgreeWithAsm(t *testing.T) {
	a, _ := NewAssembler(G13)
	b, _ := NewAssembler(G13)
	c, _ := NewAssembler(G13)
	if err := a.Ldimm(isa.RegLo(0), isa.Imm(1234)); err != nil {
		t.Fatal(err)
	}
	if err := a.Imadd(isa.Reg(1), isa.Reg(2).Sx(), isa.Uni(69).Sx(), isa.Reg(2).Sx()); err != nil {
		t.Fatal(err)
	}
	if err := a.StackAdjust(isa.Imm(56)); err != nil {
		t.Fatal(err)
	}
	for _, l := range []string{"ldimm r0l, 1234", "imadd r1, r2.sx, u69.sx, r2.sx", "stack_adjust 56"} {
		if err := b.Asm(l); err != nil {
			t.Fatal(err)
		}
	}
	_ = c.Emit("ldimm", isa.RegLo(0), isa.Imm(1234))
	_ = c.Emit("imadd", isa.Reg(1), isa.Reg(2).Sx(), isa.Uni(69).Sx(), isa.Reg(2).Sx())
	_ = c.Emit("stack_adjust", isa.Imm(56))
	if !bytes.Equal(a.Bytes(), b.Bytes()) || !bytes.Equal(a.Bytes(), c.Bytes()) {
		t.Fatalf("typed %x, Asm %x, Emit %x", a.Bytes(), b.Bytes(), c.Bytes())
	}
	if a.Len() != len(a.Bytes()) || a.Len() == 0 {
		t.Fatalf("Len %d, Bytes %x", a.Len(), a.Bytes())
	}
	a.Reset()
	if a.Len() != 0 {
		t.Fatalf("Reset left %d bytes", a.Len())
	}
}

// Every generated method is wired to its own mnemonic: called with no operand
// it may refuse, but never as an unknown mnemonic.
func TestEveryMethodIsWired(t *testing.T) {
	a, _ := NewAssembler(G13)
	v := reflect.ValueOf(a)
	n := 0
	for i := 0; i < v.NumMethod(); i++ {
		m := v.Type().Method(i)
		switch m.Name {
		case "Asm", "Emit", "Bytes", "Len", "Reset", "Gen":
			continue
		}
		out := v.Method(i).Call([]reflect.Value{})
		err, _ := out[0].Interface().(error)
		if errors.Is(err, isa.ErrUnknownMnemonic) {
			t.Errorf("%s: %v", m.Name, err)
		}
		n++
	}
	if n < 100 {
		t.Errorf("only %d mnemonic methods", n)
	}
	// The mnemonics of the description and the methods are the same set.
	seen := map[string]bool{}
	for _, in := range g13.Decoder().ISA().Instrs {
		seen[in.Display] = true
	}
	if len(seen) != n {
		t.Errorf("%d distinct mnemonics, %d methods", len(seen), n)
	}
}

// A refused instruction leaves the buffer as it was.
func TestRefusalLeavesBuffer(t *testing.T) {
	a, _ := NewAssembler(G13)
	if err := a.Asm("stack_adjust 56"); err != nil {
		t.Fatal(err)
	}
	before := append([]byte(nil), a.Bytes()...)
	for _, bad := range []func() error{
		func() error { return a.Ldimm(isa.RegLo(0), isa.Imm(1<<40)) },
		func() error { return a.Emit("frobnicate") },
		func() error { return a.Asm("ldimm r0l") },
		func() error { return a.Asm("ldimm r0l,, 1") },
	} {
		if bad() == nil {
			t.Error("a bad instruction was accepted")
		}
	}
	if !bytes.Equal(a.Bytes(), before) {
		t.Fatalf("buffer changed: %x -> %x", before, a.Bytes())
	}
	if err := a.Ldimm(isa.RegLo(0), isa.Imm(1<<40)); !errors.Is(err, isa.ErrOperandRange) {
		t.Errorf("err = %v, want ErrOperandRange", err)
	}
}

func TestAsmReportsSyntaxErrors(t *testing.T) {
	a, _ := NewAssembler(G13)
	if err := a.Asm("ldimm r0l, %%%"); !errors.Is(err, isa.ErrSyntax) {
		t.Fatalf("got %v, want ErrSyntax", err)
	}
	if a.Len() != 0 {
		t.Fatalf("a refused line wrote %d bytes", a.Len())
	}
}
