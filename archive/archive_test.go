package archive

import (
	"bytes"
	"encoding/binary"
	"errors"
	"strings"
	"testing"
)

func TestParseFatBothByteOrders(t *testing.T) {
	for _, le := range []bool{true, false} {
		img := defaultMacho(CPUAppleGPU, 0x0102_0005).build()
		junk := []byte("not a mach-o, not parsed")
		data := fxFat(le, fxArch{CPUAppleGPU, 0x0102_0005, img}, fxArch{0x7, 3, junk})
		a, err := Parse(data)
		if err != nil {
			t.Fatalf("le=%v: %v", le, err)
		}
		if !a.Fat || len(a.Slices) != 2 {
			t.Fatalf("le=%v: fat=%v slices=%d", le, a.Fat, len(a.Slices))
		}
		s := a.Slices[0]
		if !s.IsGPU() || !s.IsDylib() || s.CPUType != CPUAppleGPU || s.CPUSubtype != 0x0102_0005 || s.ArchCPUSubtype != 0x0102_0005 {
			t.Errorf("le=%v: slice 0 = %+v", le, s)
		}
		if s.Size != uint64(len(img)) || !bytes.Equal(data[s.Offset:s.Offset+s.Size], img) {
			t.Errorf("le=%v: slice range wrong", le)
		}
		if o := a.Slices[1]; o.IsGPU() || o.Parsed || o.ArchCPUType != 7 || o.ArchCPUSubtype != 3 {
			t.Errorf("le=%v: non-GPU slice = %+v", le, o)
		}
	}
}

func TestParseThinAndCPUTypes(t *testing.T) {
	for _, cpu := range []uint32{CPUAppleGPU, CPUAMDGPU, CPUIntelGPU, CPUAIR64} {
		a, err := Parse(defaultMacho(cpu, 9).build())
		if err != nil {
			t.Fatalf("cpu %#x: %v", cpu, err)
		}
		if a.Fat || len(a.Slices) != 1 || a.Slices[0].CPUType != cpu || a.Slices[0].CPUSubtype != 9 {
			t.Errorf("cpu %#x: %+v", cpu, a.Slices[0])
		}
	}
	if _, err := Parse(defaultMacho(0x0100_000c, 0).build()); !errors.Is(err, ErrNotGPU) {
		t.Errorf("CPU thin file: %v, want ErrNotGPU", err)
	}
}

func TestSectionsSymbolsFunctions(t *testing.T) {
	a, err := Parse(defaultMacho(CPUAppleGPU, 1).build())
	if err != nil {
		t.Fatal(err)
	}
	s := a.Slices[0]
	text, ok := s.Section("__TEXT", "__text")
	if !ok || text.Addr != 0x4000 || text.Size != 0x40 || !bytes.Equal(text.Data, fixtureText()) {
		t.Fatalf("__text = %+v", text)
	}
	if c, ok := s.Section("__TEXT", "__compute"); !ok || !bytes.Equal(c.Data, []byte{1, 2, 3, 4}) {
		t.Errorf("__compute = %+v", c)
	}
	if _, ok := s.Section("__TEXT", "__vertex"); ok {
		t.Error("phantom __vertex")
	}
	if len(s.Symbols) != 2 || s.Symbols[1].Name != "_agc.main" || s.Symbols[1].Value != 0x4020 {
		t.Fatalf("symbols = %+v", s.Symbols)
	}
	fns, err := s.Functions("__TEXT", "__text")
	if err != nil {
		t.Fatal(err)
	}
	if len(fns) != 2 {
		t.Fatalf("functions = %+v", fns)
	}
	want := []struct {
		name string
		off  uint64
		code []byte
	}{
		{"_agc.main.constant_program", 0, fixtureText()[:0x1c]},
		{"_agc.main", 0x20, fixtureText()[0x20:0x3a]},
	}
	for i, w := range want {
		f := fns[i]
		if f.Name != w.name || f.Offset != w.off || f.Addr != 0x4000+w.off || !bytes.Equal(f.Code, w.code) {
			t.Errorf("function %d = %+v, want %+v", i, f, w)
		}
	}
	if _, err := functionsNoPanic(t, s, "__TEXT", "__vertex"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing section: %v", err)
	}
}

