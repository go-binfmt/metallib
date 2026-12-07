package g13

import (
	"encoding/hex"
	"testing"
)

// Explicit goldens for behaviour that cases.txt does not exercise. Each cites
// the Mesa line it reproduces (Mesa f490b6723c60713c0132f7bf9c08ff3cc39b46ae,
// src/asahi/isa/); expected text is what Mesa's printer yields for the fields.
func TestGoldenModifiers(t *testing.T) {
	for _, c := range []struct{ name, hex, want string }{
		// disasm-internal.h:84,94-95: "lu" (bit 22 of smp, AGX2.xml:202-215)
		// OR hint 3 prints "^". The two words differ only in that bit.
		{"lu-clear", "31910400c2620f411b008001",
			"smpf     r4_r5_r6_r7, du54, r1, r0h, r2, 0, 2d, xyzw, auto_lod, gather_g, a"},
		{"lu-set", "31914400c2620f411b008001",
			"smpf     r4_r5_r6_r7, du54, r1, r0h, ^r2, 0, 2d, xyzw, auto_lod, gather_g, a"},
		// disasm-internal.h:85: count = MAX2(d.count, 1), so an empty memory
		// mask still prints one register; gen-disasm.py:105 applies "?: 4"
		// to the count modifier only.
		{"mask-zero", "0501000d80c00200", "load     r0, du64, 0, i32, none, a"},
	} {
		code, err := hex.DecodeString(c.hex)
		if err != nil {
			t.Fatal(err)
		}
		r, err := Decode(code)
		if err != nil || r.Len != len(code) || r.Text != c.want {
			t.Errorf("%s: got %q len %d err %v, want %q", c.name, r.Text, r.Len, err, c.want)
		}
	}
}
