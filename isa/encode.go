package isa

import (
	"errors"
	"fmt"
	"sync"
)

// Refusals of the encoder. An *EncodeError wraps one of them.
var (
	ErrUnknownMnemonic     = errors.New("isa: unknown mnemonic")
	ErrOperandRange        = errors.New("isa: operand out of range")
	ErrBadOperand          = errors.New("isa: operand has no encoding here")
	ErrOperandCount        = errors.New("isa: wrong number of operands")
	ErrUnsupportedModifier = errors.New("isa: modifier not available on this instruction")
	ErrNotEncodable        = errors.New("isa: operands do not form a decodable instruction")
)

// EncodeError says which instruction and which operand (Index, -1 when none)
// was refused, and why (Err, one of the Err* values above).
type EncodeError struct {
	Mnemonic string
	Index    int
	Err      error
}

func (e *EncodeError) Error() string {
	if e.Index >= 0 {
		return fmt.Sprintf("%s: operand %d: %v", e.Mnemonic, e.Index+1, e.Err)
	}
	return fmt.Sprintf("%s: %v", e.Mnemonic, e.Err)
}

// Unwrap returns the sentinel.
func (e *EncodeError) Unwrap() error { return e.Err }

// maxFieldBits bounds the operand fields the encoder enumerates.
const maxFieldBits = 24

type tabKey struct{ enc, width int }

// opTable maps every valid value of an operand field to its Arg; an Arg may
// have several values, in increasing order.
type opTable struct {
	vals    map[Arg][]uint64
	absents []uint64 // values meaning "no operand", the lowest maxAbsent
	err     error
	enc     *Encoding // set for a field too wide to enumerate
	width   int
}

// maxAbsent bounds the "no operand" values kept per table.
const maxAbsent = 64

// values lists the field values that spell a, lowest first. A field too wide
// to enumerate is probed case by case; every probe is checked against the
// decoder's own reading.
//
// The probed values are appended to buf, so a caller with a small array on its
// stack does not allocate.
func (t *opTable) values(a Arg, buf []uint64) []uint64 {
	if t.enc == nil {
		return t.vals[a]
	}
	out := buf[:0]
	for i := range t.enc.Cases {
		c := &t.enc.Cases[i]
		if c.Kind == nil {
			continue
		}
		n := a.Num
		if sh := uint(c.Kind.Shift & 63); n&(1<<sh-1) == 0 {
			n >>= sh
		} else {
			continue
		}
		dep := c.Kind.Bits.Deposit(n)
		if c.Kind.Bits.Extract(dep) != n {
			continue
		}
		v := c.Exact.Value.Or(dep)
		if v[1] != 0 || v[0]>>uint(t.width) != 0 {
			continue
		}
		ds, found := fieldDesc(t.enc, v)
		if !found {
			continue
		}
		if got, present, ok := ds.arg(); ok && present && got == a {
			out = append(out, v[0])
		}
	}
	return out
}

// absent returns the k-th value meaning "no operand".
func (t *opTable) absent(k int) (uint64, bool) {
	if k >= len(t.absents) {
		return 0, false
	}
	return t.absents[k], true
}

// Encoder assembles instructions with the tables of a Decoder: it inverts the
// decoder's own operand model, so the two cannot disagree. It is safe for
// concurrent use.
type Encoder struct {
	d         *Decoder
	byName    map[string]int
	byDisplay map[string][]int
	encIdx    map[string]int
	mu        sync.Mutex
	tabs      map[tabKey]*opTable
}

// NewEncoder returns the encoder for the description d decodes.
func NewEncoder(d *Decoder) *Encoder {
	e := &Encoder{
		d:         d,
		byName:    map[string]int{},
		byDisplay: map[string][]int{},
		encIdx:    map[string]int{},
		tabs:      map[tabKey]*opTable{},
	}
	for i := range d.isa.Instrs {
		ins := &d.isa.Instrs[i]
		e.byName[ins.Name] = i
		e.byDisplay[ins.Display] = append(e.byDisplay[ins.Display], i)
	}
	for i := range d.isa.Encodings {
		e.encIdx[d.isa.Encodings[i].Name] = i
	}
	return e
}

// Decoder returns the decoder the encoder inverts.
func (e *Encoder) Decoder() *Decoder { return e.d }

// Has reports whether name is the name of an instruction.
func (e *Encoder) Has(name string) bool { _, ok := e.byName[name]; return ok }

