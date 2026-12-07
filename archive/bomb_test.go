package archive

import (
	"encoding/binary"
	"errors"
	"fmt"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
)

// Bomb tests: a few hundred bytes announcing billions of records must be
// refused, and the refusal must not allocate in proportion to the claim. They
// run under a Go soft memory limit so an unbounded allocation shows up as a
// failure of the allocation assertion rather than as host memory pressure.
func TestBombs(t *testing.T) {
	old := debug.SetMemoryLimit(64 << 20)
	defer debug.SetMemoryLimit(old)

	good := defaultMacho(CPUAppleGPU, 1).build()
	symtab := offSymtabCmd(2)

	// 1100 sections all aliasing the whole file: the sum of their sizes is far
	// beyond MaxOutput although the file is small.
	m := fxMacho{cpu: CPUAppleGPU, ftype: FileGPUDylib, syms: []fxSym{{"s", 0}}}
	for i := 0; i < 1000; i++ {
		m.secs = append(m.secs, fxSection{"__TEXT", fmt.Sprintf("t%d", i), 0, make([]byte, 1024)})
	}
	overlap := m.build()
	for i := range m.secs {
		putLE32(overlap, offSect(i)+48, 0)
		putLE64(overlap, offSect(i)+40, uint64(len(overlap)))
	}

	// 1024 sections all called __TEXT,__text, each over the same symbols: a
	// caller looping over Sections would re-run Functions on the first one 1024
	// times. Duplicate names are refused at parse.
	ds := fxMacho{cpu: CPUAppleGPU, ftype: FileGPUDylib, syms: []fxSym{{"s", 0}}}
	for i := 0; i < 1024; i++ {
		ds.secs = append(ds.secs, fxSection{"__TEXT", "__text", 0, make([]byte, 16)})
	}
	sameNames := ds.build()

	cases := []struct {
		name string
		data []byte
		lim  Limits
		want error
	}{
		{"fat 4G slices, default limit", append(fxFat(true)[:4:4], 0xff, 0xff, 0xff, 0xff), Limits{}, ErrLimit},
		{"fat 4G slices, limit lifted", append(fxFat(true)[:4:4], 0xff, 0xff, 0xff, 0xff), Limits{MaxSlices: 0xffff_ffff}, ErrTruncated},
		{"4G load commands, limit lifted", func() []byte { b := append([]byte(nil), good...); putLE32(b, offNcmds, 0xffff_ffff); return b }(), Limits{MaxCmds: 0xffff_ffff}, ErrFormat},
		{"4G symbols, limit lifted", func() []byte { b := append([]byte(nil), good...); putLE32(b, symtab+12, 0xffff_ffff); return b }(), Limits{MaxSymbols: 0xffff_ffff}, ErrBounds},
		{"4G sections, limit lifted", func() []byte { b := append([]byte(nil), good...); putLE32(b, offNsects, 0xffff_ffff); return b }(), Limits{MaxSections: 0xffff_ffff}, ErrBounds},
		{"aliasing sections", overlap, Limits{}, ErrLimit},
		{"1024 sections named alike", sameNames, Limits{}, ErrFormat},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			_, err := parseNoPanic(t, c.data, c.lim)
			runtime.ReadMemStats(&after)
			if !errors.Is(err, c.want) {
				t.Fatalf("err = %v, want %v", err, c.want)
			}
			// 1000 parsed sections cost ~100 KiB of Section values; anything near
			// a megabyte would mean the claim was trusted.
			if d := after.TotalAlloc - before.TotalAlloc; d > 1<<20 {
				t.Errorf("refusal allocated %d bytes", d)
			}
		})
	}
}

// manySymbols is a thin GPU Mach-O with n symbols.
func manySymbols(n int) []byte {
	m := fxMacho{cpu: CPUAppleGPU, sub: 1, ftype: FileGPUDylib,
		secs: []fxSection{{"__TEXT", "__text", 0, make([]byte, 16)}}}
	for i := 0; i < n; i++ {
		m.syms = append(m.syms, fxSym{"s", uint64(i)})
	}
	return m.build()
}

// aliasedFat is a fat file of k slices that all point at the bytes of one image.
func aliasedFat(img []byte, k int) []byte {
	archs := make([]fxArch, k)
	for i := range archs {
		archs[i] = fxArch{CPUAppleGPU, 1, img}
	}
	b := fxFat(true, archs...)
	first := binary.LittleEndian.Uint32(b[fatHeaderSize+8:])
	for i := 1; i < k; i++ {
		putLE32(b, fatHeaderSize+i*fatArchSize+8, first)
	}
	return b[:int(first)+len(img)]
}