func TestFunctionsAliasesAndIgnoredSymbols(t *testing.T) {
	m := defaultMacho(CPUAppleGPU, 1)
	m.syms = []fxSym{{"b", 0x4020}, {"a", 0x4020}, {"first", 0x4000}, {"outside", 0x9000}}
	a, err := Parse(m.build())
	if err != nil {
		t.Fatal(err)
	}
	s := a.Slices[0]
	s.Symbols[0].Type = 0x0e | 0x20 // stab: ignored
	fns, _ := s.Functions("__TEXT", "__text")
	if len(fns) != 2 || fns[0].Name != "first" || fns[1].Name != "a" {
		t.Fatalf("functions = %+v", fns)
	}
	if len(fns[0].Code) != 0x1c || len(fns[1].Code) != 0x1a {
		t.Errorf("code lengths %d %d", len(fns[0].Code), len(fns[1].Code))
	}
	s.Symbols[0].Type = 0x0f
	fns, _ = s.Functions("__TEXT", "__text")
	if len(fns) != 3 || fns[1].Name != "b" || fns[2].Name != "a" || &fns[1].Code[0] != &fns[2].Code[0] {
		t.Fatalf("aliases = %+v", fns)
	}
}

func TestTrimOnlyAlignedPairs(t *testing.T) {
	s := &Slice{
		Sections: []Section{{Segment: "S", Name: "n", Size: 5, Data: []byte{1, 8, 0, 8, 0}}},
		Symbols:  []Symbol{{Name: "x", Type: 0x0f}},
	}
	fns, _ := s.Functions("S", "n")
	if len(fns[0].Code) != 5 { // odd length: the pair is not aligned to the symbol
		t.Errorf("code = %v", fns[0].Code)
	}
}

func TestZeroFillSection(t *testing.T) {
	img := defaultMacho(CPUAppleGPU, 1).build()
	putLE32(img, offSect(1)+64, 1) // S_ZEROFILL
	putLE32(img, offSect(1)+48, 0xffff_ff00)
	a, err := Parse(img)
	if err != nil {
		t.Fatal(err)
	}
	if c, _ := a.Slices[0].Section("__TEXT", "__compute"); c.Data != nil {
		t.Error("zero-fill section has data")
	}
	func() {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("Functions panicked: %v", r)
			}
		}()
		if _, err := a.Slices[0].Functions("__TEXT", "__compute"); !errors.Is(err, ErrFormat) {
			t.Fatalf("Functions on zero-fill: err = %v, want ErrFormat", err)
		}
	}()
}

func TestFunctionsMissingSection(t *testing.T) {
	a, err := parseNoPanic(t, defaultMacho(CPUAppleGPU, 1).build(), Limits{})
	if err != nil {
		t.Fatal(err)
	}
	func() {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("Functions panicked: %v", r)
			}
		}()
		if _, err := a.Slices[0].Functions("__TEXT", "__nope"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("err = %v, want ErrNotFound", err)
		}
	}()
}

func TestCmdsizeLoopDetail(t *testing.T) {
	// cmdsize 4 is both "would loop" and (downstream) a format error: the
	// detail tells the two guards apart.
	img := defaultMacho(CPUAppleGPU, 1).build()
	putLE32(img, offSegCmdsize, 4)
	_, err := parseNoPanic(t, img, Limits{})
	var e *Error
	if !errors.As(err, &e) || e.Kind != ErrFormat || !strings.Contains(e.Detail, "would loop") {
		t.Fatalf("err = %v, want ErrFormat 'would loop'", err)
	}
}

func TestMissingLoadCommand(t *testing.T) {
	// ncmds one more than present, yet ncmds*8 <= sizeofcmds.
	img := defaultMacho(CPUAppleGPU, 1).build()
	putLE32(img, offNcmds, 3)
	_, err := parseNoPanic(t, img, Limits{})
	var e *Error
	if !errors.As(err, &e) || e.Kind != ErrBounds || !strings.Contains(e.Detail, "header past sizeofcmds") {
		t.Fatalf("err = %v, want ErrBounds 'header past sizeofcmds'", err)
	}
}

