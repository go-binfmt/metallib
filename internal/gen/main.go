// Command gen turns a Mesa-dialect AGX XML description into Go decode tables.
//
//	go run ./internal/gen --xml isa/g13/AGX2.xml --pkg g13 -o isa/g13/tables_gen.go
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
	var xmlPath, pkg, out string
	cmd := &cobra.Command{
		Use:           "gen",
		Short:         "generate decode tables from an AGX XML description",
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			f, err := os.Open(xmlPath)
			if err != nil {
				return err
			}
			defer f.Close()
			a, err := Parse(f)
			if err != nil {
				return err
			}
			src, err := Emit(a, pkg, filepath.Base(xmlPath))
			if err != nil {
				return err
			}
			return os.WriteFile(out, src, 0o644)
		},
	}
	cmd.Flags().StringVar(&xmlPath, "xml", "", "input XML description")
	cmd.Flags().StringVar(&pkg, "pkg", "", "output package name")
	cmd.Flags().StringVarP(&out, "output", "o", "", "output Go file")
	for _, n := range []string{"xml", "pkg", "output"} {
		_ = cmd.MarkFlagRequired(n)
	}
	return cmd
}

func main() {
	if err := RootCmd().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		osExit(1)
	}
}
