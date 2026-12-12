package g13

import (
	"encoding/hex"
	"errors"
	"testing"

	"github.com/go-macos/metallib/isa"
)

// FuzzAssemble feeds arbitrary text to the assembler: it must never panic,
// and whatever it accepts must decode back to text that assembles to the
// same bytes (the encoder emits the shortest form, so its output is a fixed
// point).
func FuzzAssemble(f *testing.F) {
	_, texts := loadCases(f)
	for _, s := range texts {
		f.Add(s)
	}
	f.Add("")
	f.Add("ldimm r0l, 4294967296")
	f.Add("ldimm r0l, -1, ")
	f.Add("imadd r0, r1.abs.neg.sx, r2, , r3")
	f.Fuzz(func(t *testing.T, line string) {
		b, err := Assemble(nil, line)
		if err != nil {
			if len(b) != 0 {
				t.Fatalf("refused %q but returned %x", line, b)
			}
			return
		}
		r, derr := Decode(b)
		if derr != nil || r.Len != len(b) {
			t.Fatalf("%q assembled to %x which decodes as %q/%d/%v", line, b, r.Text, r.Len, derr)
		}
		b2, err := Assemble(nil, r.Text)
		if err != nil || string(b2) != string(b) {
			t.Fatalf("%q -> %x -> %q -> %x/%v is not a fixed point", line, b, r.Text, b2, err)
		}
	})
}

// FuzzReassemble decodes arbitrary bytes and, when the decoding assembles,
// requires the re-decoded text to be identical.
func FuzzReassemble(f *testing.F) {
	hexes, _ := loadCases(f)
	for _, h := range hexes {
		c, _ := hex.DecodeString(h)
		f.Add(c)
	}
	f.Fuzz(func(t *testing.T, code []byte) {
		if len(code) == 0 {
			return
		}
		r, err := Decode(code)
		if err != nil || r.Len == 0 || len(r.Text) > isa.MaxTextBytes {
			return
		}
		b, err := Assemble(nil, r.Text)
		if err != nil {
			return // not every decoding is encodable; refusal is allowed
		}
		r2, derr := Decode(b)
		if derr != nil || r2.Text != r.Text {
			t.Fatalf("%x -> %q -> %x -> %q/%v", code[:r.Len], r.Text, b, r2.Text, derr)
		}
	})
}

func TestAssembleReportsSyntaxErrors(t *testing.T) {
	for _, line := range []string{"", "imadd r0,, r1"} {
		dst := []byte{1, 2}
		got, err := Assemble(dst, line)
		if !errors.Is(err, isa.ErrSyntax) {
			t.Errorf("Assemble(%q) error %v, want ErrSyntax", line, err)
		}
		if len(got) != 2 {
			t.Errorf("Assemble(%q) wrote %d bytes on a syntax error", line, len(got)-2)
		}
	}
}

func TestAssembleDoesNotAllocate(t *testing.T) {
	buf := make([]byte, 0, 64)
	Assemble(buf, "imadd r0, r1, r2, r3") // warm the tables and the pool
	n := testing.AllocsPerRun(100, func() {
		buf, _ = Assemble(buf[:0], "imadd r0, r1, r2, r3")
	})
	if n != 0 {
		t.Fatalf("Assemble allocates %v times per call", n)
	}
}

// Every golden line assembles without allocating, including those whose
// first candidate form (icsel before fcsel) is refused on the way.
func TestAssembleGoldenDoesNotAllocate(t *testing.T) {
	_, texts := loadCases(t)
	buf := make([]byte, 0, 64)
	for _, line := range texts {
		Assemble(buf[:0], line)
	}
	bad := 0
	for _, line := range texts {
		// Under -race, sync.Pool.Put drops one item in four at random and
		// the next Get allocates once. AllocsPerRun returns the floor of
		// the mean, so over 20 runs those drops round to 0 unless all 20
		// miss ((1/4)^20 per line); 5 runs failed ~45 % of -race runs. A
		// real allocation costs at least one per call and still reports 1.
		n := testing.AllocsPerRun(20, func() {
			buf, _ = Assemble(buf[:0], line)
		})
		if n != 0 {
			if bad++; bad <= 5 {
				t.Errorf("Assemble(%q) allocates %v times per call", line, n)
			}
		}
	}
	if bad > 0 {
		t.Errorf("%d of %d lines allocate", bad, len(texts))
	}
}

func BenchmarkAssemble(b *testing.B) {
	_, texts := loadCases(b)
	enc := Encoder()
	_ = enc
	buf := make([]byte, 0, 64)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		buf, _ = Assemble(buf[:0], texts[i%len(texts)])
	}
}
