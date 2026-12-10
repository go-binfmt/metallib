package g13

import (
	"sync"

	"github.com/go-macos/metallib/isa"
)

var (
	encOnce sync.Once
	enc     *isa.Encoder
)

// Encoder returns the shared G13 encoder, the inverse of Decoder.
func Encoder() *isa.Encoder {
	encOnce.Do(func() { enc = isa.NewEncoder(Decoder()) })
	return enc
}

// Assemble encodes one line in the listing syntax ("imadd r0, r1, r2, r3"),
// appending the bytes to dst.
func Assemble(dst []byte, line string) ([]byte, error) {
	var buf [isa.MaxArgs]isa.Arg
	m, args, err := isa.ParseLine(line, buf[:0])
	if err != nil {
		return dst, err
	}
	return Encoder().Encode(dst, m, args...)
}
