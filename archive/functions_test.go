package archive

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// A symbol belongs to the section its n_sect names, not to every section whose
// address range happens to contain its value.
func TestFunctionsUseNSect(t *testing.T) {
	m := defaultMacho(CPUAppleGPU, 1)
	m.secs[1].addr = 0x4000 // __compute overlaps __text in address space
	m.syms = []fxSym{{"a", 0x4000}, {"b", 0x4001}, {"c", 0x4002}, {"d", 0x4003}}
	m.symSect = []uint8{1, 2, 3, 0} // c names a section that does not exist
	a, err := Parse(m.build())
	if err != nil {
		t.Fatal(err)
	}
	s := a.Slices[0]
	text, _ := s.Functions("__TEXT", "__text")
	comp, _ := s.Functions("__TEXT", "__compute")
	if len(text) != 2 || text[0].Name != "a" || text[1].Name != "d" {
		t.Errorf("__text functions = %+v", text)
	}
	if len(comp) != 1 || comp[0].Name != "b" {
		t.Errorf("__compute functions = %+v", comp)
	}
	// The same rule on a hand-built Slice, which has no index.
	h := &Slice{Sections: s.Sections, Symbols: s.Symbols}
	if f, _ := h.Functions("__TEXT", "__compute"); len(f) != 1 || f[0].Name != "b" {
		t.Errorf("hand-built __compute functions = %+v", f)
	}
}

// Appending to a function's Code must not run into the next function or into
// the caller's input.
func TestFunctionCodeCapacityIsCapped(t *testing.T) {
	input := defaultMacho(CPUAppleGPU, 1).build()
	a, err := Parse(input)
	if err != nil {
		t.Fatal(err)
	}
	fns, err := a.Slices[0].Functions("__TEXT", "__text")
	if err != nil || len(fns) != 2 {
		t.Fatalf("functions = %+v, %v", fns, err)
	}
	snapshot := append([]byte(nil), input...)
	for _, f := range fns {
		if cap(f.Code) != len(f.Code) {
			t.Errorf("%s: len %d cap %d", f.Name, len(f.Code), cap(f.Code))
		}
	}
	_ = append(fns[0].Code, 0xaa, 0xaa, 0xaa, 0xaa, 0xaa, 0xaa)
	if string(input) != string(snapshot) {
		t.Error("append to Code wrote into the input")
	}
	if fns[1].Code[0] != fixtureText()[0x20] {
		t.Error("append to Code overwrote the next function")
	}
}

// With many sections whose ranges overlap and many symbols, each symbol is
// returned once, and listing every section allocates in proportion to the
// functions returned, not to sections times symbols.
func TestFunctionsCostIsBoundedBySymbols(t *testing.T) {
	const nsec, nsym = 200, 20000
	m := fxMacho{cpu: CPUAppleGPU, sub: 1, ftype: FileGPUDylib}
	for i := 0; i < nsec; i++ {
		m.secs = append(m.secs, fxSection{"__TEXT", fmt.Sprintf("s%d", i), 0, make([]byte, 16)})
	}
	for i := 0; i < nsym; i++ {
		m.syms = append(m.syms, fxSym{"f", 0})
	}
	a, err := Parse(m.build())
	if err != nil {
		t.Fatal(err)
	}
	s := a.Slices[0]
	total := 0
	d := allocDuring(func() {
		for _, sec := range s.Sections {
			fns, err := s.Functions(sec.Segment, sec.Name)
			if err != nil {
				t.Error(err)
				return
			}
			total += len(fns)
		}
	})
	if total != nsym {
		t.Errorf("%d functions over %d sections, want %d (each symbol once)", total, nsec, nsym)
	}
	// One Function record per symbol (well under 128 bytes) plus the sort
	// scratch; a per-section rescan would be 200 times this.
	if d > nsym*256 {
		t.Errorf("listing every section allocated %d bytes", d)
	}
}

func TestFunctionsShortData(t *testing.T) {
	s := &Slice{Sections: []Section{{Segment: "S", Name: "n", Size: 100, Data: make([]byte, 10)}}}
	if _, err := s.Functions("S", "n"); !errors.Is(err, ErrFormat) || !strings.Contains(err.Error(), "10 bytes of data") {
		t.Fatalf("err = %v, want ErrFormat on short data", err)
	}
	// A zero-fill section has no file data at all, and says so.
	z := &Slice{Sections: []Section{{Segment: "S", Name: "z", Size: 100}}}
	if _, err := z.Functions("S", "z"); !errors.Is(err, ErrFormat) || !strings.Contains(err.Error(), "no file data") {
		t.Fatalf("err = %v, want ErrFormat on no file data", err)
	}
}

