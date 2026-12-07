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
// sub-slices of the input, never copies; symbol names are copied. Slices of a
// fat file may alias the same input bytes, so the section and symbol counts
// and Limits.MaxOutput (section bytes, symbol-name bytes and the Slice,
// Section and Symbol records themselves) are archive-wide budgets, charged
// before each allocation.
//
// # Policy on malformed content
//
// A malformed symbol (name offset outside the string table, unterminated or
// over-long name) refuses the whole archive. The reference extractor skips
// such a symbol; this parser does not, because a caller that gets an archive
// back may treat its function list as complete, and a silently missing
// function is worse than a refusal. A fat file with no GPU slice parses
// (Slices lists them with Parsed false); a thin non-GPU Mach-O is ErrNotGPU.
// Two sections of one slice with the same segment and name are ErrFormat:
// sections are looked up by that pair, so a duplicate would be unreachable.
// Functions selects a section's symbols by their section number (n_sect),
// whereas the reference extractor selects by address alone: a symbol whose
// n_sect names another section, or none (n_sect 0, as for absolute symbols), is
// not listed here although the extractor would list it.
//
// # Fixtures
//
// No real archive exists yet (producing one needs the MTLBinaryArchive
// binding, a later go-macos/metal step). The tests and the fuzz seeds are
// built by hand from the documented layout above, so they prove the parser
// agrees with this description, not with a file Apple's tools wrote.
package archive
