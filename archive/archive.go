package archive

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"sort"
	"unsafe"
)

// Magic numbers, CPU types and file types, as read with little-endian
// decoding of the first four bytes of the input.
const (
	FatMagic    uint32 = 0xcbfebabe // fat header, little-endian fields
	FatMagicBE  uint32 = 0xbebafecb // fat header, big-endian fields
	MachMagic64 uint32 = 0xfeedfacf // thin 64-bit Mach-O, little-endian
	machCigam64 uint32 = 0xcffaedfe // same, opposite byte order: refused

	CPUAppleGPU uint32 = 0x1000013
	CPUAMDGPU   uint32 = 0x1000014
	CPUIntelGPU uint32 = 0x1000015
	CPUAIR64    uint32 = 0x1000017

	FileGPUExecute uint32 = 0xd // MH_GPU_EXECUTE
	FileGPUDylib   uint32 = 0xe // MH_GPU_DYLIB

	lcSegment64 uint32 = 0x19
	lcSymtab    uint32 = 0x2

	fatHeaderSize  = 8
	fatArchSize    = 20
	machHeaderSize = 32
	loadCmdSize    = 8
	segCmdSize     = 72
	sectSize       = 80
	symtabCmdSize  = 24
	nlistSize      = 16

	nStab = 0xe0 // n_type bits of a debugger symbol
	nType = 0x0e // n_type mask: 0 = undefined
)

// Limits caps what Parse will accept; a zero field selects its default.
type Limits struct {
	MaxSlices   uint32 // fat_arch records
	MaxCmds     uint32 // load commands per slice
	MaxCmdsSize uint32 // sizeofcmds per slice
	MaxSections uint32 // sections, summed over every slice of the input
	MaxSymbols  uint32 // symbols, summed over every slice of the input
	MaxNameLen  uint32 // bytes in one symbol name
	// MaxOutput bounds what the result costs, summed over the whole input:
	// section bytes exposed, plus the Go records built (Slice, Section, Symbol,
	// at their in-memory size) and the name bytes copied. Slices of a fat file
	// may alias the same input bytes, so MaxSections, MaxSymbols and this cap
	// are archive-wide: a small input cannot multiply its claims by slice.
	// MaxCmds and MaxCmdsSize stay per slice (at most MaxSlices x MaxCmds
	// iterations of a trivial loop).
	MaxOutput uint64
}

// DefaultLimits are generous for real archives (a handful of slices, a
// handful of sections, thousands of symbols) and small enough to refuse a bomb.
var DefaultLimits = Limits{
	MaxSlices:   64,
	MaxCmds:     1024,
	MaxCmdsSize: 1 << 20,
	MaxSections: 1024,
	MaxSymbols:  1 << 18,
	MaxNameLen:  1024,
	MaxOutput:   1 << 26,
}

func (l Limits) withDefaults() Limits {
	d := DefaultLimits
	if l.MaxSlices != 0 {
		d.MaxSlices = l.MaxSlices
	}
	if l.MaxCmds != 0 {
		d.MaxCmds = l.MaxCmds
	}
	if l.MaxCmdsSize != 0 {
		d.MaxCmdsSize = l.MaxCmdsSize
	}
	if l.MaxSections != 0 {
		d.MaxSections = l.MaxSections
	}
	if l.MaxSymbols != 0 {
		d.MaxSymbols = l.MaxSymbols
	}
	if l.MaxNameLen != 0 {
		d.MaxNameLen = l.MaxNameLen
	}
	if l.MaxOutput != 0 {
		d.MaxOutput = l.MaxOutput
	}
	return d
}

// Archive is a parsed container.
type Archive struct {
	Fat    bool // a fat header was present
	Slices []*Slice
}

// Slice is one thin image of the container.
type Slice struct {
	// ArchCPUType and ArchCPUSubtype come from the fat_arch record (the
	// Mach-O header values for a thin file). CPUType, CPUSubtype, FileType and
	// Flags come from the Mach-O header and are zero when the slice is not a
	// GPU image and was therefore not parsed (see Parsed).
	ArchCPUType    uint32
	ArchCPUSubtype uint32
	CPUType        uint32
	CPUSubtype     uint32 // raw, capability bits included
	FileType       uint32
	Flags          uint32

	Offset uint64 // of the slice in the input
	Size   uint64
	Parsed bool // the Mach-O body was parsed (GPU cputype)

	Sections []Section
	Symbols  []Symbol

	// bySect[i] lists the indexes into Symbols of the defined, non-debugger
	// symbols whose n_sect is section i+1. Built by Parse, so that listing the
	// functions of every section costs O(symbols) in all, not per section. Nil
	// on a hand-built Slice: Functions then scans Symbols for the same rule.
	bySect [][]uint32
}