// refusal cases: one per bound.
func TestRefusals(t *testing.T) {
	good := func() []byte { return defaultMacho(CPUAppleGPU, 1).build() }
	fat := func() []byte { return fxFat(true, fxArch{CPUAppleGPU, 1, good()}) }
	symtab := offSymtabCmd(2)
	symoff := func(b []byte) int { return int(binary.LittleEndian.Uint32(b[symtab+8:])) }
	patch := func(f func(b []byte)) func() []byte {
		return func() []byte { b := good(); f(b); return b }
	}
	patchFat := func(f func(b []byte)) func() []byte {
		return func() []byte { b := fat(); f(b); return b }
	}
	cases := []struct {
		name string
		data func() []byte
		lim  Limits
		want error
	}{
		{"empty", func() []byte { return nil }, Limits{}, ErrTruncated},
		{"bad magic", func() []byte { return []byte("\x01\x02\x03\x04\x05\x06\x07\x08") }, Limits{}, ErrMagic},
		{"swapped thin magic", func() []byte { b := good(); binary.LittleEndian.PutUint32(b, machCigam64); return b }, Limits{}, ErrUnsupported},
		{"fat header truncated", func() []byte { return []byte{0xbe, 0xba, 0xfe, 0xcb, 0, 0} }, Limits{}, ErrTruncated},
		{"slice count huge", patchFat(func(b []byte) { putLE32(b, 4, 0xffff_ffff) }), Limits{}, ErrLimit},
		{"slice count over file", patchFat(func(b []byte) { putLE32(b, 4, 60) }), Limits{}, ErrTruncated},
		{"slice offset past end", patchFat(func(b []byte) { putLE32(b, 8+8, uint32(len(b))+1) }), Limits{}, ErrBounds},
		{"slice size past end", patchFat(func(b []byte) { putLE32(b, 8+12, uint32(len(b))) }), Limits{}, ErrBounds},
		{"slice offset+size wraps 32 bits", patchFat(func(b []byte) { putLE32(b, 8+8, 0xffff_fff0); putLE32(b, 8+12, 0x20) }), Limits{}, ErrBounds},
		{"slice smaller than header", patchFat(func(b []byte) { putLE32(b, 8+12, 16) }), Limits{}, ErrTruncated},
		{"slice not a mach-o", patchFat(func(b []byte) { b[int(binary.LittleEndian.Uint32(b[16:]))] = 0 }), Limits{}, ErrMagic},
		{"fat slice is big-endian mach-o", patchFat(func(b []byte) { putLE32(b, int(binary.LittleEndian.Uint32(b[16:])), machCigam64) }), Limits{}, ErrUnsupported},
		{"ncmds over limit", patch(func(b []byte) { putLE32(b, offNcmds, 5000) }), Limits{}, ErrLimit},
		{"ncmds over sizeofcmds", patch(func(b []byte) { putLE32(b, offNcmds, 1000) }), Limits{}, ErrFormat},
		{"sizeofcmds over limit", patch(func(b []byte) { putLE32(b, offSizeofcmds, 1<<21) }), Limits{}, ErrLimit},
		{"sizeofcmds past slice", patch(func(b []byte) { putLE32(b, offSizeofcmds, uint32(len(b))) }), Limits{}, ErrBounds},
		{"sizeofcmds wraps 32 bits", patch(func(b []byte) { putLE32(b, offSizeofcmds, 0xffff_fff0) }), Limits{MaxCmdsSize: 0xffff_ffff}, ErrBounds},
		{"zero cmdsize loops", patch(func(b []byte) { putLE32(b, offSegCmdsize, 0) }), Limits{}, ErrFormat},
		{"cmdsize 4 loops", patch(func(b []byte) { putLE32(b, offSegCmdsize, 4) }), Limits{}, ErrFormat},
		{"cmdsize past sizeofcmds", patch(func(b []byte) { putLE32(b, offSegCmdsize, 0xffff_ffff) }), Limits{}, ErrBounds},
		{"segment cmdsize too small", patch(func(b []byte) { putLE32(b, offSegCmdsize, 64); putLE32(b, offNcmds, 1); putLE32(b, offSizeofcmds, 64) }), Limits{}, ErrFormat},
		{"nsects past cmdsize", patch(func(b []byte) { putLE32(b, offNsects, 3) }), Limits{}, ErrBounds},
		{"nsects huge", patch(func(b []byte) { putLE32(b, offNsects, 0xffff_ffff) }), Limits{}, ErrBounds},
		{"sections over limit", good, Limits{MaxSections: 1}, ErrLimit},
		{"section offset past end", patch(func(b []byte) { putLE32(b, offSect(0)+48, uint32(len(b))) }), Limits{}, ErrBounds},
		{"section size past end", patch(func(b []byte) { putLE64(b, offSect(0)+40, uint64(len(b))) }), Limits{}, ErrBounds},
		{"section offset+size wraps 32 bits", patch(func(b []byte) { putLE32(b, offSect(0)+48, 0xffff_fff0); putLE64(b, offSect(0)+40, 0x20) }), Limits{}, ErrBounds},
		{"section size wraps 64 bits", patch(func(b []byte) { putLE64(b, offSect(0)+40, ^uint64(0)) }), Limits{}, ErrBounds},
		{"section address wraps 64 bits", patch(func(b []byte) { putLE64(b, offSect(0)+32, ^uint64(0)-3) }), Limits{}, ErrBounds},
		{"symbol count over limit", good, Limits{MaxSymbols: 1}, ErrLimit},
		{"symbol count huge", patch(func(b []byte) { putLE32(b, symtab+12, 0xffff_ffff) }), Limits{MaxSymbols: 0xffff_ffff}, ErrBounds},
		{"symbol table offset past end", patch(func(b []byte) { putLE32(b, symtab+8, uint32(len(b))) }), Limits{}, ErrBounds},
		{"symbol table offset wraps 32 bits", patch(func(b []byte) { putLE32(b, symtab+8, 0xffff_fff8) }), Limits{}, ErrBounds},
		{"string table past end", patch(func(b []byte) { putLE32(b, symtab+20, uint32(len(b))) }), Limits{}, ErrBounds},
		{"string table wraps 32 bits", patch(func(b []byte) { putLE32(b, symtab+16, 0xffff_fff0); putLE32(b, symtab+20, 0x20) }), Limits{}, ErrBounds},
		{"symtab cmdsize too small", patch(func(b []byte) { putLE32(b, symtab+4, 16) }), Limits{}, ErrFormat},
		{"symbol name offset past table", patch(func(b []byte) { putLE32(b, symoff(b), 0xffff_ffff) }), Limits{}, ErrBounds},
		{"symbol name unterminated", patch(func(b []byte) {
			// make the last byte of the string table non-NUL and point a symbol at it
			end := int(binary.LittleEndian.Uint32(b[symtab+16:])) + int(binary.LittleEndian.Uint32(b[symtab+20:]))
			b[end-1] = 'x'
		}), Limits{}, ErrBounds},
		{"symbol name over MaxNameLen", good, Limits{MaxNameLen: 4}, ErrBounds},
		{"total output over limit", good, Limits{MaxOutput: 0x20}, ErrLimit},
		{"symbol-name output over limit", good, Limits{MaxOutput: 0x40 + 4 + 10}, ErrLimit},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := parseNoPanic(t, c.data(), c.lim)
			if !errors.Is(err, c.want) {
				t.Fatalf("err = %v, want %v", err, c.want)
			}
			var e *Error
			if !errors.As(err, &e) {
				t.Fatalf("err %T is not *Error", err)
			}
		})
	}
}

