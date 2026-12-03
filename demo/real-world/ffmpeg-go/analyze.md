# Go migration plan: libavutil (C)

1 package, 40 source files (7299 lines), 0 test files, 0 UI files, grouped into 40 units.

| Ready | Caution | Blocked | Keep in source language |
| ---: | ---: | ---: | ---: |
| 17 | 23 | 0 | 0 |

> 15 files had parse errors; their units are marked caution.

## Start here

Best first ports: safe to port (readiness) and worth porting (loops and string work, tests, size).

| # | Unit | Lines | Priority | Readiness | Tests | Bridge | Main risks |
| ---: | --- | ---: | ---: | ---: | ---: | --- | --- |
| 1 | `base64.c` | 119 | 53 | 79 | 0 | C shared library | Pointers and manual memory (13); Division and modulo (1) |
| 2 | `random_seed.c` | 153 | 50 | 77 | 0 | C shared library | Pointers and manual memory (7); Division and modulo (4); Clock and random numbers (1) |
| 3 | `mathematics.c` | 227 | 45 | 64 | 0 | C shared library | Pointers and manual memory (8); Division and modulo (14) |

### `base64.c`

119 lines in 1 file, wave 4, priority 53, readiness 79, bridge **C shared library**.

- 2 imports use aliases or virtual modules and were not followed.
- Imports `base64_internal.h`, `error.h`: port them first, or port them together.
- No tests found: write characterization tests against the original code first.
- Pointers and manual memory x13: `base64.c:86`, `base64.c:88`, `base64.c:89`
- Division and modulo x1: `base64.c:157`

### `random_seed.c`

153 lines in 1 file, wave 5, priority 50, readiness 77, bridge **C shared library**.

- 1 import uses aliases or virtual modules and was not followed.
- Imports `avassert.h`, `file_open.h`, `internal.h`, `intreadwrite.h`, `sha.c`, `timer.h`: port them first, or port them together.
- No tests found: write characterization tests against the original code first.
- Pointers and manual memory x7: `random_seed.c:54`, `random_seed.c:57`, `random_seed.c:78`
- Division and modulo x4: `random_seed.c:77`, `random_seed.c:110`, `random_seed.c:120`
- Clock and random numbers x1: `random_seed.c:101`

### `mathematics.c`

227 lines in 1 file, wave 3, priority 45, readiness 64, bridge **C shared library**.

- 2 imports use aliases or virtual modules and were not followed.
- Import cycle with time.c, thread.h, rational.c, common.h, avutil.h, internal.h, dynarray.h, mem.c, avstring.c, bprint.c, log.c, avassert.h: port them together.
- Imports `avassert.h`, `avutil.h`: port them first, or port them together.
- No tests found: write characterization tests against the original code first.
- Pointers and manual memory x8: `mathematics.c:168`, `mathematics.c:174`, `mathematics.c:176`
- Division and modulo x14: `mathematics.c:78`, `mathematics.c:84`, `mathematics.c:86`

## Order by package

Packages come after the workspace packages they use. Inside a package, port by wave: a unit's imports are in earlier waves.

### 1. libavutil (`.`, portable, 0 test files)

