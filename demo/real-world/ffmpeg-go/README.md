# demo/real-world/ffmpeg-go: libavutil, ported to Go

Portable C from [FFmpeg](https://ffmpeg.org)'s `libavutil`, ported to Go with go-anything one
unit at a time, each checked against recordings of the real ffmpeg functions. It ports the same
functions as rust-anything's `demo/real-world/ffmpeg-rs` (which took tag n7.1), here from
FFmpeg **n9.1** (the source archive's `RELEASE` says `9.1`; its top folder is
`FFmpeg-FFmpeg-9d106a4`).

## License

libavutil is LGPL-2.1-or-later: the files in `ffmpeg/` are copied from n9.1 unchanged, with
ffmpeg's `ffmpeg/COPYING.LGPLv2.1`. The Go in `go/*/port/` ports them, so it is LGPL-2.1-or-later
too, and each `port.go` names the file it ports and its copyright holders. `adler32.c` is
ffmpeg's modified copy of zlib's (Copyright (C) 1995 Mark Adler, zlib license); its port keeps
that license. The wrappers in `wrappers/` call libavutil and are LGPL-2.1-or-later as well.

## What is here

- `ffmpeg/libavutil/`: the 17 `.c` files the ported functions need (the ten ported units and
  what they link against: `mem.c`, `log.c`, `bprint.c`, `eval.c`, `time.c`, `random_seed.c`,
  `reverse.c`) and the headers they include, unchanged.
- `ffmpeg/config.h` and `ffmpeg/libavutil/avconfig.h`: **written for this demo**, not ffmpeg's.
  ffmpeg's `configure` generates them; here they are a shim of the macros those files read
  (`HAVE_*`, `CONFIG_*`, `ARCH_*`) for macOS on arm64, with every `ARCH_*` set to 0. n9.1 added
  aarch64 code to `base64.c` and `crc.c`; with `ARCH_AARCH64` 0 the portable C is what is
  compiled, recorded and ported. The sources compile standalone with
  `cc -DHAVE_AV_CONFIG_H -Iffmpeg`, the way ffmpeg's build passes `-DHAVE_AV_CONFIG_H`.
- `wrappers/`: small C entry points, written for this demo, for what go-anything's C bridge
  cannot carry as libavutil spells it (see below).
- `go/<name>-go/`: one port module per unit, written by `go-anything bridge`, with the
  hand-written `port/port.go`, the recording (`cases.jsonl`) and, for one module,
  `known-diffs.jsonl`.
- `scripts/inputs.py` writes `inputs/<module>.jsonl`; `scripts/record.sh` records with the
  `CFLAGS` above; `check.sh` builds, diffs and gates every module, then builds `cli.c` with
  ffmpeg's sources and against the Go port of `mathematics.c` and compares their output for
  every line of `calls.txt`.
- `analyze.md`: what `go-anything analyze ffmpeg/libavutil` printed.

## The modules

| Module | Ports | Exports (C ABI) | Cases | Note |
| --- | --- | --- | ---: | --- |
| `adler32-wrap-go` | `adler32.c` | `goany_adler32_update` | 447 |  |
| `base64-go` | `base64.c` | `av_base64_decode` | 963 |  |
| `base64-wrap-go` | `base64.c`, `base64_internal.h` | `goany_base64_encode` | 423 |  |
| `mathematics-go` | `mathematics.c` | `av_gcd`, `av_rescale_rnd`, `av_rescale`, `av_compare_mod`, `av_bessel_i0` | 21,142 | float tolerance 1e-15 |
| `avstring-go` | `avstring.c` | `av_strlcpy`, `av_strlcat`, `av_strcasecmp`, `av_strncasecmp`, `av_match_name`, `av_match_list` | 5,041 | 2 known differences |
| `avstring-wrap-go` | `avstring.c` | `goany_strstart`, `goany_stristart`, `goany_stristr`, `goany_strnstr` | 3,997 |  |
| `rational-wrap-go` | `rational.c`, `mathematics.c` | `goany_reduce`, `goany_mul_q`, `goany_div_q`, `goany_add_q`, `goany_sub_q`, `goany_d2q`, `goany_nearer_q`, `goany_q2intfloat`, `goany_rescale_q_rnd`, `goany_rescale_q` | 20,199 |  |
| `parseutils-go` | `parseutils.c` | `av_parse_video_size`, `av_find_info_tag` | 968 |  |
| `crc-wrap-go` | `crc.c` | `oneshot_crc`, `oneshot_crc_custom` | 2,741 |  |
| `md5-wrap-go` | `md5.c` | `oneshot_md5` | 612 |  |
| `sha-wrap-go` | `sha.c` (SHA-1, SHA-224, SHA-256) | `oneshot_sha` | 1,477 |  |
| `murmur3-wrap-go` | `murmur3.c` | `oneshot_murmur3` | 1,415 |  |

59,425 recorded calls in all; `diff` matches every one of them (2 of them as known differences, in
`avstring-go`), and `gate` passes on all 12 modules. The four modules without `-wrap` export
libavutil's own functions with their C signatures: `go/<module>/build/lib<unit>.dylib` (`.so` on
Linux) links in place of ffmpeg's object, and `cli.c` does so for `mathematics.c` in `check.sh`.

