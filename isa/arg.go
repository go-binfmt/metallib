package isa

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

// Operand kinds of an Arg. They are the kinds the decoder renders.
const (
	KindReg     = "reg"     // r0, r1l, r2h, dr4, r0_r1_r2_r3
	KindUniform = "uniform" // u0, u1l, du4
	KindNum     = "num"     // a decimal number: unsigned or signed immediate
	KindFimm    = "fimm"    // an 8-bit minifloat immediate, printed as 0.0, 1.5, ...
	KindCF      = "cf"      // cf12
	KindTS      = "ts"      // ts3
	KindSS      = "ss"      // ss3
	KindBlank   = "blank"   // "_": an absent destination
	KindName    = "name"    // a modifier name: sat, auto_lod, ...
	KindBig     = "big"     // an integer literal outside int64: never encodable
)

// Arg flags: the decorations the listing prints around or after a register.
const (
	FlagAbs     uint8 = 1 << iota // ".abs"
	FlagNeg                       // ".neg"
	FlagSx                        // ".sx"
	FlagCache                     // "$" prefix
	FlagDiscard                   // "^" prefix (last use)
)

// Arg is one operand, immediate or modifier of an instruction, in the form the
// listing prints it. It is comparable and carries no pointers, so building
// and passing one does not allocate.
type Arg struct {
	Kind  string
	Num   uint64 // register index in half-registers; the value of a number; the byte of a minifloat
	Size  uint8  // register width in bits: 16, 32 or 64
	Count uint8  // registers in a group, at least 1
	Flags uint8
	Name  string // the token as written (ParseArg) or the modifier name (Mod)
}

// Reg is the 32-bit register rN.
func Reg(n int) Arg { return Arg{Kind: KindReg, Num: uint64(n) * 2, Size: 32, Count: 1} }

// RegLo is the low 16 bits of register rN (rNl).
func RegLo(n int) Arg { return Arg{Kind: KindReg, Num: uint64(n) * 2, Size: 16, Count: 1} }

// RegHi is the high 16 bits of register rN (rNh).
func RegHi(n int) Arg { return Arg{Kind: KindReg, Num: uint64(n)*2 + 1, Size: 16, Count: 1} }

// Reg64 is the 64-bit register pair drN.
func Reg64(n int) Arg { return Arg{Kind: KindReg, Num: uint64(n) * 2, Size: 64, Count: 1} }

// Regs is the group of count consecutive 32-bit registers starting at rN
// (r4_r5_r6_r7). A count outside 0..255 is clamped, not wrapped, so it still
// names no register group; like a negative register number, which the
// constructors keep as an out-of-range value, it is refused by Encode.
func Regs(n, count int) Arg {
	return Arg{Kind: KindReg, Num: uint64(n) * 2, Size: 32, Count: uint8(min(max(count, 0), 255))}
}

// Uni is the 32-bit uniform uN.
func Uni(n int) Arg { return Arg{Kind: KindUniform, Num: uint64(n) * 2, Size: 32, Count: 1} }

// UniLo is the low 16 bits of uniform uN.
func UniLo(n int) Arg { return Arg{Kind: KindUniform, Num: uint64(n) * 2, Size: 16, Count: 1} }

// UniHi is the high 16 bits of uniform uN.
func UniHi(n int) Arg { return Arg{Kind: KindUniform, Num: uint64(n)*2 + 1, Size: 16, Count: 1} }

// Uni64 is the 64-bit uniform pair duN.
func Uni64(n int) Arg { return Arg{Kind: KindUniform, Num: uint64(n) * 2, Size: 64, Count: 1} }

// Imm is a decimal immediate.
func Imm(v int64) Arg { return Arg{Kind: KindNum, Num: uint64(v)} }

// FImm is an 8-bit minifloat immediate given by its raw byte.
func FImm(raw uint8) Arg { return Arg{Kind: KindFimm, Num: uint64(raw)} }

// CF is the coefficient register cfN.
func CF(n int) Arg { return Arg{Kind: KindCF, Num: uint64(n)} }

// TS is the texture state tsN.
func TS(n int) Arg { return Arg{Kind: KindTS, Num: uint64(n)} }

// SS is the sampler state ssN.
func SS(n int) Arg { return Arg{Kind: KindSS, Num: uint64(n)} }

// Mod is a modifier, written as the listing does (sat, auto_lod, ...).
func Mod(name string) Arg { return Arg{Kind: KindName, Name: name} }

// Blank is the "_" that stands for an absent destination.
func Blank() Arg { return Arg{Kind: KindBlank, Name: "_"} }

// Abs returns a with the .abs flag.
func (a Arg) Abs() Arg { a.Flags |= FlagAbs; return a }

// Neg returns a with the .neg flag.
func (a Arg) Neg() Arg { a.Flags |= FlagNeg; return a }

// Sx returns a with the .sx flag.
func (a Arg) Sx() Arg { a.Flags |= FlagSx; return a }

// Cache returns a with the "$" cache hint.
func (a Arg) Cache() Arg { a.Flags |= FlagCache; return a }

