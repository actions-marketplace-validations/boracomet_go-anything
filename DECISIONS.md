# Decisions

The decisions go-anything has already made, one entry each, with the reason. They are taken from
[PLAN.md](PLAN.md). A decision is changed here, with its reason, not silently in the code. Back to
the [README](README.md).

## 1. Go is the tool and the target language

**Decision.** go-anything is written in Go, and it ports code to Go.

**Why.** A port module is a Go module, so the tool that builds, records and checks it uses the
same toolchain the result is written in. The machine needs one toolchain, plus the C compiler that
port modules need for cgo anyway.

## 2. One C shared library and two exported symbols for every source language

**Decision.** Every port module is built with `-buildmode=c-shared` into one shared library, and
exports exactly two symbols, `GoAnythingCall` and `GoAnythingFree`. Each source language loads it
through its own foreign-function interface.

**Why.** One binary interface, not one bridge per language (no N-API, no PyO3, no separate
extension build). A new source language only needs a loader for the FFI it already has. The wire
between the two sides is the same JSON for all of them, so the port is checked the same way
whatever the source is.

## 3. tree-sitter for all parsing, instead of oxc

**Decision.** Every source language, TypeScript and JavaScript included, is parsed with tree-sitter,
through `internal/syntax`.

**Why.** rust-anything uses oxc for TypeScript and JavaScript and tree-sitter for the rest. Go has
no oxc. Using one parser family for everything means one binding to maintain, and the cgo binding
is already needed to build port modules. The cost is that parse results can differ from oxc at the
edges, so `analyze` checks what it reads.

## 4. `internal/jsonv` instead of `encoding/json` for recordings

**Decision.** `cases.jsonl` is read and written through `internal/jsonv`, which keeps object key
order and the text of each number.

**Why.** A recording made by either tool must read in the other, line for line. `encoding/json`
decodes objects into maps, which loses key order, and decodes numbers into `float64`, which loses
integers beyond 2^53. The reference keeps both with `serde_json`'s `preserve_order` and
`float_roundtrip`. `internal/jsonv` does the same.

## 5. `kept` instead of `js_only`

**Decision.** An export that stays in the original is listed under `kept` in `go-anything.json`,
with the reason. The manifest schema is `go-anything/bridge@1`.

**Why.** `js_only` names one source language, but the field holds the exports of every source
language that a unit keeps in its original, so the name would mislead. `kept` says what the field
is.

## 6. Rust replaces Go as a source language

**Decision.** Where rust-anything has Go as a source language, go-anything has Rust, in the last
milestone (M5).

**Why.** The target here is Go. Porting Go to Go has no meaning, so the place Go takes in the list
of source languages goes to the language that is the natural reverse of it, Rust.

## 7. The size limit stays 3x plus 50 until measured

**Decision.** `gate` refuses a port larger than three times the original's lines plus 50, the limit
rust-anything uses.

**Why.** Go is wordier than Rust: error handling takes lines, and there are no iterator chains. The
limit may therefore be too tight for Go. There is no measurement yet on real ports, so the limit is
kept as it is, and it changes only by a new entry here, once measured.
