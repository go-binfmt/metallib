// Package g13 decodes Apple G13 (M1) GPU machine code. The tables in
// tables_gen.go are generated from Mesa's AGX2.xml; see NOTICE.
package g13

//go:generate go run ../../internal/gen --xml AGX2.xml --pkg g13 -o tables_gen.go

import (
	"sync"

	"github.com/go-binfmt/metallib/isa"
)

var (
	once sync.Once
	dec  *isa.Decoder
)

// Decoder returns the shared G13 decoder.
func Decoder() *isa.Decoder {
	once.Do(func() {
		d, err := isa.New(description())
		if err != nil {
			panic("g13: invalid generated tables: " + err.Error())
		}
		dec = d
	})
	return dec
}

// Decode decodes the instruction at the start of code.
func Decode(code []byte) (isa.Result, error) { return Decoder().Decode(code) }
