package g13

import (
	"bytes"
	"encoding/hex"
	"testing"

	"github.com/go-macos/metallib/isa"
)

// The solver must not accept a field value whose word decodes as another
// instruction: bit 25 of the memindex picks sign- or zero-extension, and the
// sign-extended word is the earlier uniform_store alias.
func TestAssembleUniformStoreUnk(t *testing.T) {
	want, _ := hex.DecodeString("c504003f09803000")
	got, err := Assemble(nil, "uniform_store_unk r0h_r1l, 144, i16, xy, a")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("got %x, want %x", got, want)
	}
}

func TestAssembleTabAfterMnemonic(t *testing.T) {
	want, err := Assemble(nil, "imadd r0, r1, r2, r3")
	if err != nil {
		t.Fatal(err)
	}
	got, err := Assemble(nil, "imadd\tr0, r1, r2, r3")
	if err != nil || !bytes.Equal(got, want) {
		t.Errorf("got %x, %v; want %x", got, err, want)
	}
}

func TestArgStringNeverPanics(t *testing.T) {
	for _, a := range []isa.Arg{{}, {Kind: "zz"}, {Kind: "r"}} {
		_ = a.String()
	}
}

func TestParseArgInt64Edge(t *testing.T) {
	a, err := isa.ParseArg("-9223372036854775808")
	if err != nil || a.Kind != isa.KindNum {
		t.Errorf("min int64: %v, %v", a, err)
	}
	a, err = isa.ParseArg("9223372036854775808")
	if err != nil || a.Kind != isa.KindBig {
		t.Errorf("min int64 - 1: %v, %v", a, err)
	}
}

func TestRegsCountClamp(t *testing.T) {
	if a := isa.Regs(0, 256); a.Count == 0 {
		t.Errorf("Regs(0,256) wrapped to %+v", a)
	}
}