| Wave | Unit | Status | Lines | Readiness | Bridge | Main risks |
| ---: | --- | --- | ---: | ---: | --- | --- |
| 0 | `avconfig.h` | ready | 2 | 100 | C shared library | - |
| 0 | `reverse.c` | ready | 19 | 98 | C shared library | - |
| 0 | `sanitizer.h` | ready | 45 | 97 | C shared library | - |
| 0 | `sfc64.h` | ready | 32 | 89 | C shared library | Pointers and manual memory (3) |
| 0 | `macros.h` | ready | 24 | 84 | C shared library | - |
| 0 | `attributes.h` | ready | 172 | 81 | C shared library | - |
| 0 | `time_internal.h` | ready | 27 | 81 | C shared library | Pointers and manual memory (12) |
| 1 | `intfloat.h` | caution | 37 | 99 | C shared library | - |
| 1 | `intmath.h` | caution | 108 | 96 | C shared library | - |
| 1 | `version.h` | ready | 26 | 93 | C shared library | - |
| 1 | `bswap.h` | caution | 64 | 92 | C shared library | - |
| 1 | `file_open.h` | caution | 15 | 85 | C shared library | Pointers and manual memory (8) |
| 1 | `error.h` | ready | 51 | 77 | C shared library | Pointers and manual memory (3) |
| 2 | `pixfmt.h` | ready | 488 | 86 | C shared library | - |
| 2 | `intreadwrite.h` | caution | 523 | 76 | C shared library | - |
| 3 | `dynarray.h` | ready | 29 | 98 | C shared library | - |
| 3 | `adler32.c` | caution | 55 | 94 | C shared library | Pointers and manual memory (1) |
| 3 | `avassert.h` | caution | 62 | 88 | C shared library | - |
| 3 | `internal.h` | caution | 85 | 82 | C shared library | Pointers and manual memory (4) |
| 3 | `base64_internal.h` | ready | 35 | 81 | C shared library | Pointers and manual memory (14) |
| 3 | `avutil.h` | ready | 55 | 80 | C shared library | Pointers and manual memory (9) |
| 3 | `common.h` | caution | 302 | 75 | C shared library | Pointers and manual memory (2); Exceptions (5) |
| 3 | `time.c` | caution | 81 | 74 | C shared library | Pointers and manual memory (9); Division and modulo (5) |
| 3 | `rational.c` | caution | 132 | 73 | C shared library | Pointers and manual memory (14); Division and modulo (6) |
| 3 | `thread.h` | caution | 177 | 70 | C shared library | Pointers and manual memory (43) |
| 3 | `mathematics.c` | ready | 227 | 64 | C shared library | Pointers and manual memory (8); Division and modulo (14) |
| 3 | `bprint.c` | caution | 257 | 53 | C shared library | Pointers and manual memory (56); String offsets and slicing (4) |
| 3 | `avstring.c` | caution | 366 | 39 | C shared library | Pointers and manual memory (152); String offsets and slicing (18) |
| 3 | `mem.c` | caution | 516 | 36 | C shared library | Pointers and manual memory (167); String offsets and slicing (1) |
| 3 | `log.c` | caution | 438 | 30 | C shared library | Pointers and manual memory (100); String offsets and slicing (6) |
| 4 | `ffmath.h` | caution | 18 | 98 | C shared library | - |
| 4 | `timer.h` | ready | 124 | 91 | C shared library | Pointers and manual memory (1) |
| 4 | `murmur3.c` | caution | 120 | 82 | C shared library | Pointers and manual memory (12) |
| 4 | `base64.c` | ready | 119 | 79 | C shared library | Pointers and manual memory (13); Division and modulo (1) |
| 4 | `md5.c` | caution | 151 | 76 | C shared library | Pointers and manual memory (18); Division and modulo (1) |
| 4 | `crc.c` | caution | 414 | 75 | C shared library | Pointers and manual memory (10) |
| 4 | `sha.c` | caution | 293 | 72 | C shared library | Pointers and manual memory (15); Division and modulo (1) |
| 5 | `random_seed.c` | ready | 153 | 77 | C shared library | Pointers and manual memory (7); Division and modulo (4) |
| 5 | `eval.c` | caution | 763 | 31 | C shared library | Pointers and manual memory (195); String offsets and slicing (4) |
| 6 | `parseutils.c` | caution | 694 | 34 | C shared library | Pointers and manual memory (141); String offsets and slicing (7) |

## Risk guide

- **String offsets and slicing** (High): Go strings are UTF-8 bytes: len, indexing and slicing count bytes and can cut a character in half, and ranging over a string yields code points. Convert offsets from the source's indexing units (UTF-16 units, code points, bytes) as needed and test with non-ASCII text.
- **Exceptions** (Low): Represent source exceptions with (T, error). Preserve the original exception class and message when errors cross the bridge, and never drop an err: the compiler does not make you check it.
- **Division and modulo** (Medium): Python // and % floor toward negative infinity (the remainder takes the sign of the divisor); Go's / and % truncate toward zero. Write q := a / b; if a%b != 0 && (a < 0) != (b < 0) { q-- } and r := a % b; if r != 0 && (r < 0) != (b < 0) { r += b }, and record negative divisors. Integer division by zero panics in Go; float division gives Inf or NaN.
- **Pointers and manual memory** (High): Pointer arithmetic and manual memory become slices, indices and values. Code that exposes pointers across the boundary needs unsafe or cgo, isolated and explained.
- **Clock and random numbers** (Low): Results that depend on the time or on random numbers differ on every run, so a plain recording cannot pin them down. Record with record --pin-clock (TS/JS and Python): Date.now(), new Date() and Math.random (time.time, datetime.now and random) then return fixed values during record, diff and gate, and the port reads the same ones from port/pinned.go (NowMs(), Random(), a documented mulberry32). Or pass the time and the seed in as parameters.
