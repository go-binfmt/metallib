package g15

import (
	"errors"
	"strconv"
	"strings"

	"github.com/go-macos/metallib/isa"
)

// MaxInstrBytes is the longest instruction the length rules can report.
const MaxInstrBytes = 20

// Errors reported by Decode. The three isa errors are shared with the G13
// decoder; the other three are G15 specific. Every error comes with a
// Result that still consumes at least one byte.
var (
	ErrTruncated   = isa.ErrTruncated   // code ends inside the instruction
	ErrUnknownBits = isa.ErrUnknownBits // bits set that the descriptor does not name
	ErrOperand     = isa.ErrOperand     // an operand encoding upstream rejects

	// ErrUnknownOpcode: the opcode is not in the upstream length table, so
	// not even the length is known.
	ErrUnknownOpcode = errors.New("g15: unknown opcode for G15")
	// ErrUnsupported: the length is known but the instruction is outside the
	// decoded subset (imadd, imsub, iadd, isub, ffma).
	ErrUnsupported = errors.New("g15: unknown opcode for G15: length known, instruction not decoded")
	// ErrLengthMismatch: the encoding matched one of the decoded forms but
	// the length rules disagree with the size of that form.
	ErrLengthMismatch = errors.New("g15: length rules disagree with the matched encoding")
)

// Decode decodes the instruction at the start of code.
func Decode(code []byte) (isa.Result, error) {
	var buf [isa.MaxTextBytes]byte
	out, n, err := Decoder().AppendDecode(buf[:0], code)
	return isa.Result{Text: string(out), Len: n}, err
}

// Dec is the G15 decoder. It has no state; the type exists so that callers
// can treat G13 and G15 alike.
type Dec struct{}

// Decoder returns the G15 decoder.
func Decoder() Dec { return Dec{} }

const (
	textUnknown     = "<unknown instr>"
	textUnsupported = "<unsupported instr>"
	textTruncated   = "<truncated>"
	textBadOperand  = "<bad operand>"
)

// AppendDecode appends the text of the instruction at the start of code to
// dst and returns it with the number of bytes consumed. The count is in
// [1, len(code)] whenever code is not empty, whatever the error, so a
// caller always makes progress. The text is at most isa.MaxTextBytes.
func (d Dec) AppendDecode(dst, code []byte) ([]byte, int, error) {
	start := len(dst)
	dst, n, err := d.appendDecode(dst, code)
	if len(dst)-start > maxText {
		dst, err = dst[:start+maxText], ErrOperand // enforce the documented bound, as g13 does
	}
	return dst, n, err
}

// maxText is the bound on the text of one instruction. It is a variable only
// so that a test can lower it to force the path; nothing decoded today comes
// near isa.MaxTextBytes.
var maxText = isa.MaxTextBytes

func (Dec) appendDecode(dst, code []byte) ([]byte, int, error) {
	if len(code) == 0 {
		return dst, 0, ErrTruncated
	}
	size, err := Length(code)
	if err != nil {
		return append(dst, textTruncated...), len(code), err
	}
	if size == 0 {
		return append(dst, textUnknown...), min(2, len(code)), ErrUnknownOpcode
	}
	if len(code) < size {
		return append(dst, textTruncated...), len(code), ErrTruncated
	}
	text, err := decodeSized(code[:size], size)
	switch err {
	case nil, ErrUnknownBits:
		return append(dst, text...), size, err
	case ErrUnsupported:
		return append(dst, textUnsupported...), size, err
	case ErrOperand:
		return append(dst, textBadOperand...), size, err
	}
	return append(dst, textUnknown...), size, err
}

