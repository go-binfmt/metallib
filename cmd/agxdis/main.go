// Command agxdis disassembles Apple G13 (M1) GPU machine code, or with --gen
// g15 the publicly known subset of G15 (M3), given as raw bytes or as
// hexadecimal text. It does not read Metal archives.
//
// The listing layout follows dougallj/applegpu (BSD-3-Clause, Copyright (c)
// 2021 Dougall Johnson), whose notice is in NOTICE; the G13 instruction
// tables come from Mesa (MIT, Copyright 2025 Valve Corporation) and the G15
// encodings from TellowKrinkle/applegpu, branch M3 (BSD-3-Clause).
package main

import (
	"bufio"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/go-hamadryad/hamadryad/cobra"

	"github.com/go-macos/metallib/isa"
	"github.com/go-macos/metallib/isa/g13"
	"github.com/go-macos/metallib/isa/g15"
)

var osExit = os.Exit

// maxInput bounds what is read from a file or stdin.
const maxInput = 64 << 20

// RootCmd returns the command line.
func RootCmd() *cobra.Command {
	var hexText, gen string
	cmd := &cobra.Command{
		Use:   "agxdis [flags] [FILE|-]",
		Short: "disassemble Apple G13 (M1) or G15 (M3, a subset) GPU machine code",
		Long: `Disassemble raw G13 machine code from FILE (or - for standard input), or
hexadecimal text given with --hex. --gen g15 selects the M3 decoder, which
knows only imadd, imsub, iadd, isub and ffma (every other instruction is
listed as <unsupported instr> or <unknown instr>, with its length when known)
and has no trap handling. For g13, decoding stops after a trap instruction;
bytes that follow it are not disassembled and make the exit status non-zero
(the count goes to standard error). An unknown, truncated or not fully
understood instruction also makes the exit status non-zero.

The listing layout follows dougallj/applegpu (BSD-3-Clause, Copyright (c) 2021
Dougall Johnson); the instruction tables come from Mesa (MIT, Copyright 2025
Valve Corporation). See NOTICE in the source repository.`,
		Args:         cobra.MaximumNArgs(1),
		SilenceUsage: true,
		// main prints the error once; cobra would print it a second time.
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			dec, stopAtTrap, err := newDecoder(gen)
			if err != nil {
				return err
			}
			var code []byte
			switch {
			case hexText != "" && len(args) > 0:
				return errors.New("give either --hex or a file, not both")
			case hexText != "":
				c, err := hex.DecodeString(strings.Join(strings.Fields(hexText), ""))
				if err != nil {
					return fmt.Errorf("--hex: %w", err)
				}
				code = c
			case len(args) == 1 && args[0] != "-":
				f, err := os.Open(args[0])
				if err != nil {
					return err
				}
				defer f.Close()
				if code, err = readAll(f); err != nil {
					return err
				}
			case len(args) == 1:
				c, err := readAll(cmd.InOrStdin())
				if err != nil {
					return err
				}
				code = c
			default:
				return errors.New("no input: give a file, - or --hex")
			}
			return list(cmd.OutOrStdout(), code, dec, stopAtTrap)
		},
	}
	cmd.Flags().StringVar(&gen, "gen", "g13", "GPU generation: g13 (M1) or g15 (M3, a subset)")
	cmd.Flags().StringVar(&hexText, "hex", "", "disassemble this hexadecimal text instead of a file")
	return cmd
}

func readAll(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxInput+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxInput {
		return nil, fmt.Errorf("input larger than %d bytes", maxInput)
	}
	return b, nil
}

// disassemble prints one line per instruction, "offset: bytes  text", and
// reports whether anything could not be decoded.
func disassemble(out io.Writer, code []byte) error {
	return list(out, code, g13.Decoder(), true)
}

// decoder is what a GPU generation provides: g13.Dec and g15.Dec.
type decoder interface {
	AppendDecode(dst, code []byte) ([]byte, int, error)
}

// newDecoder returns the decoder of a generation and whether it stops the
// listing at a trap. Only G13 does: G15 has no decoded trap or stop (both
// are refused as unsupported), so its listing always runs to the end.
func newDecoder(gen string) (dec decoder, stopAtTrap bool, err error) {
	switch gen {
	case "g13":
		return g13.Decoder(), true, nil
	case "g15":
		return g15.Decoder(), false, nil
	}
	// The G13 decoder comes back with the error so that a caller that forgets
	// the error check still holds a usable decoder, never a nil interface.
	return g13.Decoder(), true, fmt.Errorf("--gen: unknown generation %q (want g13 or g15)", gen)
}

func list(out io.Writer, code []byte, dec decoder, stopAtTrap bool) (err error) {
	w := bufio.NewWriter(out)
	defer func() { // every exit path flushes; a flush failure is not lost
		if ferr := w.Flush(); err == nil {
			err = ferr
		}
	}()
	var bad, leftover int
	var line []byte
	text := make([]byte, 0, isa.MaxTextBytes)
	for i := 0; i < len(code); {
		var n int
		var derr error
		text, n, derr = dec.AppendDecode(text[:0], code[i:])
		if derr != nil {
			bad++
		}
		line = fmt.Appendf(line[:0], "%4x: %-20x %s\n", i, code[i:i+n], text)
		if _, werr := w.Write(line); werr != nil {
			return werr
		}
		i += n
		if stopAtTrap && string(text) == "trap" {
			leftover = len(code) - i
			break
		}
		if n == 0 {
			break
		}
	}
	if bad > 0 && leftover > 0 {
		return errors.Join(badErr(bad), leftoverErr(leftover))
	}
	if bad > 0 {
		return badErr(bad)
	}
	if leftover > 0 {
		return leftoverErr(leftover)
	}
	return nil
}

func badErr(n int) error {
	return fmt.Errorf("%d instruction(s) unknown, truncated or not fully understood", n)
}

func leftoverErr(n int) error {
	return fmt.Errorf("%d byte(s) after the trap were not disassembled", n)
}

func main() {
	if err := RootCmd().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "agxdis:", err)
		osExit(1)
	}
}