// IsGPU reports whether the slice's cputype is one of the four GPU types.
func (s *Slice) IsGPU() bool { return isGPU(s.ArchCPUType) }

// IsDylib reports FileType == MH_GPU_DYLIB, the only type whose __text
// section holds a contained program.
func (s *Slice) IsDylib() bool { return s.Parsed && s.FileType == FileGPUDylib }

// Section is a Mach-O section. Data aliases the input; it is nil for
// zero-fill sections.
type Section struct {
	Segment string
	Name    string
	Addr    uint64
	Size    uint64
	Offset  uint32 // in the slice
	Flags   uint32
	Data    []byte
}

// Symbol is an nlist_64 record with its resolved name.
type Symbol struct {
	Name  string
	Type  uint8
	Sect  uint8
	Desc  uint16
	Value uint64
}

// Function is the code of one symbol of a section.
type Function struct {
	Name   string
	Addr   uint64 // symbol value
	Offset uint64 // from the start of the section
	Code   []byte // aliases the input, trap padding trimmed
}

func isGPU(cpu uint32) bool {
	switch cpu {
	case CPUAppleGPU, CPUAMDGPU, CPUIntelGPU, CPUAIR64:
		// AIR64 is accepted here although the reference extractor lists
		// only the first three: it is a container cputype too.
		return true
	}
	return false
}

// within reports whether [off, off+size) lies in [0, total), without overflow.
func within(off, size, total uint64) bool { return off <= total && size <= total-off }

type parser struct {
	lim    Limits
	budget uint64
	nsect  uint32 // sections so far, all slices
	nsym   uint32 // symbols so far, all slices
}

// Sizes of the Go records the parser builds, charged to the output budget.
const (
	sliceRecSize   = uint64(unsafe.Sizeof(Slice{}))
	sectionRecSize = uint64(unsafe.Sizeof(Section{})) + 32 // plus both copied names
	symbolRecSize  = uint64(unsafe.Sizeof(Symbol{})) + 4   // plus its entry in the per-section index
)

func (p *parser) spend(n uint64, what string) error {
	if n > p.budget {
		return fail(ErrLimit, "%s: output over %d bytes", what, p.lim.MaxOutput)
	}
	p.budget -= n
	return nil
}

// Parse parses data with [DefaultLimits].
func Parse(data []byte) (*Archive, error) { return ParseLimits(data, DefaultLimits) }

// ParseLimits parses data under lim.
func ParseLimits(data []byte, lim Limits) (*Archive, error) {
	p := &parser{lim: lim.withDefaults()}
	p.budget = p.lim.MaxOutput
	total := uint64(len(data))
	if total < 4 {
		return nil, fail(ErrTruncated, "magic")
	}
	magic := binary.LittleEndian.Uint32(data)
	var order binary.ByteOrder
	switch magic {
	case FatMagic:
		order = binary.LittleEndian
	case FatMagicBE:
		order = binary.BigEndian
	case MachMagic64:
		if err := p.spend(sliceRecSize, "slice record"); err != nil {
			return nil, err
		}
		s, err := p.slice(data, 0, total, 0, 0)
		if err != nil {
			return nil, err
		}
		if !isGPU(s.CPUType) {
			return nil, fail(ErrNotGPU, "cputype %#x", s.CPUType)
		}
		return &Archive{Slices: []*Slice{s}}, nil
	case machCigam64:
		return nil, fail(ErrUnsupported, "big-endian Mach-O")
	default:
		return nil, fail(ErrMagic, "%#08x", magic)
	}
	if total < fatHeaderSize {
		return nil, fail(ErrTruncated, "fat header")
	}
	n := order.Uint32(data[4:])
	if n > p.lim.MaxSlices {
		return nil, fail(ErrLimit, "%d slices (max %d)", n, p.lim.MaxSlices)
	}
	if !within(fatHeaderSize, uint64(n)*fatArchSize, total) {
		return nil, fail(ErrTruncated, "%d fat_arch records", n)
	}
	a := &Archive{Fat: true, Slices: make([]*Slice, 0, n)}
	for i := uint32(0); i < n; i++ {
		rec := data[fatHeaderSize+uint64(i)*fatArchSize:]
		cpu, sub := order.Uint32(rec), order.Uint32(rec[4:])
		off, size := uint64(order.Uint32(rec[8:])), uint64(order.Uint32(rec[12:]))
		if !within(off, size, total) {
			return nil, fail(ErrBounds, "slice %d: offset %d size %d, input %d", i, off, size, total)
		}
		if err := p.spend(sliceRecSize, "slice record"); err != nil {
			return nil, err
		}
		s := &Slice{ArchCPUType: cpu, ArchCPUSubtype: sub, Offset: off, Size: size}
		if isGPU(cpu) {
			var err error
			if s, err = p.slice(data[off:off+size], off, size, cpu, sub); err != nil {
				return nil, sliceErr(i, err)
			}
		}
		a.Slices = append(a.Slices, s)
	}
	return a, nil
}