// decodeSized decodes code, which holds exactly size bytes, the length the
// rules report.
func decodeSized(code []byte, size int) (string, error) {
	r := &reader{b: code}
	var (
		mnem string
		ops  []string
		want int
		err  error
	)
	switch {
	case r.peek(0, 7) == 0x1f && r.peek(18, 1) == 1:
		if r.peek(8, 1) == 1 {
			want = 10
			if size == want {
				mnem, ops, err = decodeIAdd(r)
			}
		} else {
			want = 12
			if size == want {
				mnem, ops, err = decodeIMAdd(r)
			}
		}
	case code[0]&7 == 1:
		want = ffmaSize(r)
		if want == 0 {
			return "", ErrUnsupported
		}
		if size == want {
			mnem, ops, err = decodeFFMA(r, size)
		}
	default:
		return "", ErrUnsupported
	}
	if want != size {
		return "", ErrLengthMismatch
	}
	if errors.Is(err, errNoForm) {
		return "", ErrUnsupported
	}
	if err != nil {
		return "", err
	}
	if r.leftover() {
		mnem += ".todo"
		err = ErrUnknownBits
	}
	var sb strings.Builder
	sb.Grow(96) // one allocation instead of a doubling series
	sb.WriteString(mnem)
	for sb.Len() < 16 {
		sb.WriteByte(' ')
	}
	sb.WriteByte(' ')
	first := true
	for _, o := range ops {
		if o == "" {
			continue
		}
		if !first {
			sb.WriteString(", ")
		}
		first = false
		sb.WriteString(o)
	}
	// A mnemonic, six operands and their flags stay far below
	// isa.MaxTextBytes; FuzzDecode asserts it.
	return sb.String(), err
}

// errNoForm marks an instruction whose constant bits match none of the
// decoded forms of its family.
var errNoForm = errors.New("g15: no decoded form")

// reader extracts bit fields from little-endian instruction bytes and
// remembers which bits some field consumed, so that bits nothing names can
// be reported (upstream appends ".todo" to the mnemonic then).
type reader struct {
	b    []byte
	used [(MaxInstrBytes*8 + 63) / 64]uint64
}

// peek reads n bits at off without marking them used.
func (r *reader) peek(off, n int) uint64 {
	var v uint64
	for i := 0; i < n; i++ {
		p := off + i
		if p>>3 >= len(r.b) {
			return 0
		}
		v |= uint64(r.b[p>>3]>>(p&7)&1) << i
	}
	return v
}

// bits reads n bits at off and marks them used. An offset of 0 means the
// field is absent from the descriptor: it reads as 0 and marks nothing.
// (No field of any decoded form starts at bit 0; the opcode does.) Bits
// past the end of the instruction read as 0, as upstream masks an
// instruction to its size before it extracts fields.
func (r *reader) bits(off, n int) uint64 {
	if off == 0 {
		return 0
	}
	r.mark(off, n)
	return r.peek(off, n)
}

// mark marks n constant bits at off as used.
func (r *reader) mark(off, n int) {
	for i := 0; i < n; i++ {
		p := off + i
		if p>>3 < len(r.b) {
			r.used[p>>6] |= 1 << (p & 63)
		}
	}
}

// leftover reports whether a set bit is named by no constant or field.
func (r *reader) leftover() bool {
	for i := 0; i < len(r.b)*8; i++ {
		if r.used[i>>6]&(1<<(i&63)) == 0 && r.b[i>>3]>>(i&7)&1 != 0 {
			return true
		}
	}
	return false
}

// regName renders a register. kind is "r", "u" or "st"; size is 0 (16 bit),
// 1 (32 bit) or 2 (64 bit) and selects how value is split.
func regName(kind string, size int, value uint64, f flagSet) (string, error) {
	if kind == "st" && size == 3 {
		size = 2 // upstream decodes every stack size past 32 bits as StackReg64
	}
	switch size {
	case 0, 1:
		return reg(kind, size == 1, value, f), nil
	case 2:
		var buf [48]byte
		n := value >> 1
		b := strconv.AppendUint(append(buf[:0], kind...), n, 10)
		b = strconv.AppendUint(append(append(b, '_'), kind...), n+1, 10)
		return string(appendFlags(b, f)), nil
	}
	return "", ErrOperand
}

// reg renders a 16 bit (lh suffix) or 32 bit register; it cannot fail. It
// builds the text in a stack buffer, so it allocates once, for the string.
func reg(kind string, wide bool, value uint64, f flagSet) string {
	var buf [32]byte
	b := strconv.AppendUint(append(buf[:0], kind...), value>>1, 10)
	if !wide {
		b = append(b, "lh"[value&1])
	}
	return string(appendFlags(b, f))
}

// flagSet is the set of suffixes a register operand carries. They print in
// bit order, which is the order the upstream operands print them in.
type flagSet uint8

