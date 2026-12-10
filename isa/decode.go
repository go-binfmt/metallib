package isa

import (
	"fmt"
	"math/bits"
	"strconv"
)

// MaxInstrBytes is the largest instruction Decode will read.
const MaxInstrBytes = 16

// MaxTextBytes bounds the text Decode appends for one instruction: longer
// text is cut to this length and reported as ErrOperand.
const MaxTextBytes = 1024

// Decoder decodes machine code with one generation's description. It is
// immutable and safe for concurrent use.
type Decoder struct {
	isa *ISA
}

// New returns a Decoder for a description that Validate accepts.
func New(a *ISA) (*Decoder, error) {
	if err := a.Validate(); err != nil {
		return nil, err
	}
	return &Decoder{isa: a}, nil
}

// ISA returns the description the decoder interprets.
func (d *Decoder) ISA() *ISA { return d.isa }

// Result is the outcome of decoding one instruction.
type Result struct {
	Text string // assembly text; "<unknown instr>" when nothing matched
	Len  int    // bytes consumed: at least 1 and at most len(code) whenever code is not empty
}

// Decode decodes the instruction at the start of code. It always makes
// progress: whatever the error, Len is in [1, len(code)] when code is not
// empty (an unknown instruction consumes 2 bytes, as in Mesa). A non-nil
// error accompanies a Result whose Text is still the best rendering.
func (d *Decoder) Decode(code []byte) (Result, error) {
	var buf [MaxTextBytes]byte
	out, n, err := d.AppendDecode(buf[:0], code)
	return Result{Text: string(out), Len: n}, err
}

// AppendDecode is Decode appending the text to dst, without allocating when
// dst has room for MaxTextBytes.
func (d *Decoder) AppendDecode(dst, code []byte) ([]byte, int, error) {
	if len(code) == 0 {
		return dst, 0, ErrTruncated
	}
	var raw Word
	for i := 0; i < len(code) && i < MaxInstrBytes; i++ {
		raw[i>>3] |= uint64(code[i]) << (uint(i&7) * 8)
	}

	ins, length := d.match(raw)
	if ins == nil {
		n := min(2, len(code))
		return append(dst, "<unknown instr>"...), n, ErrUnknown
	}
	if length > len(code) {
		return append(dst, ins.Display...), len(code), ErrTruncated
	}
	r := raw.And(LowMask(length * 8))

	var err error
	start := len(dst)
	dst = append(dst, ins.Display...)
	first := true
	// sep writes the separator preceding an operand: Mesa pads the mnemonic to
	// 8 columns, then a space, then ", " between operands.
	sep := func() {
		if first {
			for len(dst)-start < 8 {
				dst = append(dst, ' ')
			}
			dst = append(dst, ' ')
			first = false
		} else {
			dst = append(dst, ',', ' ')
		}
	}

	for i := range ins.Dests {
		sep()
		var ok, present bool
		dst, present, ok = d.operand(dst, &ins.Dests[i], r)
		if !present {
			dst = append(dst, '_')
		}
		if !ok {
			err = ErrOperand
		}
	}
	for i := range ins.Sources {
		mark := len(dst)
		save := first
		sep()
		var ok, present bool
		dst, present, ok = d.operand(dst, &ins.Sources[i], r)
		if !present {
			dst, first = dst[:mark], save // a source that is "none" prints nothing
		}
		if !ok {
			err = ErrOperand
		}
	}
	for i := range ins.Immediates {
		im := &ins.Immediates[i]
		v := im.Bits.Extract(r)
		mark := len(dst)
		save := first
		sep()
		var present, ok bool
		dst, present, ok = d.appendValue(dst, v, im.Kind, im.Bits.Size())
		if !present {
			dst, first = dst[:mark], save
		}
		if !ok {
			err = ErrOperand
		}
	}
	for i := range ins.Modifiers {
		m := &ins.Modifiers[i]
		if m.Name == "length" {
			continue
		}
		v := m.Bits.Extract(r)
		mark := len(dst)
		save := first
		sep()
		var present, ok bool
		if m.Kind == "int" || d.enum(m.Kind) == nil {
			if v != 0 {
				dst = append(dst, m.Display...)
				present = true
			}
			ok = true
		} else {
			dst, present, ok = d.appendValue(dst, v, m.Kind, 0)
		}
		if !present {
			dst, first = dst[:mark], save
		}
		if !ok {
			err = ErrOperand
		}
	}

	if len(dst)-start > MaxTextBytes {
		dst, err = dst[:start+MaxTextBytes], ErrOperand // enforce the documented bound
	}
	if r.And(notWord(ins.Known)) != (Word{}) && err == nil {
		err = ErrUnknownBits
	}
	return dst, length, err
}

