package g15

import "strconv"

// An offset of 0 means "absent" in the descriptors below: bits 0-2 are the
// opcode, so no operand field starts there.

// varDst is VariableDstDesc. The destination register number is spread
// over l, the base field at bit 4, x, h and j, lowest first.
type varDst struct {
	l, h, j, u, k, b int
}

func (d varDst) decode(r *reader) string {
	var value uint64
	shift := 0
	add := func(off, n int) {
		if off != 0 {
			value |= r.bits(off, n) << shift
			shift += n
		}
	}
	add(d.l, 1)
	add(4, 4)
	add(22, 2)
	add(d.h, 1)
	add(d.j, 4)
	if d.l == 0 {
		value <<= 1
	}
	size := r.bits(3, 1) != 0
	c := r.bits(21, 1) != 0
	u := r.bits(d.u, 1) != 0
	k := r.bits(d.k, 1) != 0
	bf := r.bits(d.b, 1) != 0
	wide := size && !bf
	var s string
	switch {
	case k:
		if u {
			value |= 1 << 15
		}
		if c {
			value |= 1 << 16
		}
		s = reg("st", wide, value)
	case u:
		if c {
			return "cr" + strconv.FormatUint(value>>1, 10)
		}
		s = reg("u", size, value)
	default:
		s = reg("r", wide, value)
	}
	if bf && !size {
		s += ".bfloat"
	}
	if c && !k {
		s += ".cache"
	}
	return s
}

// varSrc is VariableSrcDesc (float flavour). layout is 'A', 'B', 'C' or 0
// for a fully explicit descriptor.
type varSrc struct {
	layout                    byte
	bit                       int
	l, c, d, s, u, h, n, a, b int
	force32                   bool // FFMA4's B: 32 bit whatever Bs says
}

func (p varSrc) resolve() varSrc {
	if p.layout == 0 {
		return p
	}
	if p.c == 0 {
		p.c = p.bit + 6
	}
	def := func(v *int, x int) {
		if *v == 0 {
			*v = x
		}
	}
	switch p.layout {
	case 'A':
		def(&p.s, p.bit-1)
		def(&p.d, 19)
		def(&p.l, 51)
		def(&p.u, p.l+4)
		def(&p.h, p.l+5)
	case 'B':
		def(&p.s, p.bit-1)
		def(&p.d, 20)
		def(&p.l, 52)
		def(&p.u, p.l+5)
		def(&p.h, p.l+6)
	default:
		def(&p.l, p.bit-1)
		def(&p.d, p.bit-2)
		def(&p.h, p.bit-3)
		def(&p.u, p.bit-4)
		def(&p.n, p.bit-5)
		def(&p.a, p.bit-6)
	}
	return p
}

func (p varSrc) decode(r *reader) string {
	p = p.resolve()
	var value uint64
	if p.l != 0 {
		value = r.bits(p.l, 1) | r.bits(p.bit, 6)<<1
	} else {
		value = r.bits(p.bit, 6) << 1
	}
	h := r.bits(p.h, 1)
	c := r.bits(p.c, 1) != 0
	d := r.bits(p.d, 1) != 0
	size := true // no s field: 32 bit
	if p.s != 0 {
		size = r.bits(p.s, 1) != 0
	}
	if p.force32 {
		size = true
	}
	u := r.bits(p.u, 1) != 0
	n := r.bits(p.n, 1) != 0
	a := r.bits(p.a, 1) != 0
	bf := r.bits(p.b, 1) != 0
	var flags []string
	var s string
	if u {
		if d {
			value |= 1 << 7
		}
		value |= h << 8
		if c {
			return floatImmediate(value & 0xff)
		}
		s = reg("u", size, value)
	} else {
		value |= h << 7
		if c {
			flags = append(flags, "cache")
		}
		if d {
			flags = append(flags, "discard")
		}
		s = reg("r", size && !bf, value, flags...)
	}
	if bf && !size {
		s += ".bfloat"
	}
	if a {
		s += ".abs"
	}
	if n {
		s += ".neg"
	}
	return s
}

// ffmaSize returns the size of the ffma form whose constant bits match
// the instruction, or 0 when none does.
func ffmaSize(r *reader) int {
	switch {
	case r.peek(17, 1) == 1 && r.peek(18, 1) == 0:
		return 4
	case r.peek(16, 2) == 2 && r.peek(18, 1) == 1:
		switch r.peek(32, 2) {
		case 0:
			return 6
		case 1:
			return 8
		case 2:
			return 10
		}
		return 12
	}
	return 0
}

func decodeFFMA(r *reader, size int) (string, []string, error) {
	r.mark(0, 3)
	var (
		ops    []string
		sat    bool
		first  bool
		strs   [4]string
		decode = func(i int, f func(*reader) string) { strs[i] = f(r) }
	)
	switch size {
	case 4:
		r.mark(17, 2)
		z := r.bits(16, 1) != 0
		decode(0, varDst{}.decode)
		decode(1, varSrc{bit: 9, s: 8, c: 15, d: 19}.decode)
		decode(2, varSrc{bit: 25, s: 24, c: 31, d: 20, force32: z}.decode)
		// The destination doubles as an addend: position 2 with Z, else 3.
		if z {
			ops = []string{strs[0], strs[1], strs[0], strs[2]}
		} else {
			ops = []string{strs[0], strs[1], strs[2], strs[0]}
		}
	case 6:
		r.mark(16, 3)
		r.mark(32, 2)
		decode(0, varDst{l: 34}.decode)
		decode(1, varSrc{bit: 9, l: 35, s: 8, c: 15, d: 19}.decode)
		decode(2, varSrc{bit: 25, l: 36, h: 38, s: 24, c: 31, d: 20, u: 37}.decode)
		decode(3, varSrc{bit: 41, l: 40, c: 47, d: 39}.decode)
		ops = strs[:]
	case 8:
		r.mark(16, 3)
		r.mark(32, 2)
		decode(0, varDst{l: 50, h: 60, u: 54, k: 53}.decode)
		decode(1, varSrc{layout: 'A', bit: 9}.decode)
		decode(2, varSrc{layout: 'B', bit: 25, n: 59}.decode)
		decode(3, varSrc{layout: 'C', bit: 41, s: 49, b: 34}.decode)
		ops = append(strs[:], r.waitCount(61))
	default: // 10, 12
		r.mark(16, 3)
		r.mark(32, 2)
		decode(0, varDst{l: 50, h: 60, j: 66, u: 54, k: 53, b: 70}.decode)
		decode(1, varSrc{layout: 'A', bit: 9, a: 80, b: 71, n: 65}.decode)
		decode(2, varSrc{layout: 'B', bit: 25, a: 81, b: 72, n: 59}.decode)
		decode(3, varSrc{layout: 'C', bit: 41, s: 49, b: 34}.decode)
		enabled := r.peek(54, 1) == 1 && r.peek(21, 1) == 1 || r.peek(53, 1) == 1
		g := groupText(r.bits(74, 3), enabled)
		w := r.waitMask(61, 77)
		sat = r.bits(73, 1) != 0
		first = r.bits(88, 1) != 0
		ops = append(strs[:], g, w)
	}
	mnem := "ffma"
	if sat {
		mnem += ".sat"
	}
	if first {
		mnem += ".first"
	}
	return mnem, ops, nil
}