func (e *Encoder) table(op *Operand) *opTable {
	idx, ok := e.encIdx[op.Kind]
	if !ok {
		return &opTable{err: ErrBadOperand}
	}
	k := tabKey{idx, op.Bits.Size()}
	e.mu.Lock()
	defer e.mu.Unlock()
	if t := e.tabs[k]; t != nil {
		return t
	}
	t := &opTable{vals: map[Arg][]uint64{}}
	if k.width > maxFieldBits {
		if k.width > 64 {
			t.err = ErrBadOperand
		} else {
			t.enc, t.width = &e.d.isa.Encodings[idx], k.width
			for i := range t.enc.Cases {
				if c := &t.enc.Cases[i]; c.Kind == nil && len(t.absents) < maxAbsent {
					t.absents = append(t.absents, c.Exact.Value[0])
				}
			}
		}
	} else {
		enc := &e.d.isa.Encodings[idx]
		for v := uint64(0); v < 1<<uint(k.width); v++ {
			ds, found := fieldDesc(enc, Word{v, 0})
			if !found {
				continue
			}
			a, present, ok := ds.arg()
			if !ok {
				continue
			}
			if !present {
				if len(t.absents) < maxAbsent {
					t.absents = append(t.absents, v)
				}
				continue
			}
			t.vals[a] = append(t.vals[a], v)
		}
	}
	e.tabs[k] = t
	return t
}

// Deposit is the inverse of Extract: it spreads the low Size bits of v over
// the ranges, first range least significant.
func (b Bits) Deposit(v uint64) Word {
	var w Word
	for _, r := range b {
		size := uint(r.Size())
		if r.Start < 0 || r.Start >= WordBits || size == 0 || size > 64 {
			continue
		}
		f := v
		if size < 64 {
			f &= 1<<size - 1
		}
		v >>= size & 63
		if size == 64 {
			v = 0
		}
		start := uint(r.Start)
		if start < 64 {
			w[0] |= f << start
			if start > 0 && start+size > 64 {
				w[1] |= f >> (64 - start)
			}
		} else {
			w[1] |= f << (start - 64)
		}
	}
	return w
}

// Encode appends the machine code of the instruction printed as mnemonic with
// operands args. When several instructions print the same mnemonic the first
// one the operands fit is used.
func (e *Encoder) Encode(dst []byte, mnemonic string, args ...Arg) ([]byte, error) {
	cands := e.byDisplay[mnemonic]
	if len(cands) == 0 {
		return dst, &EncodeError{Mnemonic: mnemonic, Index: -1, Err: ErrUnknownMnemonic}
	}
	// Report the refusal of the candidate that got furthest.
	// A refused form is a value: only the error finally returned is allocated.
	var best EncodeError
	for _, i := range cands {
		out, ee := e.encodeIns(dst, &e.d.isa.Instrs[i], mnemonic, args)
		if ee.Err == nil {
			return out, nil
		}
		if best.Err == nil || progress(&ee, len(args)) > progress(&best, len(args)) {
			best = ee
		}
	}
	ret := best // the only allocation, on the refusal path
	return dst, &ret
}

// progress ranks a refusal by how many operands the candidate consumed: a
// count mismatch consumed them all.
func progress(e *EncodeError, n int) int {
	if e.Index < 0 && e.Err == ErrOperandCount {
		return n
	}
	return e.Index
}

// EncodeName is Encode for the instruction called name in the description
// (imadd, ldimm16, ...).
func (e *Encoder) EncodeName(dst []byte, name string, args ...Arg) ([]byte, error) {
	i, ok := e.byName[name]
	if !ok {
		return dst, &EncodeError{Mnemonic: name, Index: -1, Err: ErrUnknownMnemonic}
	}
	out, ee := e.encodeIns(dst, &e.d.isa.Instrs[i], name, args)
	if ee.Err != nil {
		ret := ee
		return dst, &ret
	}
	return out, nil
}

type solver struct {
	e       *Encoder
	ins     *Instruction
	args    []Arg
	best    int
	bestErr error
	steps   int  // solve calls so far
	over    bool // steps passed maxSolverSteps
	// a complete assignment was found that does not read back as ins
	mismatch bool
	// the word and length of the solution
	w      Word
	length int
}

// maxSolverSteps bounds the work of one Encode: a real instruction needs a few
// hundred calls, so a description that makes the search run away is refused
// instead of looped on.
const maxSolverSteps = 1 << 16

// solverStepLimit is maxSolverSteps; a test lowers it to reach the refusal.
var solverStepLimit = maxSolverSteps

// st is the word under construction and the bits already decided: fields may
// share bits (the LOD operand and the lod_type modifier do), and a value that
// contradicts a decided bit is not a candidate.
type st struct{ w, set Word }

func prio(err error) int {
	switch err {
	case ErrOperandCount:
		return 4 // operands left over once every slot is filled
	case ErrOperandRange:
		return 3
	case ErrUnsupportedModifier:
		return 2
	case ErrBadOperand:
		return 1
	}
	return 0
}

