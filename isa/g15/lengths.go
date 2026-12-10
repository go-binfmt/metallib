package g15

import "github.com/go-macos/metallib/isa"

// opLengths maps the 12-bit opcode of every instruction whose first byte
// has its low three bits set (the "op 7" space) to its length in bytes. It
// is a transcription of instruction_lengths in disassemble.py of
// TellowKrinkle/applegpu, branch M3, commit dc396ba (BSD-3-Clause, see
// NOTICE). The comments name what the upstream author observed; they are
// guesses, not documentation.
var opLengths = map[uint16]uint8{
	0x28f: 4,  // ret
	0x40f: 4,  // else
	0x48f: 4,  // while
	0x50f: 4,  // if
	0x407: 6,  // barrier
	0x157: 6,  // jmp_exec_none
	0x20f: 6,  // call register?
	0x2ef: 6,  // used in recursive functions
	0x58f: 6,  // break
	0x60f: 6,  // pop_exec
	0x287: 6,  // used by fragment shaders
	0x207: 6,  // used by fragment shaders
	0x007: 8,  // used in recursive functions
	0x417: 8,  // unpack unorm/snorm
	0x527: 8,  // popcount
	0x627: 8,  // unpack rgb10a2 rg11b10f rgb9e5
	0x7a7: 8,  // convert
	0x4a7: 8,  // bitrev
	0x5a7: 8,  // ffs
	0x657: 8,  // store vertex output
	0x037: 8,  // quad_and
	0x137: 8,  // quad_xor
	0x237: 8,  // quad_smin
	0x337: 8,  // quad_umin
	0x637: 8,  // quad_fadd
	0x0b7: 8,  // quad_or
	0x1b7: 8,  // quad_iadd
	0x2b7: 8,  // quad_smax
	0x3b7: 8,  // quad_umax
	0x6b7: 8,  // quad_fmul
	0x5b7: 8,  // quad_fmin
	0x7b7: 8,  // quad_fmax
	0x03f: 8,  // simd_and
	0x13f: 8,  // simd_xor
	0x23f: 8,  // simd_smin
	0x33f: 8,  // simd_umin
	0x63f: 8,  // simd_fadd
	0x0bf: 8,  // simd_or
	0x1bf: 8,  // simd_iadd
	0x2bf: 8,  // simd_smax
	0x3bf: 8,  // simd_umax
	0x6bf: 8,  // simd_fmul
	0x5bf: 8,  // simd_fmin
	0x7bf: 8,  // simd_fmax
	0x08f: 10, // call imm
	0x10f: 10, // jmp_exec_none
	0x00f: 10, // jmp_exec_any
	0x0ef: 10, // stack store?
	0x36f: 10, // used at beginning of recursive function
	0x727: 10, // unknown, appears in round implementation
	0x02f: 10, // floor/ceil/trunc/rint
	0x12f: 10, // sqrt
	0x22f: 10, // log2
	0x32f: 10, // sin_pt_1???
	0x19f: 10, // iadd
	0x497: 10, // pack unorm/snorm
	0x11f: 10, // isub
	0x327: 10, // ???
	0x427: 10, // ???
	0x1a7: 10, // asr
	0x3a7: 10, // asrh
	0x0af: 10, // rcp
	0x1af: 10, // rsqrt
	0x2af: 10, // exp2
	0x047: 10, // quad_shuffle
	0x147: 10, // quad_shuffle_up
	0x1c7: 10, // quad_shuffle_down
	0x0c7: 10, // quad_shuffle_xor
	0x447: 10, // simd_shuffle
	0x547: 10, // simd_shuffle_up
	0x5c7: 10, // simd_shuffle_down
	0x4c7: 10, // simd_shuffle_xor
	0x217: 10, // quad_ballot
	0x717: 10, // simd_ballot
	0x027: 12, // bfi
	0x127: 12, // extr
	0x227: 12, // shlhi
	0x09f: 12, // imadd
	0x01f: 12, // imsub
	0x0a7: 12, // bfeil
	0x2a7: 12, // shrhi
	0x42f: 12, // pow fixup?
	0x397: 12, // quad_ballot?
	0x797: 12, // simd_ballot?
	0x647: 12, // simd_shuffle_and_fill_up
	0x6c7: 12, // simd_shuffle_and_fill_down
	0x06f: 12, // stack load?
	0x517: 12, // ???
	0x117: 12, // Used for cube sampling
	0x6e7: 12, // used by fragment shaders
	0x2df: 14, // Used before calls to visible function tables
	0x067: 14, // device_load
	0x267: 14, // threadgroup_load
	0x6a7: 14, // pack rgb10a2 rg11b10f rgb9e5
	0x0e7: 14, // device_store
	0x2e7: 14, // threadgroup_store
	0x0d7: 16, // image_store
}

// Length returns the length in bytes of the instruction at the start of
// code, following instruction_length in the upstream disassembler. It
// returns 0 and a nil error when the opcode is not in the length table,
// and 0 and isa.ErrTruncated when code is too short to tell. The length
// of an instruction is not proof that it is decoded: see Decode.
func Length(code []byte) (int, error) {
	if len(code) == 0 {
		return 0, isa.ErrTruncated
	}
	// need reports whether code[i] exists.
	need := func(i int) bool { return i < len(code) }
	op := code[0] & 7
	switch op {
	case 0, 1: // fadd/fmul/ffma and friends
		if !need(2) {
			return 0, isa.ErrTruncated
		}
		if code[2]&4 == 0 {
			return 4, nil
		}
		if !need(4) {
			return 0, isa.ErrTruncated
		}
		if op == 1 && code[2]&3 == 1 && code[4]&2 == 2 {
			return 12, nil // upstream: "fmul is special???"
		}
		return 6 + 2*int(code[4]&3), nil
	case 2: // cmpsel
		if !need(2) {
			return 0, isa.ErrTruncated
		}
		if code[2]&1 == 0 {
			return 6, nil
		}
		if !need(4) {
			return 0, isa.ErrTruncated
		}
		switch {
		case code[4]&2 == 0:
			return 8, nil
		case code[4]&1 == 0:
			return 10, nil
		}
		return 14, nil
	case 3: // bitop
		if !need(2) {
			return 0, isa.ErrTruncated
		}
		if code[2]&6 != 6 {
			return 4, nil
		}
		return 10, nil
	case 4: // mov_imm, get_sr
		if !need(1) {
			return 0, isa.ErrTruncated
		}
		if code[1]&0x80 == 0 {
			return 2, nil
		}
		if !need(2) {
			return 0, isa.ErrTruncated
		}
		switch c := code[2] & 3; {
		case c == 0:
			return 4, nil
		case c < 3:
			return 8, nil
		}
		return 10, nil
	case 5: // texture load / sample
		if !need(9) {
			return 0, isa.ErrTruncated
		}
		if code[9]&2 == 0 {
			return 14, nil
		}
		return 20, nil
	case 6:
		if code[0]&8 != 0 {
			return 4, nil // stop
		}
		// Upstream slices code[2:8] and compares it to six fixed bytes; a
		// slice clipped by the end of the buffer simply does not match.
		if len(code) >= 8 && string(code[2:8]) == "\x06\x00\x06\x00\x06\x00" {
			return 8, nil // wait_long
		}
		return 2, nil // wait
	}
	if !need(1) {
		return 0, isa.ErrTruncated
	}
	key := uint16(code[0]) | uint16(code[1]&0xf)<<8
	return int(opLengths[key]), nil
}
