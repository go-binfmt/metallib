package archive

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func seeds() map[string][]byte {
	m := defaultMacho(CPUAppleGPU, 0x0102_0005)
	img := m.build()
	short := fxMacho{cpu: CPUAIR64, ftype: FileGPUExecute, secs: []fxSection{{"__TEXT", "__compute", 0, []byte{1, 2, 3, 4}}}}
	return map[string][]byte{
		"thin":         img,
		"fat-le":       fxFat(true, fxArch{CPUAppleGPU, 0x0102_0005, img}),
		"fat-be":       fxFat(false, fxArch{CPUAppleGPU, 0x0102_0005, img}, fxArch{7, 0, []byte("cpu")}),
		"compute-only": short.build(),
		"empty-fat":    fxFat(true),
	}
}

func FuzzParse(f *testing.F) {
	for _, s := range seeds() {
		f.Add(s)
	}
	small := Limits{MaxSlices: 4, MaxCmds: 16, MaxCmdsSize: 4096, MaxSections: 16, MaxSymbols: 64, MaxNameLen: 64, MaxOutput: 1 << 20}
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, lim := range []Limits{{}, small} {
			a, err := ParseLimits(data, lim)
			if err != nil {
				if _, ok := err.(*Error); !ok {
					t.Fatalf("untyped error %T: %v", err, err)
				}
				continue
			}
			for _, s := range a.Slices {
				if s.Offset+s.Size > uint64(len(data)) {
					t.Fatalf("slice outside input")
				}
				for _, sec0 := range s.Sections {
					// Functions resolves duplicate names to the first section.
					sec, _ := s.Section(sec0.Segment, sec0.Name)
					fns, err := s.Functions(sec.Segment, sec.Name)
					if err != nil {
						continue
					}
					for _, fn := range fns {
						if fn.Offset+uint64(len(fn.Code)) > sec.Size {
							t.Fatalf("function %q outside its section", fn.Name)
						}
					}
				}
			}
		}
	})
}

// TestWriteCorpus regenerates testdata/fuzz/FuzzParse from the hand-built
// fixtures: ARCHIVE_WRITE_CORPUS=1 go test -run '^TestWriteCorpus$' ./archive
func TestWriteCorpus(t *testing.T) {
	if os.Getenv("ARCHIVE_WRITE_CORPUS") != "1" {
		t.Skip("set ARCHIVE_WRITE_CORPUS=1 to rewrite testdata/fuzz/FuzzParse")
	}
	dir := filepath.Join("testdata", "fuzz", "FuzzParse")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, data := range seeds() {
		body := fmt.Sprintf("go test fuzz v1\n[]byte(%q)\n", data)
		if err := os.WriteFile(filepath.Join(dir, "seed-"+name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
