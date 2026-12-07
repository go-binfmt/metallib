// Command agxdis disassembles Apple G13 (M1) GPU machine code given as raw
// bytes or as hexadecimal text. It does not read Metal archives.
//
// The listing layout follows dougallj/applegpu (BSD-3-Clause, Copyright (c)
// 2021 Dougall Johnson), whose notice is in NOTICE; the instruction tables
// come from Mesa (MIT, Copyright 2025 Valve Corporation).
package main

import (
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/go-hamadryad/hamadryad/cobra"

	"github.com/go-binfmt/metallib/isa"
	"github.com/go-binfmt/metallib/isa/g13"
)

var osExit = os.Exit

// maxInput bounds what is read from a file or stdin.
const maxInput = 64 << 20

// RootCmd returns the command line.
func RootCmd() *cobra.Command {
	var hexText string
	cmd := &cobra.Command{
		Use:   "agxdis [flags] [FILE|-]",
		Short: "disassemble Apple G13 GPU machine code",
		Long: `Disassemble raw G13 machine code from FILE (or - for standard input), or
hexadecimal text given with --hex. Decoding stops after a trap instruction.

The listing layout follows dougallj/applegpu (BSD-3-Clause, Copyright (c) 2021
Dougall Johnson); the instruction tables come from Mesa (MIT, Copyright 2025
Valve Corporation). See NOTICE in the source repository.`,
		Args:         cobra.MaximumNArgs(1),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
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
			return disassemble(cmd.OutOrStdout(), code)
		},
	}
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
func disassemble(w io.Writer, code []byte) error {
	dec := g13.Decoder()
	var bad int
	var line []byte
	text := make([]byte, 0, isa.MaxTextBytes)
	for i := 0; i < len(code); {
		var n int
		var err error
		text, n, err = dec.AppendDecode(text[:0], code[i:])
		if err != nil {
			bad++
		}
		line = fmt.Appendf(line[:0], "%4x: %-20x %s\n", i, code[i:i+n], text)
		if _, werr := w.Write(line); werr != nil {
			return werr
		}
		if string(text) == "trap" || n == 0 {
			break
		}
		i += n
	}
	if bad > 0 {
		return fmt.Errorf("%d instruction(s) unknown, truncated or not fully understood", bad)
	}
	return nil
}

func main() {
	if err := RootCmd().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "agxdis:", err)
		osExit(1)
	}
}
