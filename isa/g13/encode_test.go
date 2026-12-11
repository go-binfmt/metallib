package g13

import (
	"bytes"
	"encoding/hex"
	"testing"
)

// aliasCases are the Mesa encodings whose bytes differ from ours although both
// decode to the same text and length: the description lists two bit patterns for
// one printed form. Here the memindex 4095 is encodable both as a signed and as
// an unsigned value (bit 25), and the two words differ only in that bit.
var aliasCases = map[string]bool{
	"0541f00f0fc8f20f": true,
}

// decode(encode(text)) == text on every Mesa case; encode(decode(b)) == b for
// every canonical case. The others are the long (LengthBit) spellings of an
// instruction that also has a short one, which the encoder never emits, and the
// listed aliases.
func TestEncodeMesaCases(t *testing.T) {
	hexes, want := loadCases(t)
	same, long, alias := 0, 0, 0
	for i, h := range hexes {
		code, _ := hex.DecodeString(h)
		out, err := Assemble(nil, want[i])
		if err != nil {
			t.Errorf("%s: %q: %v", h, want[i], err)
			continue
		}
		r, derr := Decode(out)
		if derr != nil || r.Len != len(out) || r.Text != want[i] {
			t.Errorf("%q: decode(encode) = %q len %d err %v", want[i], r.Text, r.Len, derr)
			continue
		}
		// Re-encoding our own output is a fixed point.
		again, err := Assemble(nil, r.Text)
		if err != nil || !bytes.Equal(again, out) {
			t.Errorf("%q: encode not stable: %x then %x (%v)", want[i], out, again, err)
		}
		orig, oerr := Decode(code)
		if oerr != nil {
			t.Errorf("%s: decode: %v", h, oerr)
			continue
		}
		switch {
		case orig.Len <= len(code) && bytes.Equal(out, code[:orig.Len]):
			same++
		case aliasCases[h]:
			alias++
		case orig.Len > len(out):
			long++ // Mesa used the long form, we use the short one
		default:
			t.Errorf("%s: unexplained difference: encode = %x for %q", h, out, want[i])
		}
	}
	t.Logf("%d cases: %d identical bytes, %d long-form, %d alias", len(hexes), same, long, alias)
	if same+long+alias != len(hexes) {
		t.Errorf("accounted for %d of %d cases", same+long+alias, len(hexes))
	}
}
