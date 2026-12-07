// Package archive parses a Metal binary-archive container: a fat header whose
// thin slices are 64-bit Mach-O images of the GPU (filetype MH_GPU_DYLIB or
// MH_GPU_EXECUTE), with their segments, sections and symbols.
//
// Layout, from the container description published with
// TellowKrinkle/applegpu (compiler_explorer_tools/metal-archive-extractor.cpp):
//
//   - fat header: magic 0xcbfebabe (fields little-endian) or its byte-swapped
//     form 0xbebafecb (fields big-endian), nfat_arch, then nfat_arch
//     fat_arch records (cputype, cpusubtype, offset, size, align);
//   - each slice is a little-endian MH_MAGIC_64 Mach-O; its cputype is
//     AppleGPU 0x1000013, AMD 0x1000014, Intel 0x1000015 or AIR64 0x1000017;
//   - LC_SEGMENT_64 carries the sections (__TEXT,__compute, __vertex,
//     __fragment, __text) and LC_SYMTAB the symbols (_agc.main,
//     _agc.main.constant_program);
//   - a function is the code from its symbol to the next symbol of the section,
//     with the trailing 08 00 trap padding trimmed.
//
// The CPU subtype is exposed raw: no generation mapping is attempted yet.
//
// The structures are declared here from that layout; no Apple header is
// vendored. A thin Mach-O without a fat header is accepted too.
//
// # Untrusted input
//
// Every count, offset and size read from the file is checked before use, in
// uint64 arithmetic so that 32-bit builds cannot wrap. Counts and sizes are
// capped by [Limits]; every refusal is an [*Error] wrapping one of the Err*
// sentinels, so callers use errors.Is. Sections and function code are
// sub-slices of the input, never copies; only symbol names are copied, and
// they are charged against Limits.MaxOutput.
//
// # Fixtures
//
// No real archive exists yet (producing one needs the MTLBinaryArchive
// binding, a later go-macos/metal step). The tests and the fuzz seeds are
// built by hand from the documented layout above, so they prove the parser
// agrees with this description, not with a file Apple's tools wrote.
package archive