const (
	fCache flagSet = 1 << iota
	fDiscard
	fSX
	fBFloat
	fAbs
	fNeg
)

var flagNames = [...]string{"cache", "discard", "sx", "bfloat", "abs", "neg"}

func appendFlags(b []byte, f flagSet) []byte {
	for i, name := range flagNames {
		if f&(1<<i) != 0 {
			b = append(append(b, '.'), name...)
		}
	}
	return b
}

// floatImmediate renders decode_float_immediate of the upstream sources:
// an 8-bit minifloat, printed the way Python prints a float.
func floatImmediate(n uint64) string {
	return string(isa.AppendMinifloat(nil, uint8(n)))
}

func waitText(value uint64) string {
	if value == 0 {
		return ""
	}
	s := "wait "
	for i := 0; i < 6; i++ {
		if value&(1<<i) != 0 {
			s += strconv.Itoa(i)
		}
	}
	return s
}

// waitMask is WaitDesc with a hi offset: two three bit halves at lo and hi
// (a six bit mask when hi is lo+3).
func (r *reader) waitMask(lo, hi int) string {
	return waitText(r.bits(lo, 3) | r.bits(hi, 3)<<3)
}

// waitCount is WaitDesc without hi: a three bit count N meaning bit N-1.
func (r *reader) waitCount(lo int) string {
	v := r.bits(lo, 3)
	if v != 0 {
		v = 1 << (v - 1)
	}
	return waitText(v)
}

func groupText(value uint64, enabled bool) string {
	if value == 0 && !enabled {
		return ""
	}
	return "group " + strconv.FormatUint(value, 10)
}

// qSuffix is the iadd/imadd suffix rule: .sat, then .first when neither
// q bit is set, else the q bit that differs.
func qSuffix(sat bool, q1, q2 uint64) string {
	s := ""
	if sat {
		s += ".sat"
	}
	switch {
	case q1 == 0 && q2 == 0:
		s += ".first"
	case q1 != q2:
		if q1 != 0 {
			s += ".q1"
		}
		if q2 != 0 {
			s += ".q2"
		}
	}
	return s
}

// fixedDst is FixedDstDesc with the layout of the 'l' variant.
type fixedDst struct {
	r, s, sSize, t, k int
	crSetsX3          bool
}

func (d fixedDst) decode(r *reader) (string, error) {
	dl := r.bits(24, 1)
	dd := r.bits(25, 7)
	dc := r.bits(32, 1)
	dr := r.bits(d.r, 1)
	dx := r.bits(d.r+1, 7)
	dt := r.bits(d.t, 1)
	dk := r.bits(d.k, 1)
	ds := int(r.bits(d.s, d.sSize))
	value := dl | dd<<1 | dx<<10
	uniform := dr == 0
	switch {
	case dt == 0: // texture coordinate or stack
		value |= dc << 8
		if !uniform {
			value |= 1 << 9
		}
		if dk == 0 {
			return regName("st", ds, value, 0)
		}
		if d.crSetsX3 {
			if value&(1<<13) == 0 {
				return "", ErrOperand
			}
			value &^= 1 << 13
		}
		return "cr" + strconv.FormatUint(value>>1, 10), nil
	case uniform:
		value |= dc << 8
		return regName("u", ds, value, 0)
	}
	if dc != 0 {
		return regName("r", ds, value, fCache)
	}
	return regName("r", ds, value, 0)
}

// fixedSrc is FixedSrcDesc (NewALUSrcDesc: the sign-extend bit follows r).
type fixedSrc struct {
	bit, s, sSize, d, r int
}

// decode renders a source whose size field is two bits wide, so value 3 is
// an operand error.
func (a fixedSrc) decode(r *reader) (string, error) {
	imm, kind, xs, value, flags := a.fields(r)
	if imm != "" {
		return imm, nil
	}
	return regName(kind, xs, value, flags)
}

// decode32 renders a source whose size field is one bit wide: it has no
// error to report.
func (a fixedSrc) decode32(r *reader) string {
	imm, kind, xs, value, flags := a.fields(r)
	if imm != "" {
		return imm
	}
	return reg(kind, xs == 1, value, flags)
}