// Discard returns a with the "^" last-use hint.
func (a Arg) Discard() Arg { a.Flags |= FlagDiscard; return a }

// key is the identity of an operand for table lookup: the token spelling is
// not part of it.
func (a Arg) key() Arg { a.Name = ""; return a }

// AppendText appends the listing spelling of a.
func (a Arg) AppendText(dst []byte) []byte {
	switch a.Kind {
	case KindBlank:
		return append(dst, '_')
	case KindName, KindBig:
		return append(dst, a.Name...)
	}
	switch a.Kind {
	case KindNum:
		dst = strconv.AppendInt(dst, int64(a.Num), 10)
	case KindFimm:
		dst = AppendMinifloat(dst, uint8(a.Num))
	case KindCF, KindTS, KindSS:
		dst = append(dst, a.Kind...)
		dst = strconv.AppendUint(dst, a.Num, 10)
	case KindReg, KindUniform:
		if a.Flags&FlagDiscard != 0 {
			dst = append(dst, '^')
		}
		if a.Flags&FlagCache != 0 {
			dst = append(dst, '$')
		}
		prefix := a.Kind[:1]
		step := uint64(max(a.Size, 16) / 16)
		for i := uint64(0); i < uint64(max(a.Count, 1)); i++ {
			if i > 0 {
				dst = append(dst, '_')
			}
			reg := a.Num + i*step
			if a.Size == 64 {
				dst = append(dst, 'd')
			}
			dst = append(dst, prefix...)
			dst = strconv.AppendUint(dst, reg>>1, 10)
			if a.Size == 16 {
				dst = append(dst, "lh"[reg&1])
			}
		}
	default: // the zero Arg or an unknown kind: only the spelling, if any
		dst = append(dst, a.Name...)
	}
	if a.Flags&FlagAbs != 0 {
		dst = append(dst, ".abs"...)
	}
	if a.Flags&FlagNeg != 0 {
		dst = append(dst, ".neg"...)
	}
	if a.Flags&FlagSx != 0 {
		dst = append(dst, ".sx"...)
	}
	return dst
}

// String is the listing spelling of a.
func (a Arg) String() string { return string(a.AppendText(nil)) }

// arg computes the Arg a field value stands for. present is false for the
// "none" case; ok is false when the decoder would flag the field as invalid.
func (ds *desc) arg() (a Arg, present, ok bool) {
	if ds.kind == "" {
		return Arg{}, false, true
	}
	count, size, cache, lu, ok := ds.resolve()
	switch ds.kind {
	case "cf", "ts", "ss":
		a = Arg{Kind: ds.kind, Num: ds.base}
	case "fimm":
		a = Arg{Kind: KindFimm, Num: uint64(uint8(ds.base))}
	case "imm":
		a = Arg{Kind: KindNum, Num: ds.base}
	case "signed":
		a = Arg{Kind: KindNum, Num: uint64(signExtend(ds.base, ds.immSize))}
	default:
		if count > 16 {
			count, ok = 16, false
		}
		a = Arg{Kind: ds.kind, Num: ds.base, Size: uint8(size), Count: uint8(count)}
		if lu {
			a.Flags |= FlagDiscard
		}
		if cache {
			a.Flags |= FlagCache
		}
		if size != 16 && ds.base&1 != 0 {
			ok = false
		}
	}
	if ds.abs {
		a.Flags |= FlagAbs
	}
	if ds.neg {
		a.Flags |= FlagNeg
	}
	if ds.sx {
		a.Flags |= FlagSx
	}
	return a, true, ok
}

// ErrSyntax reports text that is not a valid operand token.
var ErrSyntax = errors.New("isa: bad operand syntax")

// ParseArg parses one operand token as the listing prints it. A token that is
// none of the operand spellings is a modifier name; whether it is accepted is
// the encoder's business.
func ParseArg(tok string) (Arg, error) {
	if tok == "" {
		return Arg{}, fmt.Errorf("%w: empty token", ErrSyntax)
	}
	if tok == "_" {
		return Blank(), nil
	}
	s := tok
	var fl uint8
	for {
		switch {
		case strings.HasSuffix(s, ".abs"):
			fl |= FlagAbs
			s = s[:len(s)-4]
			continue
		case strings.HasSuffix(s, ".neg"):
			fl |= FlagNeg
			s = s[:len(s)-4]
			continue
		case strings.HasSuffix(s, ".sx"):
			fl |= FlagSx
			s = s[:len(s)-3]
			continue
		}
		break
	}
	for len(s) > 0 && (s[0] == '^' || s[0] == '$') {
		if s[0] == '^' {
			fl |= FlagDiscard
		} else {
			fl |= FlagCache
		}
		s = s[1:]
	}
	a, ok := parseBody(s)
	if !ok {
		if s == tok && isName(tok) {
			return Arg{Kind: KindName, Name: tok}, nil
		}
		return Arg{}, fmt.Errorf("%w: %q", ErrSyntax, tok)
	}
	a.Flags |= fl
	a.Name = tok
	return a, nil
}

func isName(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == ' ' && i > 0 && i < len(s)-1 && allDigits(s[i+1:]) {
			continue // "lsl 2": a modifier name may end in " <digits>"
		}
		if c != '_' && (c < '0' || c > '9') && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') {
			return false
		}
	}
	return s != ""
}

