// Package g15 decodes the publicly known subset of the Apple M3 GPU (G15)
// instruction set.
//
// The encodings and the length table come from TellowKrinkle/applegpu,
// branch M3, commit dc396ba (BSD-3-Clause, Copyright (c) 2021 Dougall
// Johnson; see NOTICE and testdata/LICENSE-APPLEGPU-BSD3). Only what that
// source documents is decoded.
//
// # Covered
//
//   - Instruction length: the full upstream table of 97 opcodes plus the
//     rules for the two-, four- and eight-byte forms ([Length]).
//   - imadd and imsub (12 bytes).
//   - iadd and isub: 32-bit, shifted (lsl) and 64-bit (10 bytes).
//   - ffma, the fused floating-point multiply-add, in its 4, 6, 8, 10 and
//     12 byte forms. Upstream has no instruction named fmadd; ffma is the
//     fused one.
//
// # Refused
//
// Every other instruction is refused with a typed error, never guessed:
//
//   - [ErrUnknownOpcode]: the opcode is not in the length table, so even
//     the length is unknown. The decoder consumes two bytes.
//   - [ErrUnsupported]: the length is known but the instruction is outside
//     the subset above (loads, stores, moves, stop, wait, ...). The decoder
//     consumes the whole instruction and so can keep walking the stream.
//   - [ErrLengthMismatch]: the encoding matches a decoded form but the
//     length rules disagree with that form's size.
//   - [ErrTruncated], [ErrUnknownBits] and [ErrOperand] are aliases of the
//     errors of package isa, which the G13 decoder returns too.
//
// The cases in testdata/cases.txt are of two kinds. Three iadd lines are
// copied from upstream hardware tests. All the others are derived from the
// field descriptors by hand: they show the port is consistent with its
// source, not that it matches silicon.
package g15
