package archive

import (
	"errors"
	"runtime"
	"runtime/debug"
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
		m.secs = append(m.secs, fxSection{"__TEXT", "__text", 0, make([]byte, 1024)})
	}
	overlap := m.build()
	for i := range m.secs {
		putLE32(overlap, offSect(i)+48, 0)
		putLE64(overlap, offSect(i)+40, uint64(len(overlap)))
	}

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
