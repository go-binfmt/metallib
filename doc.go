// Package metallib is the root of a pure-Go (CGO=0) reader for Metal binary
// archives and a disassembler for Apple GPU (AGX) machine code.
//
// The work will live in sub-packages (added by later pull requests): archive (the container), isa (the
// generation-neutral instruction model and generated decode tables) and
// cmd/agxdis (the command-line disassembler).
package metallib

// Module is the Go module path, exposed so that tools can name the project.
const Module = "github.com/go-binfmt/metallib"