// fields extracts a source: either an immediate's text, or the register
// kind, size field, number and flags.
func (a fixedSrc) fields(r *reader) (imm, kind string, xs int, value uint64, flags flagSet) {
	xl := r.bits(a.bit, 1)
	x := r.bits(a.bit+1, 7)
	xc := r.bits(a.bit+8, 1)
	xs = int(r.bits(a.s, a.sSize))
	xr := r.bits(a.r, 1)
	xd := r.bits(a.d, 1)
	sx := r.bits(a.r+1, 1)
	value = xl | x<<1
	if xr != 0 {
		if xc != 0 {
			flags |= fCache
		}
		if xd != 0 {
			flags |= fDiscard
		}
	} else {
		value |= xc << 8
		if xd == 0 {
			return strconv.FormatUint(value&0xff, 10), "", 0, 0, 0
		}
	}
	kind = "r"
	if xr == 0 {
		kind = "u"
	}
	if sx != 0 {
		flags |= fSX
	}
	return "", kind, xs, value, flags
}

func decodeIAdd(r *reader) (string, []string, error) {
	var is64, shifted bool
	switch {
	case r.peek(60, 1) == 0 && r.peek(64, 1) == 1:
	case r.peek(60, 1) == 0:
		shifted = true
	case r.peek(59, 2) == 2:
		is64 = true
	default:
		return "", nil, errNoForm
	}
	r.mark(0, 7)
	r.mark(8, 1)
	r.mark(18, 1)
	p := r.bits(7, 1)
	q1, q2 := r.bits(20, 1), r.bits(22, 1)
	d, err := fixedDst{r: 33, s: 59, sSize: 2, t: 68, k: 71, crSetsX3: true}.decode(r)
	if err != nil {
		return "", nil, err
	}
	sSize := 1
	if is64 {
		sSize = 2
		r.mark(59, 2)
	} else {
		r.mark(60, 1)
	}
	a, err := fixedSrc{bit: 41, s: 61, sSize: sSize, d: 65, r: 72}.decode(r)
	if err != nil {
		return "", nil, err
	}
	b, err := fixedSrc{bit: 50, s: 63, sSize: sSize, d: 66, r: 74}.decode(r)
	if err != nil {
		return "", nil, err
	}
	var sat bool
	var shift string
	if !is64 {
		r.mark(64, 1)
		if shifted {
			if s := r.bits(62, 1) | r.bits(76, 1)<<1; s != 0 {
				shift = "lsl " + strconv.FormatUint(s, 10)
			} else {
				shift = "lsl 4"
			}
		} else {
			sat = r.bits(62, 1) != 0
		}
	}
	dt := r.peek(68, 1)
	g := groupText(r.bits(67, 1)|r.bits(69, 2)<<1, dt == 0)
	w := r.waitMask(12, 15)
	mnem := "iadd"
	if p == 0 {
		mnem = "isub"
	}
	return mnem + qSuffix(sat, q1, q2), []string{d, a, b, shift, g, w}, nil
}

func decodeIMAdd(r *reader) (string, []string, error) {
	r.mark(0, 7)
	r.mark(8, 1)
	r.mark(18, 1)
	p := r.bits(7, 1)
	q1, q2 := r.bits(20, 1), r.bits(22, 1)
	sat := r.bits(87, 1) != 0
	d, err := fixedDst{r: 33, s: 68, sSize: 2, t: 77, k: 80}.decode(r)
	if err != nil {
		return "", nil, err
	}
	a := fixedSrc{bit: 41, s: 70, sSize: 1, d: 73, r: 81}.decode32(r)
	b := fixedSrc{bit: 50, s: 71, sSize: 1, d: 74, r: 83}.decode32(r)
	c := fixedSrc{bit: 59, s: 72, sSize: 1, d: 75, r: 85}.decode32(r)
	dt := r.peek(77, 1)
	g := groupText(r.bits(76, 1)|r.bits(78, 2)<<1, dt == 0)
	w := r.waitMask(12, 15)
	mnem := "imadd"
	if p == 0 {
		mnem = "imsub"
	}
	return mnem + qSuffix(sat, q1, q2), []string{d, a, b, c, g, w}, nil
}
