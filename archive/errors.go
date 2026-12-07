package archive

import (
	"errors"
	"fmt"
)

// Sentinels carried by every [*Error]; test with errors.Is.
var (
	// ErrTruncated: the input is too short for a structure it announces.
	ErrTruncated = errors.New("truncated")
	// ErrBounds: an offset, size or index points outside what contains it,
	// or an address computation overflows.
	ErrBounds = errors.New("out of bounds")
	// ErrLimit: a count or total size exceeds a [Limits] field.
	ErrLimit = errors.New("limit exceeded")
	// ErrMagic: the input starts with an unknown magic number.
	ErrMagic = errors.New("bad magic")
	// ErrUnsupported: a valid but unsupported variant (big-endian Mach-O).
	ErrUnsupported = errors.New("unsupported")
	// ErrFormat: a structurally inconsistent header or load command,
	// including zero-sized or looping load commands.
	ErrFormat = errors.New("malformed")
	// ErrNotGPU: a thin Mach-O whose cputype is not a GPU type.
	ErrNotGPU = errors.New("not a GPU binary")
	// ErrNotFound: the requested section does not exist.
	ErrNotFound = errors.New("not found")
)

// Error is the typed error returned by the parser.
type Error struct {
	Kind   error  // one of the Err* sentinels
	Detail string // what was being read
}

func (e *Error) Error() string { return "archive: " + e.Detail + ": " + e.Kind.Error() }

// Unwrap lets errors.Is match the sentinel.
func (e *Error) Unwrap() error { return e.Kind }

func fail(kind error, format string, args ...any) error {
	return &Error{Kind: kind, Detail: fmt.Sprintf(format, args...)}
}