// allocDuring returns the bytes allocated while f runs.
func allocDuring(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// A fat file whose slices all alias one image must not multiply that image's
// symbols: MaxSymbols and MaxOutput are archive-wide, not per slice.
func TestAliasedSlicesShareTheBudget(t *testing.T) {
	old := debug.SetMemoryLimit(64 << 20)
	defer debug.SetMemoryLimit(old)

	img := manySymbols(5000)
	data := aliasedFat(img, 64)
	if len(data) > 1<<20 {
		t.Fatalf("fixture is %d bytes", len(data))
	}
	// 64 x 5000 = 320000 symbols, over the default archive-wide 262144.
	var err error
	d := allocDuring(func() { _, err = parseNoPanic(t, data, Limits{}) })
	if !errors.Is(err, ErrLimit) {
		t.Fatalf("default limits: err = %v, want ErrLimit", err)
	}
	// The refusal is bounded by the default budget, not by 64 whole slices:
	// well under the 16 MiB the per-slice accounting let through for 1 MB.
	if d > 16<<20 {
		t.Errorf("refusal allocated %d bytes", d)
	}
	// Tight limits: refused at the third slice, with almost nothing allocated.
	d = allocDuring(func() { _, err = parseNoPanic(t, data, Limits{MaxSymbols: 10000}) })
	if !errors.Is(err, ErrLimit) {
		t.Fatalf("MaxSymbols: err = %v, want ErrLimit", err)
	}
	if d > 1<<20 {
		t.Errorf("MaxSymbols refusal allocated %d bytes", d)
	}
	// The same image alone, and twice, stays within the cap.
	if _, err = parseNoPanic(t, aliasedFat(img, 2), Limits{MaxSymbols: 10000}); err != nil {
		t.Fatalf("2 slices within MaxSymbols: %v", err)
	}
	// Records are charged to MaxOutput: 5000 Symbol records alone exceed it.
	d = allocDuring(func() { _, err = parseNoPanic(t, img, Limits{MaxOutput: 100_000}) })
	var e *Error
	if !errors.As(err, &e) || e.Kind != ErrLimit || !strings.Contains(e.Detail, "symbol records") {
		t.Fatalf("MaxOutput: err = %v, want ErrLimit on symbol records", err)
	}
	if d > 1<<20 {
		t.Errorf("MaxOutput refusal allocated %d bytes", d)
	}
}

func TestOutputBudgetStages(t *testing.T) {
	img := defaultMacho(CPUAppleGPU, 1).build()
	fixed := sliceRecSize + 2*sectionRecSize + 0x40 + 4 + 2*symbolRecSize
	for _, c := range []struct {
		name string
		max  uint64
		ok   bool
		what string
	}{
		{"slice record", sliceRecSize - 1, false, "slice record"},
		{"section records", sliceRecSize + 2*sectionRecSize - 1, false, "section records"},
		{"section bytes", sliceRecSize + 2*sectionRecSize + 0x43, false, "section __TEXT,"},
		{"symbol records", fixed - 1, false, "symbol records"},
		{"symbol names", fixed + 10, false, "symbol names"},
		{"exact", fixed + uint64(len("_agc.main.constant_program")+len("_agc.main")), true, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := parseNoPanic(t, img, Limits{MaxOutput: c.max})
			if c.ok {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			var e *Error
			if !errors.As(err, &e) || e.Kind != ErrLimit || !strings.Contains(e.Detail, c.what) {
				t.Fatalf("err = %v, want ErrLimit %q", err, c.what)
			}
		})
	}
}

// Slice records are charged even for slices that are not parsed.
func TestFatSliceRecordsAreCharged(t *testing.T) {
	data := fxFat(true, fxArch{7, 0, []byte{1}}, fxArch{7, 0, []byte{1}}, fxArch{7, 0, []byte{1}})
	if _, err := parseNoPanic(t, data, Limits{MaxOutput: 3 * sliceRecSize}); err != nil {
		t.Fatalf("budget for exactly 3 records: %v", err)
	}
	_, err := parseNoPanic(t, data, Limits{MaxOutput: 3*sliceRecSize - 1})
	var e *Error
	if !errors.As(err, &e) || e.Kind != ErrLimit || !strings.Contains(e.Detail, "slice record") {
		t.Fatalf("err = %v, want ErrLimit on slice record", err)
	}
}

func TestNameLengthBoundary(t *testing.T) {
	img := defaultMacho(CPUAppleGPU, 1).build()
	n := uint32(len("_agc.main.constant_program"))
	if _, err := parseNoPanic(t, img, Limits{MaxNameLen: n}); err != nil {
		t.Fatalf("name of exactly MaxNameLen: %v", err)
	}
	if _, err := parseNoPanic(t, img, Limits{MaxNameLen: n - 1}); !errors.Is(err, ErrLimit) {
		t.Fatalf("name one over MaxNameLen: %v", err)
	}
}

// TestNoWrapOn32Bit documents that sums are done in uint64: on GOARCH=386 the
// same cases must still be refused (CI runs this package there).
func TestNoWrapOn32Bit(t *testing.T) {
	b := defaultMacho(CPUAppleGPU, 1).build()
	putLE32(b, offSect(0)+48, 0xffff_ffe0)
	putLE64(b, offSect(0)+40, 0x40)
	if _, err := Parse(b); !errors.Is(err, ErrBounds) {
		t.Fatalf("err = %v", err)
	}
}