func (s *solver) fail(pos int, err error) {
	if pos > s.best || (pos == s.best && prio(err) > prio(s.bestErr)) {
		s.best, s.bestErr = pos, err
	}
}

// put deposits v over bits unless it contradicts a decided bit.
func put(x st, bits Bits, v uint64) (st, bool) {
	dep := bits.Deposit(v)
	m := bits.Deposit(^uint64(0))
	diff := Word{x.w[0] ^ dep[0], x.w[1] ^ dep[1]}
	if diff.And(m).Overlaps(x.set) {
		return x, false
	}
	return st{x.w.Or(dep), x.set.Or(m)}, true
}

func (e *Encoder) encodeIns(dst []byte, ins *Instruction, mnemonic string, args []Arg) ([]byte, EncodeError) {
	s := solver{e: e, ins: ins, args: args, best: -1}
	_, ok := s.solve(0, 0, st{ins.Exact.Value, ins.Exact.Mask})
	if s.over || (!ok && s.mismatch) {
		return dst, EncodeError{Mnemonic: mnemonic, Index: -1, Err: ErrNotEncodable}
	}
	if !ok {
		idx := s.best
		err := s.bestErr
		if idx >= len(args) {
			idx = -1
			err = ErrOperandCount
		}
		return dst, EncodeError{Mnemonic: mnemonic, Index: idx, Err: err}
	}
	w, length := s.w, s.length
	for i := 0; i < length; i++ {
		dst = append(dst, byte(w[i>>3]>>(uint(i&7)*8)))
	}
	return dst, EncodeError{}
}

// finish turns a complete assignment into the word and length it encodes to,
// and reports whether the disassembler reads that word back as this
// instruction; if not, the search goes on with the next candidate value.
func (s *solver) finish(w Word) (Word, int, bool) {
	ins := s.ins
	length := ins.Length[0]
	if len(ins.Length) == 2 {
		bit := Word{}.Set(ins.LengthBit)
		w = w.And(notWord(bit))
		if w.Overlaps(notWord(LowMask(length * 8))) {
			length = ins.Length[1]
			w = w.Or(bit)
		}
	}
	if w.Overlaps(notWord(LowMask(length * 8))) {
		return w, length, false
	}
	if got, gl := s.e.d.match(w); got != ins || gl != length {
		return w, length, false
	}
	return w, length, true
}

func (s *solver) solve(slot, pos int, x st) (st, bool) {
	if s.steps++; s.steps > solverStepLimit {
		s.over = true
		return x, false
	}
	ins := s.ins
	nd, ns, ni := len(ins.Dests), len(ins.Sources), len(ins.Immediates)
	total := nd + ns + ni + len(ins.Modifiers)
	if slot == total {
		if pos == len(s.args) {
			w, length, ok := s.finish(x.w)
			if !ok {
				s.mismatch = true
				return x, false
			}
			s.w, s.length = w, length
			return x, true
		}
		if s.args[pos].Kind == KindName {
			s.fail(pos, ErrUnsupportedModifier)
		} else {
			s.fail(pos, ErrOperandCount)
		}
		return x, false
	}
	if pos < len(s.args) {
		for k := 0; ; k++ {
			bits, v, found, err := s.fit(slot, s.args[pos], k)
			if err != nil {
				s.fail(pos, err)
				break
			}
			if !found {
				break
			}
			nx, ok := put(x, bits, v)
			if !ok {
				s.fail(pos, ErrBadOperand)
				continue
			}
			if r, ok := s.solve(slot+1, pos+1, nx); ok {
				return r, true
			}
		}
	}
	for k := 0; ; k++ {
		bits, v, ok := s.omit(slot, k)
		if !ok || s.over {
			break
		}
		if nx, ok := put(x, bits, v); ok {
			if r, ok := s.solve(slot+1, pos, nx); ok {
				return r, true
			}
		}
	}
	if pos >= len(s.args) {
		s.fail(pos, ErrOperandCount)
	}
	return x, false
}

func (s *solver) nameErr(a Arg) error {
	if a.Kind == KindName {
		return ErrUnsupportedModifier
	}
	return ErrBadOperand
}

// fit gives the k-th value that places a into slot; found is false past the
// last one. An error means a has no value at all.
func (s *solver) fit(slot int, a Arg, k int) (bits Bits, v uint64, found bool, err error) {
	ins := s.ins
	nd, ns, ni := len(ins.Dests), len(ins.Sources), len(ins.Immediates)
	switch {
	case slot < nd+ns:
		op := &ins.Dests
		i, dest := slot, true
		if slot >= nd {
			op, i, dest = &ins.Sources, slot-nd, false
		}
		return s.fitOperand(&(*op)[i], a, dest, k)
	case slot < nd+ns+ni:
		return s.fitImmediate(&ins.Immediates[slot-nd-ns], a, k)
	}
	return s.fitModifier(&ins.Modifiers[slot-nd-ns-ni], a, k)
}

