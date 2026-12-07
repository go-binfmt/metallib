package archive

import (
	"testing"
	"unsafe"
)

// The symbol charge is the size of the Go record and nothing else: the
// per-section index it once paid for no longer exists.
func TestSymbolRecordChargeIsTheRecordSize(t *testing.T) {
	if want := uint64(unsafe.Sizeof(Symbol{})); symbolRecSize != want {
		t.Fatalf("symbolRecSize = %d, want %d", symbolRecSize, want)
	}
}

// n_sect is one byte, so the 256th section and beyond own no symbol: Functions
// answers an empty list without error (pins the behaviour; no early return,
// see the PR: it was not observable by any test, so mutsweep refuses it).
func TestFunctionsOfSectionPast255(t *testing.T) {
	s := &Slice{Sections: make([]Section, 256)}
	for i := range s.Sections {
		s.Sections[i] = Section{Segment: "__TEXT", Name: "s", Size: 4, Data: make([]byte, 4)}
	}
	s.Sections[255].Name = "last"
	s.Symbols = []Symbol{{Name: "a", Type: 0x0e, Sect: 255, Value: 0}}
	f, err := s.Functions("__TEXT", "last")
	if err != nil || f == nil || len(f) != 0 {
		t.Fatalf("Functions = %v, %v; want empty non-nil, nil", f, err)
	}
	// Section 255 (index 254) still sees its symbol.
	s.Sections[254].Name = "n254"
	if f, err := s.Functions("__TEXT", "n254"); err != nil || len(f) != 1 {
		t.Fatalf("index 254: %v, %v", f, err)
	}
}
