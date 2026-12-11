// Command agxas assembles Apple G13 (M1) GPU machine code from the listing
// syntax agxdis prints: agxdis -> agxas -> agxdis reproduces the listing.
//
// The instruction tables come from Mesa (MIT, Copyright 2025 Valve
// Corporation); the listing syntax follows dougallj/applegpu (BSD-3-Clause,
// Copyright (c) 2021 Dougall Johnson). See NOTICE in the source repository.
package main

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/go-hamadryad/hamadryad/cobra"

	"github.com/go-macos/metallib/asm"
)

var osExit = os.Exit

// maxInput bounds what is read from a file or stdin; maxLine bounds one line.
const maxLine = 1 << 20

// maxInput is a variable so that a test can lower it.
var maxInput = 64 << 20

// RootCmd returns the command line.
func RootCmd() *cobra.Command {
	var text, gen, outPath string
	var listing, asHex bool
	cmd := &cobra.Command{
		Use:   "agxas [flags] [FILE|-]",
		Short: "assemble Apple G13 (M1) GPU machine code from listing syntax",
		Long: `Assemble G13 machine code from FILE (or - for standard input), or from the
text given with --text (instructions separated by ';' or newlines). One
instruction per line, in the syntax agxdis prints ("imadd r0, r1, r2, r3");
blank lines and lines starting with '#' are ignored. With --listing each line
may carry the agxdis offset and hexadecimal bytes ("  10: 1e0542a6  imadd ..."),
which are dropped, so the output of agxdis can be fed back as it is.

The machine code goes to standard output as raw bytes (or with --hex as
hexadecimal text) or to the file given with -o. The first line that cannot be
assembled stops the run: the error names the line and nothing is written.
Only --gen g13 is supported.

The instruction tables come from Mesa (MIT, Copyright 2025 Valve Corporation).
See NOTICE in the source repository.`,
		Args:          cobra.MaximumNArgs(1),
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			var g asm.Gen
			switch gen {
			case "g13":
				g = asm.G13
			case "g15":
				g = asm.G15
			default:
				return fmt.Errorf("--gen: unknown generation %q (want g13)", gen)
			}
			a, err := asm.NewAssembler(g)
			if err != nil {
				return fmt.Errorf("--gen %s: %w", gen, err)
			}
			var src []byte
			switch {
			case text != "" && len(args) > 0:
				return errors.New("give either --text or a file, not both")
			case text != "":
				if len(text) > maxInput {
					return fmt.Errorf("--text larger than %d bytes", maxInput)
				}
				src = []byte(textSource(text))
			case len(args) == 1 && args[0] != "-":
				f, err := os.Open(args[0])
				if err != nil {
					return err
				}
				defer f.Close()
				if src, err = readAll(f); err != nil {
					return err
				}
			case len(args) == 1:
				if src, err = readAll(cmd.InOrStdin()); err != nil {
					return err
				}
			default:
				return errors.New("no input: give a file, - or --text")
			}
			if err := assemble(a, src, listing); err != nil {
				return err
			}
			code := a.Bytes()
			if asHex {
				code = append(hex.AppendEncode(nil, code), '\n')
			}
			if outPath != "" {
				return os.WriteFile(outPath, code, 0o644)
			}
			_, err = cmd.OutOrStdout().Write(code)
			return err
		},
	}
	cmd.Flags().StringVar(&gen, "gen", "g13", "GPU generation: g13 (M1)")
	cmd.Flags().StringVar(&text, "text", "", "assemble this text instead of a file")
	cmd.Flags().BoolVar(&listing, "listing", false, "lines carry the agxdis offset and bytes, which are dropped")
	cmd.Flags().BoolVar(&asHex, "hex", false, "write hexadecimal text instead of raw bytes")
	cmd.Flags().StringVarP(&outPath, "output", "o", "", "write to this file instead of standard output")
	return cmd
}

// textSource turns the --text value into lines: a '#' starts a comment that
// runs to the end of its line, ';' included, and what is left of each line is
// split at ';'.
func textSource(text string) string {
	var b strings.Builder
	for _, line := range strings.Split(text, "\n") {
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		b.WriteString(strings.ReplaceAll(line, ";", "\n"))
		b.WriteByte('\n')
	}
	return b.String()
}

func readAll(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, int64(maxInput)+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxInput {
		return nil, fmt.Errorf("input larger than %d bytes", maxInput)
	}
	return b, nil
}

// assemble appends every instruction of src to a.
func assemble(a *asm.Assembler, src []byte, listing bool) error {
	sc := bufio.NewScanner(bytes.NewReader(src))
	sc.Buffer(make([]byte, 0, 4096), maxLine)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' {
			continue
		}
		if listing {
			line = stripListing(line)
			if line == "" {
				continue
			}
		}
		if err := a.Asm(line); err != nil {
			return fmt.Errorf("line %d: %q: %w", n, line, err)
		}
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("reading input: %w", err)
	}
	return nil
}

// stripListing drops the "offset: bytes" prefix agxdis puts before the text.
// A line without it is returned as it is.
func stripListing(line string) string {
	line = strings.TrimLeft(line, " \t")
	i := 0
	for i < len(line) && isHex(line[i]) {
		i++
	}
	if i == 0 || i >= len(line) || line[i] != ':' {
		return line
	}
	rest := strings.TrimLeft(line[i+1:], " \t")
	j := 0
	for j < len(rest) && isHex(rest[j]) {
		j++
	}
	if j == 0 || j >= len(rest) || (rest[j] != ' ' && rest[j] != '\t') {
		return line // no byte column: not a listing line
	}
	return strings.TrimLeft(rest[j:], " \t")
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func main() {
	if err := RootCmd().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "agxas:", err)
		osExit(1)
	}
}
