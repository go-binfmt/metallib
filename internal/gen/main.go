// Command gen turns a Mesa-dialect AGX XML description into Go decode tables
// and assembler methods.
//
//	go run ./internal/gen --xml isa/g13/AGX2.xml --pkg g13 -o isa/g13/tables_gen.go
//	go run ./internal/gen --xml isa/g13/AGX2.xml --asm-out asm/g13_gen.go
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/go-hamadryad/hamadryad/cobra"
)

var osExit = os.Exit

// RootCmd returns the command line.
func RootCmd() *cobra.Command {
	var xmlPath, pkg, out, asmOut string
	cmd := &cobra.Command{
		Use:           "gen",
		Short:         "generate decode tables and assembler methods from an AGX XML description",
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if out == "" && asmOut == "" {
				return fmt.Errorf("nothing to write: give -o and/or --asm-out")
			}
			if out != "" && pkg == "" {
				return fmt.Errorf("-o needs --pkg")
			}
			f, err := os.Open(xmlPath)
			if err != nil {
				return err
			}
			defer f.Close()
			a, err := Parse(f)
			if err != nil {
				return err
			}
			if out != "" {
				src, err := Emit(a, pkg, filepath.Base(xmlPath))
				if err != nil {
					return err
				}
				if err := os.WriteFile(out, src, 0o644); err != nil {
					return err
				}
			}
			if asmOut != "" {
				src, err := EmitAsm(a, filepath.Base(xmlPath))
				if err != nil {
					return err
				}
				return os.WriteFile(asmOut, src, 0o644)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&xmlPath, "xml", "", "input XML description")
	cmd.Flags().StringVar(&pkg, "pkg", "", "output package name of the decode tables")
	cmd.Flags().StringVarP(&out, "output", "o", "", "output Go file for the decode tables")
	cmd.Flags().StringVar(&asmOut, "asm-out", "", "output Go file for the assembler methods (package asm)")
	_ = cmd.MarkFlagRequired("xml")
	return cmd
}

func main() {
	if err := RootCmd().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		osExit(1)
	}
}
