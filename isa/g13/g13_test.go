package g13

import (
	"bufio"
	"encoding/hex"
	"os"
	"strings"
	"testing"

	"github.com/go-binfmt/metallib/isa"
)

// cases are Mesa's golden disassembly cases (src/asahi/isa/test/cases.txt):
// "<hex bytes>  <text>", the text compared for exact equality.
func loadCases(t testing.TB) (hexes []string, want []string) {
	t.Helper()
	f, err := os.Open("testdata/cases.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r\n")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		h, text, ok := strings.Cut(line, " ")
		if !ok {
			t.Fatalf("bad case line %q", line)
		}
		hexes = append(hexes, h)
		want = append(want, strings.TrimSpace(text))
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return
}

func TestMesaCases(t *testing.T) {
	hexes, want := loadCases(t)
	if len(hexes) != 555 {
		t.Fatalf("expected 555 cases, found %d", len(hexes))
	}
	failed := 0
	for i, h := range hexes {
		code, err := hex.DecodeString(h)
		if err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		r, err := Decode(code)
		if err != nil || r.Len != len(code) || r.Text != want[i] {
			failed++
			if failed <= 20 {
				t.Errorf("%s\n got  %q len %d err %v\n want %q len %d", h, r.Text, r.Len, err, want[i], len(code))
			}
		}
	}
	if failed > 0 {
		t.Errorf("%d of %d cases failed", failed, len(hexes))
	}
}

func BenchmarkDecode(b *testing.B) {
	hexes, _ := loadCases(b)
	var codes [][]byte
	for _, h := range hexes {
		c, _ := hex.DecodeString(h)
		codes = append(codes, c)
	}
	d := Decoder()
	buf := make([]byte, 0, 1024)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		buf, _, _ = d.AppendDecode(buf[:0], codes[i%len(codes)])
	}
}

func FuzzDecode(f *testing.F) {
	hexes, _ := loadCases(f)
	for _, h := range hexes {
		c, _ := hex.DecodeString(h)
		f.Add(c)
	}
	f.Fuzz(func(t *testing.T, code []byte) {
		r, err := Decode(code)
		if len(code) == 0 {
			if r.Len != 0 {
				t.Fatalf("empty input consumed %d", r.Len)
			}
			return
		}
		if r.Len < 1 || r.Len > len(code) || r.Len > isa.MaxInstrBytes {
			t.Fatalf("Len %d outside [1,%d]", r.Len, min(len(code), isa.MaxInstrBytes))
		}
		if len(r.Text) > isa.MaxTextBytes {
			t.Fatalf("text of %d bytes exceeds MaxTextBytes", len(r.Text))
		}
		out, n, aerr := Decoder().AppendDecode([]byte("x"), code)
		if string(out) != "x"+r.Text || n != r.Len || (err == nil) != (aerr == nil) {
			t.Fatalf("Decode and AppendDecode disagree: %q/%d/%v vs %q/%d/%v", r.Text, r.Len, err, out, n, aerr)
		}
	})
}
