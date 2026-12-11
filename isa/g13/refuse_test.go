package g13

import (
	"errors"
	"testing"

	"github.com/go-macos/metallib/isa"
)

func TestAssembleRefusals(t *testing.T) {
	for _, tc := range []struct {
		line string
		want error
	}{
		{"frobnicate r0", isa.ErrUnknownMnemonic},
		{"ldimm r0l, 4294967296", isa.ErrOperandRange},
		{"ldimm r0l, -4294967296", isa.ErrOperandRange},
		{"ldimm r0l, 99999999999999999999", isa.ErrOperandRange},
		{"ldimm r0l, -99999999999999999999", isa.ErrOperandRange},
		{"ldimm cf0, 0", isa.ErrBadOperand},
		{"ldimm 5, 0", isa.ErrOperandRange},
		{"ldimm r0l", isa.ErrOperandCount},
		{"ldimm", isa.ErrOperandCount},
		{"ldimm r0l, 0, 0", isa.ErrOperandCount},
		{"ldimm r0l, 0, nosuchmod", isa.ErrUnsupportedModifier},
	} {
		out, err := Assemble(nil, tc.line)
		if !errors.Is(err, tc.want) {
			t.Errorf("%q: err = %v, want %v", tc.line, err, tc.want)
		}
		if len(out) != 0 {
			t.Errorf("%q: refusal returned %x", tc.line, out)
		}
		var ee *isa.EncodeError
		if err != nil && !errors.As(err, &ee) {
			t.Errorf("%q: %T is not an *EncodeError", tc.line, err)
		}
	}
}

// A line that is not syntax is refused before any encoding is tried.
func TestAssembleSyntaxRefusal(t *testing.T) {
	for _, line := range []string{"", "   ", "imadd r0, r1,, r2", "imadd r0 r1"} {
		if out, err := Assemble(nil, line); err == nil || len(out) != 0 {
			t.Errorf("%q: got %x err %v, want a refusal", line, out, err)
		}
	}
}