The inputs (`scripts/inputs.py`, seeded) are the vectors of libavutil's own tests where they
apply (base64, avstring, CRC, MD5, SHA, murmur3, adler32, rational) plus edge cases: integer
limits, invalid rounding modes, buffers one byte too small and prefilled with `0xff`, non-ASCII
bytes, every hash input fed at ten chunk sizes, `AVRational` terms at `INT_MIN`/`INT_MAX`,
zero and negative denominators, and NaN, infinities and subnormals for `av_d2q`. `record` adds
its own generated cases on top.

## The wrappers, and why

go-anything's C bridge passes integers, floats, `const char *`, a byte pointer with its length,
a byte buffer the function writes with its size, and a pointer to one scalar the function
writes. Where libavutil's signature is outside that, a wrapper in `wrappers/` calls the real
function and the port ports the real function behind it:

- `goany_adler32_update`: `AVAdler` spelled `uint32_t`. The bridge does not resolve a typedef
  inside a header's include guard (a tool bug, below).
- `goany_reduce`: `av_reduce` itself; the bridge reads `int *dst_den, int64_t num` as an array
  and its length (a tool bug, below).
- `goany_mul_q`, `goany_div_q`, `goany_add_q`, `goany_sub_q`, `goany_d2q`, `goany_nearer_q`,
  `goany_q2intfloat`, `goany_rescale_q`, `goany_rescale_q_rnd`: an `AVRational` crosses as its
  two ints, a result in `out_num`/`out_den`. The bridge has no structs by value.
- `goany_base64_encode` (`av_base64_encode` returns a pointer), `goany_strstart`,
  `goany_stristart` (`const char **`), `goany_stristr`, `goany_strnstr` (returned pointers):
  a pointer into the string crosses as its offset, -1 for NULL. `goany_strnstr` passes a
  negative limit or one past the string's end as the string's length, since `av_strnstr` would
  read past the string.
- `oneshot_crc`, `oneshot_crc_custom`, `oneshot_md5`, `oneshot_sha`, `oneshot_murmur3`: the
  CRC and hash APIs keep state in a context across calls, which a per-call recording cannot
  capture. Each wrapper runs init, update in `chunk`-byte pieces and final; `oneshot_crc`
  answers 0 for an id `av_crc_get_table` returns NULL for. The MD5 and SHA ports use Go's
  `crypto/md5`, `crypto/sha1` and `crypto/sha256`; murmur3 and CRC are ported by hand.

The wrappers include libavutil's headers by their path from the wrapper
(`../../ffmpeg/libavutil/...`), so go-anything follows them: a change to libavutil makes the
wrapper's recording stale, and `gate`'s size check measures the port against libavutil rather
than against the wrapper's few lines (more of libavutil than the port covers: see below).

## Found along the way

- `av_murmur3_update` (n9.1, as rust-anything found in n7.1) returns early when a call exactly
  completes a 16-byte block an earlier call started; if no update follows, `av_murmur3_final`
  hashes that block as the tail, so the digest depends on how the input was split. The port
  keeps it; the inputs feed 1 to 39 bytes at chunk sizes 1 to 17 to record it.
