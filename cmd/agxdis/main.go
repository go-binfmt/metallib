// Command agxdis disassembles Apple G13 (M1) GPU machine code given as raw
// bytes or as hexadecimal text. It does not read Metal archives.
//
// The listing layout follows dougallj/applegpu (BSD-3-Clause, Copyright (c)
// 2021 Dougall Johnson), whose notice is in NOTICE; the instruction tables
// come from Mesa (MIT, Copyright 2025 Valve Corporation).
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
hexadecimal text given with --hex. Decoding stops after a trap instruction;
bytes that follow it are not disassembled and make the exit status non-zero
(the count goes to standard error). An unknown, truncated or not fully
understood instruction also makes the exit status non-zero.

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
func disassemble(out io.Writer, code []byte) (err error) {
	w := bufio.NewWriter(out)
	defer func() { // every exit path flushes; a flush failure is not lost
		if ferr := w.Flush(); err == nil {
			err = ferr
		}
	}()
	dec := g13.Decoder()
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
		if string(text) == "trap" {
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