func (s *solver) fitOperand(op *Operand, a Arg, dest bool, k int) (Bits, uint64, bool, error) {
	if a.Kind == KindName {
		return nil, 0, false, ErrUnsupportedModifier
	}
	t := s.e.table(op)
	if t.err != nil {
		return nil, 0, false, t.err
	}
	if a.Kind == KindBlank {
		if !dest || len(t.absents) == 0 {
			return nil, 0, false, ErrBadOperand
		}
		v, found := t.absent(k)
		return op.Bits, v, found, nil
	}
	var scratch [8]uint64
	vs := t.values(a.key(), scratch[:])
	if len(vs) == 0 {
		if a.Kind == KindNum || a.Kind == KindBig {
			return nil, 0, false, ErrOperandRange
		}
		return nil, 0, false, ErrBadOperand
	}
	if k >= len(vs) {
		return nil, 0, false, nil
	}
	return op.Bits, vs[k], true, nil
}

func (s *solver) fitImmediate(im *Immediate, a Arg, k int) (Bits, uint64, bool, error) {
	if en := s.e.d.enum(im.Kind); en != nil {
		return s.fitEnum(en, im.Bits, a, k)
	}
	if a.Kind == KindBig {
		return nil, 0, false, ErrOperandRange
	}
	if a.Kind != KindNum {
		return nil, 0, false, s.nameErr(a)
	}
	n := uint(im.Bits.Size())
	v := int64(a.Num)
	if im.Kind == "signed" {
		if n < 64 && (v < -1<<(n-1) || v >= 1<<(n-1)) {
			return nil, 0, false, ErrOperandRange
		}
	} else if v < 0 || (n < 63 && v >= 1<<n) {
		return nil, 0, false, ErrOperandRange
	}
	return im.Bits, uint64(v), k == 0, nil
}

// fitEnum gives the k-th value of en named like a.
func (s *solver) fitEnum(en *Enum, bits Bits, a Arg, k int) (Bits, uint64, bool, error) {
	if a.Name == "" || a.Kind == KindBlank {
		return nil, 0, false, ErrBadOperand
	}
	seen := 0
	for _, v := range en.Values {
		if v.Name != a.Name {
			continue
		}
		if seen == k {
			return bits, uint64(v.Value), true, nil
		}
		seen++
	}
	if seen == 0 {
		return nil, 0, false, s.nameErr(a)
	}
	return nil, 0, false, nil
}

func (s *solver) fitModifier(m *Modifier, a Arg, k int) (Bits, uint64, bool, error) {
	if m.Name == "length" {
		return nil, 0, false, ErrBadOperand
	}
	if en := s.e.d.enum(m.Kind); en != nil && m.Kind != "int" {
		return s.fitEnum(en, m.Bits, a, k)
	}
	if m.Display == "" || a.Name != m.Display {
		return nil, 0, false, s.nameErr(a)
	}
	return m.Bits, 1, k == 0, nil
}

// omit gives the value that fills slot with what the listing leaves unprinted.
func (s *solver) omit(slot, k int) (Bits, uint64, bool) {
	ins := s.ins
	nd, ns, ni := len(ins.Dests), len(ins.Sources), len(ins.Immediates)
	switch {
	case slot < nd:
		return nil, 0, false // a destination is always printed ("_" when absent)
	case slot < nd+ns:
		op := &ins.Sources[slot-nd]
		t := s.e.table(op)
		if t.err != nil {
			return nil, 0, false
		}
		v, ok := t.absent(k)
		return op.Bits, v, ok
	}
	if k > 0 {
		return nil, 0, false
	}
	switch {
	case slot < nd+ns+ni:
		im := &ins.Immediates[slot-nd-ns]
		return s.omitEnum(im.Kind, im.Bits)
	}
	m := &ins.Modifiers[slot-nd-ns-ni]
	if m.Name == "length" {
		return nil, 0, true
	}
	if m.Kind == "int" || s.e.d.enum(m.Kind) == nil {
		return m.Bits, 0, true // a flag left clear
	}
	return s.omitEnum(m.Kind, m.Bits)
}

func (s *solver) omitEnum(kind string, bits Bits) (Bits, uint64, bool) {
	en := s.e.d.enum(kind)
	if en == nil {
		return nil, 0, false
	}
	for _, v := range en.Values {
		if v.Default || v.Name == "" {
			return bits, uint64(v.Value), true
		}
	}
	return nil, 0, false
}