// sliceErr names slice i in a refusal. Every refusal below slice is built by
// fail, so it is an *Error; anything else is returned as it is rather than
// dereferenced.
func sliceErr(i uint32, err error) error {
	var e *Error
	if !errors.As(err, &e) {
		return err
	}
	return &Error{Kind: e.Kind, Detail: fmt.Sprintf("slice %d: %s", i, e.Detail)}
}

// slice parses one Mach-O image.
func (p *parser) slice(img []byte, off, size uint64, archCPU, archSub uint32) (*Slice, error) {
	if size < machHeaderSize {
		return nil, fail(ErrTruncated, "mach_header_64")
	}
	le := binary.LittleEndian
	magic := le.Uint32(img)
	if magic == machCigam64 {
		return nil, fail(ErrUnsupported, "big-endian Mach-O")
	}
	if magic != MachMagic64 {
		return nil, fail(ErrMagic, "slice %#08x", magic)
	}
	s := &Slice{
		CPUType: le.Uint32(img[4:]), CPUSubtype: le.Uint32(img[8:]),
		FileType: le.Uint32(img[12:]), Flags: le.Uint32(img[24:]),
		Offset: off, Size: size, Parsed: true,
	}
	s.ArchCPUType, s.ArchCPUSubtype = archCPU, archSub
	if archCPU == 0 {
		s.ArchCPUType, s.ArchCPUSubtype = s.CPUType, s.CPUSubtype
	}
	ncmds, sizeofcmds := le.Uint32(img[16:]), le.Uint32(img[20:])
	if ncmds > p.lim.MaxCmds {
		return nil, fail(ErrLimit, "%d load commands (max %d)", ncmds, p.lim.MaxCmds)
	}
	if sizeofcmds > p.lim.MaxCmdsSize {
		return nil, fail(ErrLimit, "sizeofcmds %d (max %d)", sizeofcmds, p.lim.MaxCmdsSize)
	}
	if !within(machHeaderSize, uint64(sizeofcmds), size) {
		return nil, fail(ErrBounds, "sizeofcmds %d past slice of %d", sizeofcmds, size)
	}
	if uint64(ncmds)*loadCmdSize > uint64(sizeofcmds) {
		return nil, fail(ErrFormat, "%d load commands cannot fit in sizeofcmds %d", ncmds, sizeofcmds)
	}
	cmds := img[machHeaderSize : machHeaderSize+uint64(sizeofcmds)]
	var cur uint64
	var symtab []byte
	for i := uint32(0); i < ncmds; i++ {
		if cur+loadCmdSize > uint64(len(cmds)) {
			return nil, fail(ErrBounds, "load command %d header past sizeofcmds", i)
		}
		cmd, cmdsize := le.Uint32(cmds[cur:]), uint64(le.Uint32(cmds[cur+4:]))
		if cmdsize < loadCmdSize {
			return nil, fail(ErrFormat, "load command %d: cmdsize %d (would loop)", i, cmdsize)
		}
		if !within(cur, cmdsize, uint64(len(cmds))) {
			return nil, fail(ErrBounds, "load command %d: cmdsize %d past sizeofcmds", i, cmdsize)
		}
		body := cmds[cur : cur+cmdsize]
		cur += cmdsize
		switch cmd {
		case lcSegment64:
			if err := p.segment(s, img, body); err != nil {
				return nil, err
			}
		case lcSymtab:
			if symtab != nil {
				return nil, fail(ErrFormat, "second LC_SYMTAB")
			}
			if cmdsize < symtabCmdSize {
				return nil, fail(ErrFormat, "LC_SYMTAB cmdsize %d", cmdsize)
			}
			symtab = body
		}
	}
	if symtab != nil {
		if err := p.symbols(s, img, symtab); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func cstr(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return string(b)
}

func (p *parser) segment(s *Slice, img, body []byte) error {
	le := binary.LittleEndian
	if len(body) < segCmdSize {
		return fail(ErrFormat, "LC_SEGMENT_64 cmdsize %d", len(body))
	}
	nsects := uint64(le.Uint32(body[64:]))
	if segCmdSize+nsects*sectSize > uint64(len(body)) {
		return fail(ErrBounds, "segment %q: %d sections do not fit in cmdsize %d", cstr(body[8:24]), nsects, len(body))
	}
	if nsects > uint64(p.lim.MaxSections-p.nsect) {
		return fail(ErrLimit, "more than %d sections", p.lim.MaxSections)
	}
	p.nsect += uint32(nsects)
	if err := p.spend(nsects*sectionRecSize, "section records"); err != nil {
		return err
	}
	size := uint64(len(img))
	for i := uint64(0); i < nsects; i++ {
		r := body[segCmdSize+i*sectSize:]
		sec := Section{
			Name: cstr(r[0:16]), Segment: cstr(r[16:32]),
			Addr: le.Uint64(r[32:]), Size: le.Uint64(r[40:]),
			Offset: le.Uint32(r[48:]), Flags: le.Uint32(r[64:]),
		}
		// Section looks sections up by name: a duplicate would make one of
		// them unreachable and let a caller re-process the other once per copy.
		if _, dup := s.sectionIndex(sec.Segment, sec.Name); dup {
			return fail(ErrFormat, "duplicate section %s,%s", sec.Segment, sec.Name)
		}
		if sec.Addr+sec.Size < sec.Addr {
			return fail(ErrBounds, "section %s,%s: address range overflows", sec.Segment, sec.Name)
		}
		switch sec.Flags & 0xff {
		case 0x1, 0xc, 0x12: // zero-fill kinds: no file data
		default:
			if !within(uint64(sec.Offset), sec.Size, size) {
				return fail(ErrBounds, "section %s,%s: offset %d size %d, slice %d", sec.Segment, sec.Name, sec.Offset, sec.Size, size)
			}
			if err := p.spend(sec.Size, "section "+sec.Segment+","+sec.Name); err != nil {
				return err
			}
			sec.Data = img[sec.Offset : uint64(sec.Offset)+sec.Size : uint64(sec.Offset)+sec.Size]
		}
		s.Sections = append(s.Sections, sec)
	}
	return nil
}

func (p *parser) symbols(s *Slice, img, body []byte) error {
	le := binary.LittleEndian
	symoff, nsyms := uint64(le.Uint32(body[8:])), uint64(le.Uint32(body[12:]))
	stroff, strsize := uint64(le.Uint32(body[16:])), uint64(le.Uint32(body[20:]))
	size := uint64(len(img))
	if nsyms > uint64(p.lim.MaxSymbols-p.nsym) {
		return fail(ErrLimit, "more than %d symbols", p.lim.MaxSymbols)
	}
	if !within(symoff, nsyms*nlistSize, size) {
		return fail(ErrBounds, "symbol table: offset %d, %d symbols, slice %d", symoff, nsyms, size)
	}
	if !within(stroff, strsize, size) {
		return fail(ErrBounds, "string table: offset %d size %d, slice %d", stroff, strsize, size)
	}
	strs := img[stroff : stroff+strsize]
	p.nsym += uint32(nsyms)
	if err := p.spend(nsyms*symbolRecSize, "symbol records"); err != nil {
		return err
	}
	s.Symbols = make([]Symbol, 0, nsyms)
	s.bySect = make([][]uint32, len(s.Sections))
	for i := uint64(0); i < nsyms; i++ {
		r := img[symoff+i*nlistSize:]
		strx := uint64(le.Uint32(r))
		if strx >= strsize {
			return fail(ErrBounds, "symbol %d: name offset %d, string table %d", i, strx, strsize)
		}
		name := strs[strx:]
		// Look at most MaxNameLen+1 bytes: a longer scan per symbol would be
		// quadratic in the string table.
		long := uint64(len(name)) > uint64(p.lim.MaxNameLen)
		if long {
			name = name[:uint64(p.lim.MaxNameLen)+1]
		}
		end := bytes.IndexByte(name, 0)
		if end < 0 && long {
			return fail(ErrLimit, "symbol %d: name longer than %d bytes", i, p.lim.MaxNameLen)
		}
		if end < 0 {
			return fail(ErrBounds, "symbol %d: name not terminated in the string table", i)
		}
		if err := p.spend(uint64(end), "symbol names"); err != nil {
			return err
		}
		y := Symbol{
			Name: string(name[:end]), Type: r[4], Sect: r[5],
			Desc: le.Uint16(r[6:]), Value: le.Uint64(r[8:]),
		}
		if y.inSection(len(s.Sections)) {
			s.bySect[y.Sect-1] = append(s.bySect[y.Sect-1], uint32(len(s.Symbols)))
		}
		s.Symbols = append(s.Symbols, y)
	}
	return nil
}

// inSection reports whether y is a defined, non-debugger symbol of one of the
// nsect sections of its slice (n_sect is 1-based).
func (y *Symbol) inSection(nsect int) bool {
	return y.Type&nStab == 0 && y.Type&nType != 0 && y.Sect >= 1 && int(y.Sect) <= nsect
}

// sectionIndex returns the index of the section named segment,name.
func (s *Slice) sectionIndex(segment, name string) (int, bool) {
	for i := range s.Sections {
		if s.Sections[i].Segment == segment && s.Sections[i].Name == name {
			return i, true
		}
	}
	return 0, false
}

// Section returns the section named segment,name.
func (s *Slice) Section(segment, name string) (*Section, bool) {
	i, ok := s.sectionIndex(segment, name)
	if !ok {
		return nil, false
	}
	return &s.Sections[i], true
}

// Functions splits section segment,name by its symbols, ordered by address
// then symbol-table order: a function runs from its symbol to the next
// greater symbol value, or to the end of the section, and trailing 08 00 trap
// padding is trimmed. Only symbols whose n_sect names this section count:
// debugger and undefined symbols are ignored, and so is a symbol of another
// section whose address happens to fall in this one's range. A symbol thus
// belongs to at most one section, and listing every section's functions costs
// O(symbols) in all. Symbols sharing an address share the same Code; each Code
// has its capacity capped at its length, so appending to one cannot overwrite
// the next function or the input.
func (s *Slice) Functions(segment, name string) ([]Function, error) {
	si, ok := s.sectionIndex(segment, name)
	if !ok {
		return nil, fail(ErrNotFound, "section %s,%s", segment, name)
	}
	sec := &s.Sections[si]
	if sec.Data == nil && sec.Size != 0 {
		return nil, fail(ErrFormat, "section %s,%s has no file data", segment, name)
	}
	if uint64(len(sec.Data)) < sec.Size {
		return nil, fail(ErrFormat, "section %s,%s has %d bytes of data for size %d", segment, name, len(sec.Data), sec.Size)
	}
	type cand struct {
		idx int
		off uint64
	}
	var c []cand
	add := func(i int) {
		y := &s.Symbols[i]
		if y.inSection(len(s.Sections)) && int(y.Sect) == si+1 &&
			y.Value >= sec.Addr && y.Value-sec.Addr < sec.Size {
			c = append(c, cand{i, y.Value - sec.Addr})
		}
	}
	if s.bySect != nil {
		for _, i := range s.bySect[si] {
			add(int(i))
		}
	} else {
		for i := range s.Symbols {
			add(i)
		}
	}
	sort.SliceStable(c, func(a, b int) bool { return c[a].off < c[b].off })
	out := make([]Function, len(c))
	end := sec.Size
	for i := len(c) - 1; i >= 0; i-- {
		if i+1 < len(c) && c[i+1].off > c[i].off {
			end = c[i+1].off
		}
		code := sec.Data[c[i].off:end]
		for len(code) >= 2 && len(code)%2 == 0 && code[len(code)-2] == 0x08 && code[len(code)-1] == 0x00 {
			code = code[:len(code)-2]
		}
		code = code[:len(code):len(code)] // an append reallocates, never writes the input
		y := &s.Symbols[c[i].idx]
		out[i] = Function{Name: y.Name, Addr: y.Value, Offset: c[i].off, Code: code}
	}
	return out, nil
}
