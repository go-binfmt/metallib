package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-macos/metallib/isa"
)

const asmGenPath = "../../asm/g13_gen.go"

// The committed assembler methods must be exactly what the generator emits.
func TestAsmRegenerationMatchesCommitted(t *testing.T) {
	f, err := os.Open(xmlPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	a, err := Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	got, err := EmitAsm(a, "AGX2.xml")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(asmGenPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("asm/g13_gen.go is stale: run go generate ./asm")
	}
}

func TestMethodName(t *testing.T) {
	for in, want := range map[string]string{
		"imadd":           "Imadd",
		"stack_adjust":    "StackAdjust",
		"image_barrier_1": "ImageBarrier1",
		"u8_to_f":         "U8ToF",
	} {
		got, err := methodName(in)
		if err != nil || got != want {
			t.Errorf("methodName(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "a__b", "_a", "a_", "1a", "a.b", "a b", "é"} {
		if got, err := methodName(bad); err == nil {
			t.Errorf("methodName(%q) = %q, want a refusal", bad, got)
		}
	}
}

func TestEmitAsmRefusals(t *testing.T) {
	dup := &isa.ISA{Instrs: []isa.Instruction{{Name: "a", Display: "foo_bar"}, {Name: "b", Display: "fooBar"}}}
	// fooBar and foo_bar both camel to FooBar.
	if _, err := EmitAsm(dup, "x"); err == nil {
		t.Error("two mnemonics with the same method name accepted")
	}
	bad := &isa.ISA{Instrs: []isa.Instruction{{Name: "a", Display: "no way"}}}
	if _, err := EmitAsm(bad, "x"); err == nil {
		t.Error("a mnemonic that is not an identifier accepted")
	}
	same := &isa.ISA{Instrs: []isa.Instruction{{Name: "a", Display: "load"}, {Name: "b", Display: "load"}}}
	src, err := EmitAsm(same, "x")
	if err != nil || strings.Count(string(src), "func (a *Assembler) Load(") != 1 {
		t.Errorf("two instructions of one mnemonic: err %v, source\n%s", err, src)
	}
}

// Each refusal must be reported as itself, not as a later failure it causes.
func TestEmitAsmRefusalMessages(t *testing.T) {
	bad := &isa.ISA{Instrs: []isa.Instruction{{Name: "a", Display: "no way"}}}
	if _, err := EmitAsm(bad, "x"); err == nil || !strings.Contains(err.Error(), "not an identifier") {
		t.Errorf("bad mnemonic: %v", err)
	}
	// A newline in a name breaks the comment out of its line: the source no
	// longer formats, and that must be reported.
	nl := &isa.ISA{Instrs: []isa.Instruction{{Name: "a\nb", Display: "load"}}}
	if _, err := EmitAsm(nl, "x"); err == nil || !strings.Contains(err.Error(), "formatting output") {
		t.Errorf("unformattable source: %v", err)
	}
}

func TestCommandWriteAndEmitErrors(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) error {
		c := RootCmd()
		c.SetArgs(args)
		c.SetOut(&bytes.Buffer{})
		c.SetErr(&bytes.Buffer{})
		return c.Execute()
	}
	missing := filepath.Join(dir, "none", "o.go")
	if err := run("--xml", xmlPath, "--pkg", "p", "-o", missing); err == nil {
		t.Error("an unwritable -o accepted")
	}
	if err := run("--xml", xmlPath, "-o", filepath.Join(dir, "o.go")); err == nil || !strings.Contains(err.Error(), "--pkg") {
		t.Errorf("-o without --pkg: %v", err)
	}
	badXML := filepath.Join(dir, "bad.xml")
	if err := os.WriteFile(badXML, []byte(`<isa><ins name="a" display="no way" length="2"/></isa>`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := run("--xml", badXML, "--asm-out", filepath.Join(dir, "a.go")); err == nil || !strings.Contains(err.Error(), "not an identifier") {
		t.Errorf("unusable mnemonic: %v", err)
	}
}

func TestCommandFlags(t *testing.T) {
	dir := t.TempDir()
	for name, args := range map[string][]string{
		"nothing":       {"--xml", xmlPath},
		"output no pkg": {"--xml", xmlPath, "-o", filepath.Join(dir, "o.go")},
	} {
		c := RootCmd()
		c.SetArgs(args)
		c.SetOut(&bytes.Buffer{})
		c.SetErr(&bytes.Buffer{})
		if c.Execute() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	out := filepath.Join(dir, "a.go")
	c := RootCmd()
	c.SetArgs([]string{"--xml", xmlPath, "--asm-out", out})
	c.SetOut(&bytes.Buffer{})
	c.SetErr(&bytes.Buffer{})
	if err := c.Execute(); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(out)
	want, _ := os.ReadFile(asmGenPath)
	if !bytes.Equal(got, want) {
		t.Fatal("--asm-out differs from the committed methods")
	}
}