func TestFatSliceCountLimit(t *testing.T) {
	img := defaultMacho(CPUAppleGPU, 1).build()
	data := fxFat(true, fxArch{CPUAppleGPU, 1, img}, fxArch{CPUAppleGPU, 2, img}, fxArch{CPUAppleGPU, 3, img})
	if _, err := ParseLimits(data, Limits{MaxSlices: 2}); !errors.Is(err, ErrLimit) {
		t.Fatalf("err = %v, want ErrLimit", err)
	}
	a, err := ParseLimits(data, Limits{MaxSlices: 3})
	if err != nil || len(a.Slices) != 3 {
		t.Fatalf("%v %v", a, err)
	}
}

func TestSecondSymtab(t *testing.T) {
	m := defaultMacho(CPUAppleGPU, 1)
	img := m.build()
	// Turn the segment command into a second LC_SYMTAB-shaped command: the
	// segment is 72+160 bytes, so rewrite it as symtab and leave the real
	// symtab after it.
	putLE32(img, 32, lcSymtab)
	if _, err := Parse(img); !errors.Is(err, ErrFormat) {
		t.Fatalf("err = %v, want ErrFormat", err)
	}
}

func TestErrorFormat(t *testing.T) {
	_, err := Parse([]byte("\x01\x02\x03\x04"))
	if err == nil || err.Error() != "archive: 0x04030201: bad magic" {
		t.Fatalf("err = %v", err)
	}
}