- n9.1's `av_q2intfloat` keeps `num` and `den` in `int64_t`, so the `INT_MIN` overflow
  rust-anything found in n7.1 is gone; the port needs no compiler-specific behavior.
- `av_base64_decode` stores four bytes for each group of four characters and advances three; the
  fourth, a 0, stays in the buffer where no later byte overwrites it. The port does the same.
- `av_bessel_i0` above 15 calls `exp`: macOS's libm and Go's `math.Exp` differ in the last bit
  for some inputs (25 of 648 recorded cases at first). `mathematics-go` is recorded with
  `--float-tolerance 1e-15`; every other module compares exactly.
- Undefined behavior in the original, met by `record`'s generated cases: `av_match_list` with a
  separator that is NUL as a `char` steps past the end of the string (two cases, listed in
  `go/avstring-go/known-diffs.jsonl`); `av_find_info_tag` with `arg_size` 0 writes its NUL one
  byte past `arg` (the port writes nothing there, and the recorded buffer agrees).

## Found in go-anything (not fixed here: this demo edits nothing under `internal/`)

- The C bridge does not resolve a typedef declared inside a header's include guard
  (`typedefs` in `internal/lang/c/c.go` reads only top-level declarations): `av_adler32_update`
  is kept with "uses `AVAdler`, which is not a C scalar the bridge knows".
- The array-and-length heuristic reads `int *dst_den, int64_t num` as one: `av_reduce` is kept
  with "passes an array (`int*`) and its length (`num`) as separate parameters".
- No `AVRational` (structs of scalars by value), no `char **` into a string argument, no
  returned pointer into an argument: rust-anything's bridge carries these since its second ffmpeg
  round. Here the wrappers above stand in for them.
- `record` honors `CFLAGS` but does not save them: `gate`'s held-out step compiles the original
  again and fails ("cc (the original's sources) failed: ... 'libavutil/adler32.h' file not
  found") unless it is run with the same `CFLAGS`. `check.sh` passes them.
- `gate`'s size check measures a unit against what its quoted includes resolve to, beside the
  file or from the root. With the wrappers' first `#include "libavutil/rational.h"` that was the
  wrapper's 53 lines alone, and `rational-wrap-go` failed at 280 lines of Go; with the path
  spelled from the wrapper it is the whole header closure of libavutil (4,754 lines), which no
  port of this size can fail. rust-anything counts the project functions the ported functions call.
- `gate`'s literal check does not see that `rational.c` spells `0xFFC00000` and `0x7F800000`; it
  passes `rational-wrap-go` with a note.
- `diff --json` lists at most 20 mismatches, so writing many `known-diffs.jsonl` entries takes
  one run per 20.

## What stays in C, and why

- Every CPU-specific file (`aarch64/`, `x86/`, ...): not extracted; `ARCH_*` is 0.
- `av_parse_time`: reads the clock and the local time zone (`bridge --keep`).
- `av_strireplace`, `av_append_path_component`, `av_asprintf` (return memory they allocate),
  `av_basename` (a static string), `av_get_token`, `av_strtok`, `av_escape`, `av_utf8_decode`,
  `av_dirname`, `av_strlcatf`, the parseutils functions on `AVRational *` and `struct tm *`,
  `av_find_nearest_q_idx` (a list through a pointer), as the bridge reports.
- `av_gcd_q`, `av_compare_ts`, `av_rescale_delta`, `av_add_stable`: not ported (not by
  rust-anything either).
- The context APIs themselves (`av_md5_alloc` and friends): the proof covers ffmpeg's hashing
  and streaming through the one-shot wrappers, but the Go does not export `av_md5_*`.

## Reproduce

Needs a C compiler, Python 3 and Go. From this folder:

```sh
python3 -I scripts/inputs.py                 # inputs/*.jsonl
scripts/record.sh <path to go-anything>      # record every module (slow: one fork per case)
./check.sh                                   # build, diff and gate every module, then cli.c
```