// match finds the first instruction whose pattern matches, in table order,
// and its length. The length bit is read from the unmasked word, as in Mesa.
func (d *Decoder) match(raw Word) (*Instruction, int) {
	for i := range d.isa.Instrs {
		ins := &d.isa.Instrs[i]
		length := ins.Length[0]
		if len(ins.Length) > 1 && raw.Bit(ins.LengthBit) {
			length = ins.Length[1]
		}
		if ins.Exact.Match(raw.And(LowMask(length * 8))) {
			return ins, length
		}
	}
	return nil, 0
}

func (d *Decoder) enum(kind string) *Enum {
	for i := range d.isa.Enums {
		if d.isa.Enums[i].Kind == kind {
			return &d.isa.Enums[i]
		}
	}
	return nil
}

// appendValue renders an immediate or enum-valued modifier: present is false
// for a default enum value (which prints nothing).
func (d *Decoder) appendValue(dst []byte, v uint64, kind string, size int) (out []byte, present, ok bool) {
	if e := d.enum(kind); e != nil {
		ev, found := e.Lookup(v)
		if !found {
			dst = append(dst, "unk"...)
			return strconv.AppendUint(dst, v, 10), true, false
		}
		if ev.Default || ev.Name == "" { // an empty <value/> has no text: Mesa prints nothing
			return dst, false, true
		}
		return append(dst, ev.Name...), true, true
	}
	if kind == "signed" {
		return strconv.AppendInt(dst, signExtend(v, size), 10), true, true
	}
	return strconv.AppendUint(dst, v, 10), true, true
}

func signExtend(v uint64, size int) int64 {
	if size <= 0 || size >= 64 {
		return int64(v)
	}
	sh := uint(64 - size)
	return int64(v<<sh) >> sh
}

// desc is the decoded meaning of an operand field.
type desc struct {
	kind                    string
	base                    uint64
	size16, size32, size64  bool
	abs, neg, sx, cache, lu bool
	hint                    uint64
	hasHint                 bool
	count                   int
	mask                    uint64
	hasMask, hasZX, zx      bool
	immSize                 int
}

// operand renders an operand field. present is false when the encoding says
// the operand is absent; ok is false when the field is not a valid encoding.
func (d *Decoder) operand(dst []byte, op *Operand, r Word) (out []byte, present, ok bool) {
	var enc *Encoding
	for i := range d.isa.Encodings {
		if d.isa.Encodings[i].Name == op.Kind {
			enc = &d.isa.Encodings[i]
			break
		}
	}
	if enc == nil {
		return dst, false, false
	}
	ds, found := fieldDesc(enc, Word{op.Bits.Extract(r), 0})
	if !found {
		return dst, false, false // Mesa's map_op falls through to None
	}
	return d.appendDesc(dst, &ds)
}