func TestDuplicateSectionNames(t *testing.T) {
	two := func(seg1, name1, seg2, name2 string) []byte {
		m := fxMacho{cpu: CPUAppleGPU, sub: 1, ftype: FileGPUDylib, syms: []fxSym{{"s", 0}},
			secs: []fxSection{{seg1, name1, 0, make([]byte, 16)}, {seg2, name2, 0, make([]byte, 16)}}}
		return m.build()
	}
	_, err := parseNoPanic(t, two("__TEXT", "a", "__TEXT", "a"), Limits{})
	if !errors.Is(err, ErrFormat) || !strings.Contains(err.Error(), "duplicate section __TEXT,a") {
		t.Fatalf("same segment and name: err = %v", err)
	}
	// Only the pair is a key: the same name in another segment, or another
	// name in the same segment, is fine.
	for _, d := range [][4]string{{"__TEXT", "a", "__DATA", "a"}, {"__TEXT", "a", "__TEXT", "b"}} {
		if _, err := parseNoPanic(t, two(d[0], d[1], d[2], d[3]), Limits{}); err != nil {
			t.Errorf("%v: %v", d, err)
		}
	}
	// The same image in two fat slices is two slices, not duplicate sections.
	if _, err := parseNoPanic(t, aliasedFat(two("__TEXT", "a", "__TEXT", "b"), 2), Limits{}); err != nil {
		t.Errorf("aliased slices: %v", err)
	}
}

// Sections and Symbols are exported and writable: Functions reads them as they
// are now, so filtering, clearing or prepending after Parse neither panics nor
// returns stale results.
func TestFunctionsAfterCallerEdits(t *testing.T) {
	m := fxMacho{cpu: CPUAppleGPU, sub: 1, ftype: FileGPUDylib,
		syms: []fxSym{{"a", 0}, {"b", 8}},
		secs: []fxSection{{"__TEXT", "__text", 0, make([]byte, 16)}}}
	img := m.build()
	parse := func() *Slice {
		a, err := Parse(img)
		if err != nil {
			t.Fatal(err)
		}
		return a.Slices[0]
	}
	names := func(s *Slice) string {
		f, err := s.Functions("__TEXT", "__text")
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, x := range f {
			out = append(out, x.Name)
		}
		return strings.Join(out, ",")
	}
	if got := names(parse()); got != "a,b" {
		t.Fatalf("as parsed: %q", got)
	}
	s := parse()
	s.Symbols = s.Symbols[1:]
	if got := names(s); got != "b" {
		t.Errorf("filtered: %q", got)
	}
	s = parse()
	s.Symbols = nil
	if got := names(s); got != "" {
		t.Errorf("cleared: %q", got)
	}
	s = parse()
	s.Symbols[0], s.Symbols[1] = s.Symbols[1], s.Symbols[0]
	if got := names(s); got != "a,b" {
		t.Errorf("reordered: %q", got)
	}
	// A section prepended shifts n_sect: the symbols then name the new first
	// section, which is not __text, so nothing is listed rather than panicking.
	s = parse()
	s.Sections = append([]Section{{Segment: "__X", Name: "__y"}}, s.Sections...)
	if got := names(s); got != "" {
		t.Errorf("prepended section: %q", got)
	}
}

func TestSliceErrKeepsNonErrors(t *testing.T) {
	plain := errors.New("plain")
	if got := sliceErr(3, plain); got != plain {
		t.Errorf("got %v", got)
	}
	got := sliceErr(3, fail(ErrBounds, "x"))
	var e *Error
	if !errors.As(got, &e) || e.Kind != ErrBounds || e.Detail != "slice 3: x" {
		t.Errorf("got %v", got)
	}
}

// MaxSections is archive-wide: aliased slices share it.
func TestAliasedSlicesShareTheSectionCap(t *testing.T) {
	m := fxMacho{cpu: CPUAppleGPU, sub: 1, ftype: FileGPUDylib, syms: []fxSym{{"s", 0}}}
	for i := 0; i < 20; i++ {
		m.secs = append(m.secs, fxSection{"__TEXT", fmt.Sprintf("s%d", i), 0, make([]byte, 16)})
	}
	img := m.build()
	if _, err := parseNoPanic(t, aliasedFat(img, 2), Limits{MaxSections: 40}); err != nil {
		t.Fatalf("2 x 20 sections within 40: %v", err)
	}
	if _, err := parseNoPanic(t, aliasedFat(img, 3), Limits{MaxSections: 40}); !errors.Is(err, ErrLimit) {
		t.Fatalf("3 x 20 sections over 40: err = %v, want ErrLimit", err)
	}
}
