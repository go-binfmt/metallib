# metallib

Pure-Go (CGO=0) reader for Metal binary archives and disassembler for Apple
GPU (AGX) machine code, aiming at every M-series generation.

First consumer: [go-blas/ozakimetal#8](https://github.com/go-blas/ozakimetal/issues/8).

## Install

```sh
go get github.com/go-macos/metallib@latest
```

The module moved from `github.com/go-binfmt/metallib` (v0.1.0) to
`github.com/go-macos/metallib` (v0.2.0 onwards): update your imports.

## Status

Early (milestone 1). v0.1.0 was released under `github.com/go-binfmt/metallib`;
v0.2.0 is the first release under `github.com/go-macos/metallib`.

The `archive` reader has been tested only on hand-built fixtures, not on a
real Xcode-produced `.metallib`. For AIR it recognises the AIR64 cputype and
does not parse the bitcode.

| Piece | State |
|---|---|
| `archive`: Metal binary-archive container (fat header, Mach-O GPU slices, sections, symbols) | implemented (PR 2): bounded parser, fuzz target; hand-built fixtures only |
| `isa` + generator: G13 (M1) decode tables from Mesa's `AGX2.xml`, checked against its 555 golden cases | done (555/555), PR 3 |
| `cmd/agxdis`: command-line disassembler (raw bytes or `--hex`; `--gen g13\|g15`, default g13) | done, PR 3; `--gen` in PR 4 |
| `isa/g15`: G15 (M3) subset: the 97-opcode length table, `imadd`/`imsub`, `iadd`/`isub` (32-bit, shifted, 64-bit), `ffma` | done, PR 4 |
| G14 (M2), G16 (M4) | research: no public ISA description for G16 |

G13 is covered by two independent public descriptions (Mesa and dougallj).
G15 coverage is partial and comes from a single source. `isa/g15` decodes
only the instructions listed above; every other opcode is refused with a typed
error (`ErrUnsupported` when its length is known, `ErrUnknownOpcode` when it is
not), never guessed. Upstream has no `fmadd`: the fused multiply-add is
`ffma`. Of its test cases only three `iadd` lines are copied from hardware
runs; the rest are encoded by hand from the field descriptors, so they show the
port matches its source, not silicon. Apple does not
document the AGX instruction set; every table here is reverse-engineered by
others and "likely to have mistakes" in their own words.

## Attribution

The instruction tables and golden test cases derive from:

- Mesa `src/asahi/isa` (`AGX2.xml`, `isa.py`, `gen-disasm.py`, `test/cases.txt`),
  MIT, Copyright 2025 Valve Corporation (`gen-disasm.py` also Copyright 2016
  Intel Corporation, 2016 Broadcom, 2020 Collabora, Ltd.).
- dougallj/applegpu (G13 documentation, archive layout), BSD-3-Clause,
  Copyright (c) 2021 Dougall Johnson.
- TellowKrinkle/applegpu, branch `M3` (G15 encodings), BSD-3-Clause, carrying the same Dougall Johnson notice (its M3 commits are by
TellowKrinkle and co-authors).

`cmd/agxdis` follows the listing layout of dougallj/applegpu: binary
distributions of it must reproduce the BSD-3-Clause notice (clause 2), which is
in [NOTICE](NOTICE): ship that file with any binary. `agxdis --help` names both
copyright holders.

`agxdis --gen g15` decodes only the G15 subset above and never stops early:
`stop` and `trap` are not in it, so they are listed as unsupported.

`agxdis` (G13) stops after a `trap` instruction. Bytes that follow it are not
disassembled: their count goes to standard error and the exit status is
non-zero, as it is for any unknown, truncated or not fully understood
instruction.

The full licence texts are in [NOTICE](NOTICE). Apple's headers and
documentation are not vendored: the container structures are re-declared in Go
from the documented layout.

This project is not affiliated with Apple, the Asahi Linux project or Mesa,
and contributes nothing to them.

## Licence

BSD-3-Clause, see [LICENSE](LICENSE).
