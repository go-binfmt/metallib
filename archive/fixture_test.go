package archive

import (
	"encoding/binary"
	"testing"
)

// Hand-built fixtures: no real archive exists yet, so these bytes follow the
// layout in the package documentation, not a file written by Apple's tools.

// parseNoPanic is ParseLimits with a panic turned into a test failure: a guard
// that is removed must show up as a failed assertion, not as a crashed binary.
func parseNoPanic(t *testing.T, data []byte, lim Limits) (a *Archive, err error) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("parser panicked instead of refusing: %v", r)
		}
	}()
	return ParseLimits(data, lim)
}

// functionsNoPanic is Slice.Functions with a panic turned into a test failure.
func functionsNoPanic(t *testing.T, s *Slice, seg, name string) (fns []Function, err error) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("Functions panicked instead of refusing: %v", r)
		}
	}()
	return s.Functions(seg, name)
}

type fxSection struct {
	seg, name string
	addr      uint64
	data      []byte
}

type fxSym struct {
	name  string
	value uint64
}

type fxMacho struct {
	cpu, sub, ftype uint32
	secs            []fxSection
	syms            []fxSym
	symSect         []uint8 // n_sect per symbol; missing or 0 means 1
}

// Offsets inside a built Mach-O, for patching.
const (
	offNcmds      = 16
	offSizeofcmds = 20
	offSegCmdsize = 36
	offNsects     = 96
)

func offSect(i int) int                   { return 104 + 80*i }
func offSymtabCmd(n int) int              { return 104 + 80*n }
func putLE32(b []byte, off int, v uint32) { binary.LittleEndian.PutUint32(b[off:], v) }
func putLE64(b []byte, off int, v uint64) { binary.LittleEndian.PutUint64(b[off:], v) }

func (m fxMacho) build() []byte {
	n := len(m.secs)
	segSize := 72 + 80*n
	cmdsSize := segSize + 24
	hdr := make([]byte, 32+cmdsSize)
	le := binary.LittleEndian
	le.PutUint32(hdr[0:], MachMagic64)
	le.PutUint32(hdr[4:], m.cpu)
	le.PutUint32(hdr[8:], m.sub)
	le.PutUint32(hdr[12:], m.ftype)
	le.PutUint32(hdr[16:], 2)
	le.PutUint32(hdr[20:], uint32(cmdsSize))
	le.PutUint32(hdr[32:], lcSegment64)
	le.PutUint32(hdr[36:], uint32(segSize))
	copy(hdr[40:], "__TEXT")
	le.PutUint32(hdr[96:], uint32(n))
	body := []byte{}
	for i, s := range m.secs {
		for (len(hdr)+len(body))%16 != 0 {
			body = append(body, 0)
		}
		off := len(hdr) + len(body)
		r := hdr[offSect(i):]
		copy(r[0:], s.name)
		copy(r[16:], s.seg)
		le.PutUint64(r[32:], s.addr)
		le.PutUint64(r[40:], uint64(len(s.data)))
		le.PutUint32(r[48:], uint32(off))
		body = append(body, s.data...)
	}
	for (len(hdr)+len(body))%16 != 0 {
		body = append(body, 0)
	}
	symoff := len(hdr) + len(body)
	strs := []byte{0}
	var nl []byte
	for i, y := range m.syms {
		e := make([]byte, 16)
		le.PutUint32(e[0:], uint32(len(strs)))
		e[4], e[5] = 0x0f, 1 // N_SECT|N_EXT, section 1
		if i < len(m.symSect) && m.symSect[i] != 0 {
			e[5] = m.symSect[i]
		}
		le.PutUint64(e[8:], y.value)
		nl = append(nl, e...)
		strs = append(strs, y.name...)
		strs = append(strs, 0)
	}
	body = append(body, nl...)
	stroff := len(hdr) + len(body)
	body = append(body, strs...)
	st := hdr[offSymtabCmd(n):]
	le.PutUint32(st[0:], lcSymtab)
	le.PutUint32(st[4:], 24)
	le.PutUint32(st[8:], uint32(symoff))
	le.PutUint32(st[12:], uint32(len(m.syms)))
	le.PutUint32(st[16:], uint32(stroff))
	le.PutUint32(st[20:], uint32(len(strs)))
	return append(hdr, body...)
}

// fixtureText is the code of the default fixture: two functions, each
// followed by 08 00 trap padding.
func fixtureText() []byte {
	t := make([]byte, 0x40)
	for i := range t {
		t[i] = byte(0x80 + i%16) // never 08 00
	}
	for i := 0x1c; i < 0x20; i += 2 {
		t[i], t[i+1] = 8, 0
	}
	for i := 0x3a; i < 0x40; i += 2 {
		t[i], t[i+1] = 8, 0
	}
	return t
}

func defaultMacho(cpu, sub uint32) fxMacho {
	return fxMacho{
		cpu: cpu, sub: sub, ftype: FileGPUDylib,
		secs: []fxSection{
			{"__TEXT", "__text", 0x4000, fixtureText()},
			{"__TEXT", "__compute", 0x8000, []byte{1, 2, 3, 4}},
		},
		syms: []fxSym{
			{"_agc.main.constant_program", 0x4000},
			{"_agc.main", 0x4020},
		},
	}
}

type fxArch struct {
	cpu, sub uint32
	img      []byte
}

func fxFat(le bool, archs ...fxArch) []byte {
	var o binary.ByteOrder = binary.LittleEndian
	magic := FatMagic
	if !le {
		o, magic = binary.BigEndian, FatMagicBE
	}
	b := make([]byte, 8+20*len(archs))
	binary.LittleEndian.PutUint32(b, magic)
	o.PutUint32(b[4:], uint32(len(archs)))
	var body []byte
	for i, a := range archs {
		for (len(b)+len(body))%16 != 0 {
			body = append(body, 0)
		}
		r := b[8+20*i:]
		o.PutUint32(r[0:], a.cpu)
		o.PutUint32(r[4:], a.sub)
		o.PutUint32(r[8:], uint32(len(b)+len(body)))
		o.PutUint32(r[12:], uint32(len(a.img)))
		o.PutUint32(r[16:], 4)
		body = append(body, a.img...)
	}
	return append(b, body...)
}