// fieldDesc interprets the value v of an operand field with enc: the first
// matching case wins; found is false when none does.
func fieldDesc(enc *Encoding, v Word) (ds desc, found bool) {
	var c *EncodingCase
	for i := range enc.Cases {
		if enc.Cases[i].Exact.Match(v) {
			c = &enc.Cases[i]
			break
		}
	}
	if c == nil {
		return desc{}, false
	}

	ds.count = 1
	if c.Kind != nil {
		ds.kind = c.Kind.Name
		if c.Kind.Kind == "signed" {
			ds.kind = "signed"
		}
		ds.base = c.Kind.Bits.Extract(v) << uint(c.Kind.Shift&63)
		ds.immSize = c.Kind.Bits.Size()
	}
	for i := range c.Modifiers {
		m := &c.Modifiers[i]
		x := m.Bits.Extract(v)
		switch m.Name {
		case "size16":
			ds.size16 = x != 0
		case "size32":
			ds.size32 = x != 0
		case "size64":
			ds.size64 = x != 0
		case "abs":
			ds.abs = x != 0
		case "neg":
			ds.neg = x != 0
		case "sx":
			ds.sx = x != 0
		case "cache":
			ds.cache = x != 0
		case "hint":
			ds.hint, ds.hasHint = x, true
		case "mask":
			ds.mask, ds.hasMask = x, true
		case "count":
			ds.count = int(x)
			if x == 0 {
				ds.count = 4 // gen-disasm.py:105: (bits) ?: 4
			}
		case "lu":
			ds.lu = x != 0
		case "zx":
			ds.hasZX, ds.zx = true, x != 0
		}
	}
	for _, p := range c.Properties {
		switch p.Name {
		case "size16":
			ds.size16 = p.Value != 0
		case "size32":
			ds.size32 = p.Value != 0
		case "size64":
			ds.size64 = p.Value != 0
		case "count":
			// Properties follow the modifiers in Mesa's designated
			// initializer, so a property replaces a mask's count.
			ds.count, ds.hasMask = p.Value, false
		}
	}
	return ds, true
}

// resolve derives what the printer shows from the raw modifiers: the number of
// registers, the width in bits, the hint flags, and whether the combination is
// valid.
func (ds *desc) resolve() (count, size int, cache, lu, ok bool) {
	ok = true
	if ds.hasZX {
		ds.sx = !ds.zx
	}
	// Mesa disasm-internal.h:85: count = MAX2(d.count, 1). The 0 -> 4 rule
	// belongs to the "count" modifier alone (gen-disasm.py:105), applied in
	// operand(); a mask of 0 therefore prints one register.
	count = ds.count
	if ds.hasMask {
		count = bits.OnesCount64(ds.mask)
	}
	count = max(count, 1)
	size = 16
	if ds.size64 {
		size = 64
	} else if ds.size32 {
		size = 32
	}

	// Mesa: hint 3 is "discard" (printed ^), 2 is "cache" ($), 1 is none.
	// The lu modifier ORs with hint 3 (disasm-internal.h:84), and both
	// print "^" (:94-95).
	cache, lu = ds.cache, ds.lu
	if ds.hasHint {
		switch ds.hint {
		case 3:
			lu = true
		case 2:
			cache = true
		case 1:
		default:
			ok = false // "# missing hint" in Mesa
		}
	}
	if lu && cache {
		ok = false
	}
	return count, size, cache, lu, ok
}

func (d *Decoder) appendDesc(dst []byte, ds *desc) ([]byte, bool, bool) {
	if ds.kind == "" {
		return dst, false, true
	}
	count, size, cache, lu, ok := ds.resolve()
	switch ds.kind {
	case "cf", "ts", "ss":
		dst = append(dst, ds.kind...)
		dst = strconv.AppendUint(dst, ds.base, 10)
	case "fimm":
		dst = AppendMinifloat(dst, uint8(ds.base))
	case "imm":
		dst = strconv.AppendUint(dst, ds.base, 10)
	case "signed":
		dst = strconv.AppendInt(dst, signExtend(ds.base, ds.immSize), 10)
	default:
		if lu {
			dst = append(dst, '^')
		}
		if cache {
			dst = append(dst, '$')
		}
		prefix := ds.kind[:1]
		if count > 16 { // unreachable with Mesa's tables; keeps output bounded
			count, ok = 16, false
		}
		for i := 0; i < count; i++ {
			if i > 0 {
				dst = append(dst, '_')
			}
			reg := ds.base + uint64(i*(size/16))
			whole, part := reg>>1, reg&1
			if size == 64 {
				dst = append(dst, 'd')
			}
			dst = append(dst, prefix...)
			dst = strconv.AppendUint(dst, whole, 10)
			if size == 16 {
				dst = append(dst, "lh"[part])
			} else if part != 0 {
				ok = false // a 32/64-bit register must be even
			}
		}
	}
	if ds.abs {
		dst = append(dst, ".abs"...)
	}
	if ds.neg {
		dst = append(dst, ".neg"...)
	}
	if ds.sx {
		dst = append(dst, ".sx"...)
	}
	return dst, true, ok
}