// parseBody parses a number, minifloat, cf/ts/ss or register group, without
// flags.
func parseBody(s string) (Arg, bool) {
	if s == "" {
		return Arg{}, false
	}
	if c := s[0]; c == '-' || (c >= '0' && c <= '9') {
		if strings.IndexByte(s, '.') >= 0 {
			var buf [32]byte
			for n := 0; n < 256; n++ {
				if string(AppendMinifloat(buf[:0], uint8(n))) == s {
					return FImm(uint8(n)), true
				}
			}
			return Arg{}, false
		}
		v, st := parseDecimal(s)
		switch st {
		case decOK:
			return Imm(v), true
		case decBig:
			return Arg{Kind: KindBig}, true
		}
		return Arg{}, false
	}
	for _, k := range [...]string{"cf", "ts", "ss"} {
		if strings.HasPrefix(s, k) {
			if v, ok := parseUint(s[len(k):]); ok {
				return Arg{Kind: k, Num: v}, true
			}
		}
	}
	return parseRegs(s)
}

const (
	decOK  = iota // an integer that fits int64
	decNot        // not an integer literal
	decBig        // an integer literal outside int64
)

// parseDecimal reads an optionally negative decimal literal. It is
// strconv.ParseInt without the error value, which allocates on every token
// that is not a number ("2d", "xyzw"), and it tells an overflow from a
// non-number.
func parseDecimal(s string) (int64, int) {
	neg := s != "" && s[0] == '-'
	if neg {
		s = s[1:]
	}
	if s == "" {
		return 0, decNot
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, decNot
		}
	}
	var u uint64
	limit := uint64(1)<<63 - 1
	if neg {
		limit++
	}
	for i := 0; i < len(s); i++ {
		d := uint64(s[i] - '0')
		if u > (limit-d)/10 {
			return 0, decBig
		}
		u = u*10 + d
	}
	if neg {
		return -int64(u), decOK
	}
	return int64(u), decOK
}

func parseUint(s string) (uint64, bool) {
	if s == "" || len(s) > 9 {
		return 0, false
	}
	var v uint64
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
		v = v*10 + uint64(s[i]-'0')
	}
	return v, true
}

// parseRegs parses [d]<r|u>N[l|h] items joined by '_'.
func parseRegs(s string) (Arg, bool) {
	var a Arg
	for i := 0; s != ""; i++ {
		item, rest, sep := strings.Cut(s, "_")
		if sep && rest == "" {
			return Arg{}, false // "r0_": a trailing separator names no register
		}
		s = rest
		size := uint8(32)
		if strings.HasPrefix(item, "d") {
			size, item = 64, item[1:]
		}
		if item == "" {
			return Arg{}, false
		}
		var kind string
		switch item[0] {
		case 'r':
			kind = KindReg
		case 'u':
			kind = KindUniform
		default:
			return Arg{}, false
		}
		item = item[1:]
		part := uint64(0)
		if n := len(item); n > 0 && (item[n-1] == 'l' || item[n-1] == 'h') {
			if size == 64 {
				return Arg{}, false
			}
			size = 16
			if item[n-1] == 'h' {
				part = 1
			}
			item = item[:n-1]
		}
		whole, ok := parseUint(item)
		if !ok {
			return Arg{}, false
		}
		reg := whole*2 + part
		if i == 0 {
			a = Arg{Kind: kind, Num: reg, Size: size, Count: 1}
			continue
		}
		step := uint64(a.Size / 16)
		if kind != a.Kind || size != a.Size || reg != a.Num+uint64(i)*step || i >= 16 {
			return Arg{}, false
		}
		a.Count++
	}
	return a, a.Count > 0
}

// MaxArgs bounds the operands of one instruction line.
const MaxArgs = 32

// ParseLine splits an assembly line "mnemonic op, op, ..." into the mnemonic
// and its operand tokens, parsed into buf (which is reused when it has room).
func ParseLine(line string, buf []Arg) (mnemonic string, args []Arg, err error) {
	line = strings.TrimSpace(line)
	if line == "" {
		return "", buf[:0], fmt.Errorf("%w: empty line", ErrSyntax)
	}
	// The mnemonic ends at the first blank of any kind (space, tab, ...).
	end := strings.IndexFunc(line, unicode.IsSpace)
	mnemonic, rest := line, ""
	if end >= 0 {
		mnemonic, rest = line[:end], line[end:]
	}
	args = buf[:0]
	rest = strings.TrimSpace(rest)
	for rest != "" {
		var tok string
		tok, rest, _ = strings.Cut(rest, ",")
		a, perr := ParseArg(strings.TrimSpace(tok))
		if perr != nil {
			return mnemonic, args, perr
		}
		if len(args) == MaxArgs {
			return mnemonic, args, fmt.Errorf("%w: more than %d operands", ErrSyntax, MaxArgs)
		}
		args = append(args, a)
	}
	return mnemonic, args, nil
}

// allDigits reports whether s is a non-empty run of decimal digits.
func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
