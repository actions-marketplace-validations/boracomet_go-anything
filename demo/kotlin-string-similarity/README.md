# kotlin-string-similarity: Kotlin string distances ported to Go

The first Kotlin unit taken through go-anything's loop from start to finish. The original is
[aallam/string-similarity-kotlin](https://github.com/aallam/string-similarity-kotlin) (MIT, a Kotlin
port of tdebatty's java-string-similarity), at commit `40cd4eb7543b776c283147e05d12bb840202b6f7`:
six of its algorithm files, copied unchanged with its license.

## What is here

| | |
| --- | --- |
| `src/main/kotlin/com/aallam/similarity/{Levenshtein,NormalizedLevenshtein,DamerauLevenshtein,OptimalStringAlignment,LongestCommonSubsequence,JaroWinkler}.kt`, `LICENSE-string-similarity-kotlin.txt` | The library's files, unchanged |
| `src/main/kotlin/com/aallam/similarity/Facade.kt` | The unit: seven top-level functions, each calling one algorithm (see below) |
| `caller/Main.kt` | A caller of the seven functions, compiled both ways by `check.sh` |
| `inputs.jsonl` | The inputs given to `record --inputs` (classic pairs, emoji, transpositions, `limit` values) |
| `go/string-similarity-go/` | The port module: `port/port.go` is the port, the rest is generated or recorded |
| `check.sh` | Builds everything and runs every check |

## The one thing that is not the library's

A go-anything unit is a file of JVM static functions, and the library's algorithms are instance
methods of classes. `Facade.kt` gives each one a top-level function that calls it and does nothing
else; it is the file `bridge` reads and the wrapper replaces. The port is of the library's
algorithms.

## How it was made

```bash
go-anything bridge . src/main/kotlin/com/aallam/similarity/Facade.kt --name string-similarity-go
go-anything record go/string-similarity-go --inputs inputs.jsonl --messages
# port/port.go written by hand
go-anything build go/string-similarity-go && go-anything diff go/string-similarity-go && go-anything gate go/string-similarity-go
```

What the port had to keep from the original:

- **UTF-16**: lengths, indexes and comparisons are on UTF-16 units, so `😀a` against `a😀` is a
  distance between four units, and Damerau-Levenshtein can transpose half an emoji.
- **Jaro-Winkler**: `minOf`/`maxOf` of two Strings order them lexicographically (not by length);
  the match count is a `Float`, so the Jaro sum is computed in float32 and widened after; and the
  Winkler prefix is not capped at four characters.
- **`limit`**: `levenshtein(a, b, limit)` stops at `limit`, a negative one included; a `limit`
  past `Int` is refused before the call on both sides.

## Result

`./check.sh` (kotlinc 2.5.0, OpenJDK 27, Go 1.27, macOS arm64): `diff` 1815/1815 with error
messages compared, `gate` passes every check (size 0.9x, held-out 333 fresh and 350 perturbed
inputs match), and `caller/Main.kt`, unchanged, prints the same 176 lines compiled with the
original `Facade.kt` and with the Go port's wrapper in its place.