// AppendMinifloat renders AGX's 8-bit float immediate (1 sign, 3 exponent,
// 4 mantissa bits; exponent 0 is denormal) the way Python prints a float,
// so 0x80 is -0.0. The G15 decoder shares it.
func AppendMinifloat(dst []byte, n uint8) []byte {
	sign := 1.0
	if n&0x80 != 0 {
		sign = -1.0
	}
	e := int(n&0x70) >> 4
	f := float64(n & 0xF)
	var v float64
	if e == 0 {
		v = sign * f / 64.0
	} else {
		v = sign * (16 + f) * pow2(e-7)
	}
	start := len(dst)
	dst = strconv.AppendFloat(dst, v, 'f', -1, 64)
	for _, c := range dst[start:] {
		if c == '.' {
			return dst
		}
	}
	return append(dst, '.', '0')
}

func pow2(e int) float64 { // e in [-6, 0]
	return 1.0 / float64(uint(1)<<uint(-e))
}

// Validate checks a description: every bit range lies in [0, 128), fields
// fit 64 bits, enum and encoding references resolve, lengths are sane. The
// generator calls it before emitting a table.
func (a *ISA) Validate() error {
	seen := map[string]bool{}
	for _, e := range a.Encodings {
		if seen[e.Name] {
			return fmt.Errorf("isa: duplicate encoding %q", e.Name)
		}
		seen[e.Name] = true
		for _, c := range e.Cases {
			for _, m := range c.Modifiers {
				if err := m.Bits.Validate(); err != nil {
					return fmt.Errorf("encoding %s: modifier %s: %w", e.Name, m.Name, err)
				}
			}
			if c.Kind != nil {
				if err := c.Kind.Bits.Validate(); err != nil {
					return fmt.Errorf("encoding %s: %w", e.Name, err)
				}
			}
		}
	}
	names := map[string]bool{}
	for i := range a.Instrs {
		ins := &a.Instrs[i]
		if names[ins.Name] {
			return fmt.Errorf("isa: multiple instructions named %s", ins.Name)
		}
		names[ins.Name] = true
		if len(ins.Length) < 1 || len(ins.Length) > 2 {
			return fmt.Errorf("isa: %s: bad length list %v", ins.Name, ins.Length)
		}
		for _, l := range ins.Length {
			if l < 1 || l > MaxInstrBytes {
				return fmt.Errorf("isa: %s: length %d out of range", ins.Name, l)
			}
		}
		for _, op := range append(append([]Operand{}, ins.Dests...), ins.Sources...) {
			if !seen[op.Kind] {
				return fmt.Errorf("isa: %s: unknown encoding %q", ins.Name, op.Kind)
			}
			if err := op.Bits.Validate(); err != nil {
				return fmt.Errorf("isa: %s: %w", ins.Name, err)
			}
		}
		for _, im := range ins.Immediates {
			if err := im.Bits.Validate(); err != nil {
				return fmt.Errorf("isa: %s: %w", ins.Name, err)
			}
		}
		for _, m := range ins.Modifiers {
			if err := m.Bits.Validate(); err != nil {
				return fmt.Errorf("isa: %s: %w", ins.Name, err)
			}
		}
	}
	return nil
}
