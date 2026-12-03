# C ports

The port is a C library with the original's function names and C signatures: `build` links the
Go side (built as a c-archive) with a generated C bridge into `build/lib<unit>.dylib` (`.so` on
Linux) and writes `build/<unit>.h` beside it. A C caller includes that header and links against
that library in place of the original's objects, unchanged (`demo/c-musl` does it with `cli.c`).
Each call crosses into Go as the JSON wire, so `bench` measures the crossing as well as the code.
`record` and `diff` compile the original with `cc` and call both libraries through Python's ctypes
with the same signatures, one fork per case on the original's side.

## What `bridge` makes of a function

What `bridge` printed for `testdata/fixtures/c/src/buf.c`:

- Every C integer (`int`, `unsigned`, `long`, `size_t`, `uint32_t`, a typedef of one, an `enum`)
  is `int64`; `float` and `double` are `float64`; `bool` is `bool`. An integer arrives as its
  int64 bits and leaves cut to its C width: compute in that width (`uint32(s)`, `int32(v)`) where
  the original wraps or shifts, as `testdata/fixtures/c/ports/buf.go.tmpl` does. A `uint64_t`
  above 2^63 arrives as a negative `int64` of the same bits.
- `const char *s` is `[]byte`: the string's bytes without the NUL. Reading past its end reads the
  NUL (`at(s, i)` returning 0 in the demo).
- A byte pointer followed by its length (`const uint8_t *in, int in_size`) is `[]byte`, its length
  left out; one the function writes (`char *out, int out_size`) is `*[]byte`, written back into
  the caller's buffer.
- A pointer to one scalar the function writes (`int *hi`) is `*int64` (an `out` argument): write
  it whenever the original does; `diff` compares it after the call.
- Kept in C, each with its reason: a returned pointer, a string with a separate length, an array
  pointer with a count, `char **`, structs, function pointers, variadic functions, and a function
  that prints (C records its `out` and `buffer` arguments, not printed text).

After changing `port.go`, run `bridge --force` (it keeps `port.go`), not `refresh`: refresh reads
a Go pointer to a scalar as an optional value, and the C bridge refuses a manifest that no
longer says what the original's prototypes say.

## Errors and crashes

C has no exceptions. A port that returns an error or panics aborts the process with the message
on standard error, which `diff` shows as no response for that case. A case on which the original
crashes (a signal: undefined behavior) is recorded as `crash: signal N`; only a crash agrees with
it. rust-anything lets any result pass there; here, keep such a function in C (`bridge --keep`)
or list the case in `known-diffs.jsonl` with the reason.

## Traps

- **char is signed** on arm64 macOS and x86, unsigned on arm64 Linux: `fold(char c)` gives other
  answers for bytes from 0x80. Port it for the machine the recording was made on, and say so.
- **ctype in the C locale**: `isspace` and `isdigit` are ASCII; `isspace` of a negative char is
  false on macOS.
- **Macros**: a function that passes an operator to a macro (`BITOP(a, b, |=)`) is a syntax error
  to the parser, and `bridge` refuses a unit with a parse error unless `--force`.
- **libc names**: a port that defines `strcmp` or `malloc` puts a second one into the library the
  Go runtime's C code links with. Keep such functions in C.

## Steps C has and does not have

- `shadow` writes `shadow/<unit>_shadow.c`: build the original with the `-D<name>=<name>__original`
  flags its comment lists and `build/c_bridge.c` with `-DGOANY_SHADOW`, link them with
  `build/lib<name>_go.a`, and callers get the original's answers while differences are counted.
- `enable`, `record --pin-clock`, `record --from-tests` and `--batch` are not for C, as in
  rust-anything; `profile` says to use `perf record -g`.
