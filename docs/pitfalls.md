# Pitfalls of porting to Go

The traps a port to Go falls into, and the Go that does the same thing as the source. These are
the differences `analyze` and `gate` are built around ([PLAN.md](../PLAN.md#what-changes-in-substance-not-only-in-name)).
The examples were run with `go run` (Go 1.27) in a scratch folder, and the output under each one is
what it printed. Where a Python line is shown, it is what Python 3.14 prints for the same input. Back to
the [README](../README.md).

Nothing here is a check by itself. `gate` is what refuses a port that falls into one of these, by
comparing it with the recorded behavior; [how it works](how-it-works.md#what-gate-refuses-to-count) lists
its checks.

## Regular expressions: `\d`, `\w`, `\b` are ASCII in Go

Go's `regexp` is RE2, like Rust's `regex`: no lookaround, no backreferences. The trap is the
character classes. In Go, `\d`, `\w`, `\s` and `\b` match ASCII only. Python 3 and Ruby patterns
are Unicode by default, so the same pattern means something else in the port.

Wrong: the pattern Python 3 wrote, ported as it reads.

```go
re := regexp.MustCompile(`\d+`)
fmt.Printf("%q\n", re.FindString("٣٤")) // Arabic-Indic digits
re = regexp.MustCompile(`\w+`)
fmt.Printf("%q\n", re.FindString("café"))
```

```text
""
"caf"
```

Python 3 prints `['٣٤']` for `re.findall(r"\d+", "٣٤")` and `['café']` for `re.findall(r"\w+", "café")`.

Right: name the Unicode classes the source means.

```go
fmt.Printf("%q\n", regexp.MustCompile(`\p{Nd}+`).FindString("٣٤"))
fmt.Printf("%q\n", regexp.MustCompile(`[\p{L}\p{Nd}_]+`).FindString("café"))
```

```text
"٣٤"
"café"
```

JavaScript without the `u` flag is ASCII for `\w` and `\b` too, so there the Go pattern already
matches. Matching case-insensitively is a separate trap: check the source's rule for it, too.

## Integers wrap silently

A Go `int64` that overflows wraps around. It never panics and never returns an error. Python's
`int` and a JavaScript number that holds an integer do not wrap.

Wrong:

```go
var n int64 = math.MaxInt64
n++
fmt.Println(n)
```

```text
-9223372036854775808
```

Python: `sys.maxsize + 1` is `9223372036854775808`.

Right: use `math/big` where the source's integers are unbounded, and say so in the port.

```go
sum := new(big.Int).Add(big.NewInt(math.MaxInt64), big.NewInt(1))
fmt.Println(sum.String())
```

```text
9223372036854775808
```

When the real inputs fit in `int64`, a range check that fails loudly is better than a silent wrap.

`record` tries 2^63, -2^63-1 and 2^64 in each Python `int` parameter, so a port that takes `int64`
fails `diff` on them. Write `*big.Int` for the parameter in `port.go` and run `refresh`, or accept that
difference, and only that one, with a line in `known-diffs.jsonl`:

```json
{"fn": "total", "when": "int-beyond-int64", "reason": "row counts, never near 2^63"}
```

## Maps iterate in random order

Go randomizes the order of a `map` on purpose. The same program prints the keys in a different
order from one run to the next. A Python `dict`, a JavaScript object or `Map`, a PHP array and a
Ruby hash keep insertion order, and the output of the port depends on it.

Wrong: output built by ranging over a map.

```go
fields := map[string]int{"name": 1, "age": 2, "city": 3, "zip": 4, "email": 5}
for k := range fields {
	fmt.Print(k, " ")
}
```

Three runs of this printed:

```text
city zip email name age
age city zip email name
age city zip email name
```

Right: keep the order in a slice next to the map, or use an ordered type. A minimal one:

```go
type OrderedMap[V any] struct {
	keys   []string
	values map[string]V
}

func NewOrderedMap[V any]() *OrderedMap[V] {
	return &OrderedMap[V]{values: make(map[string]V)}
}

func (m *OrderedMap[V]) Set(key string, v V) {
	if _, ok := m.values[key]; !ok {
		m.keys = append(m.keys, key)
	}
	m.values[key] = v
}

func (m *OrderedMap[V]) Each(f func(key string, v V)) {
	for _, k := range m.keys {
		f(k, m.values[k])
	}
}
```

Ranging over the `keys` slice gives `name age city zip email` every time, in insertion order.
Where the source sorts its keys before output, sort them in the port too; do not rely on the map.

## Strings are bytes

A Go `string` is a sequence of bytes, usually UTF-8, and may hold bytes that are not valid
UTF-8. `len` counts bytes and `s[i]` is a byte. `range` over a string gives code points. A
Python `str` is a sequence of code points, and a JavaScript string is UTF-16 code units.

Wrong:

```go
s := "café"
fmt.Println(len(s))
fmt.Printf("%q\n", s[:4])
```

```text
5
"caf\xc3"
```

`s[:4]` cuts the `é` in half. Python's `len("café")` is 4.

Right: count and index code points.

```go
fmt.Println(utf8.RuneCountInString(s))
fmt.Printf("%q\n", []rune(s)[:4])
```

```text
4
['c' 'a' 'f' 'é']
```

The JavaScript equivalent is a UTF-16 offset. Neither Go's byte offsets nor its code point
offsets match it for characters outside the Basic Multilingual Plane; convert explicitly.

## Floats do not print like the source

`fmt.Println` prints a whole float without its `.0`, and switches to exponent form for a million.
Python's `repr` prints `100.0` and `1000000.0`. `strconv.FormatFloat` with `'g'` has the same
switch point.

Wrong:

```go
fmt.Println(100.0)
fmt.Println(1000000.0)
fmt.Println(strconv.FormatFloat(1000000, 'g', -1, 64))
```

```text
100
1e+06
1e+06
```

Right: a formatter that follows the source's rule. This one matches Python's `repr`.

```go
func pyRepr(f float64) string {
	switch {
	case math.IsNaN(f):
		return "nan"
	case math.IsInf(f, 1):
		return "inf"
	case math.IsInf(f, -1):
		return "-inf"
	}
	sci := strconv.FormatFloat(f, 'e', -1, 64) // shortest digits, e.g. 1e+16
	exp, _ := strconv.Atoi(sci[strings.IndexByte(sci, 'e')+1:])
	if exp < -4 || exp >= 16 {
		return sci
	}
	s := strconv.FormatFloat(f, 'f', -1, 64)
	if !strings.Contains(s, ".") {
		s += ".0"
	}
	return s
}
```

```text
100.0
1000000.0
1e+16
0.0001
1e-05
0.30000000000000004
-2.5
```

Each source language has its own rule (JavaScript's `Number.prototype.toString`, Ruby's `Float#to_s`,
Java's `Double.toString`). Write the formatter for the language being ported, and record cases
that cross its thresholds.

## A multiply and an add can be fused

The Go spec lets a compiler fuse `x*y + z` into one fused multiply-add, which rounds once where the
source language rounds twice. On arm64 it does: the last digit of a float can differ from the
original. An explicit conversion makes Go round the product first:

```go
func fused(sim, p float64) float64   { return sim + 0.1*p*(1.0-sim) }          // may be one FMA
func rounded(sim, p float64) float64 { return sim + float64(0.1*p*(1.0-sim)) } // rounds as Rust, Python and JS do
```

On an Apple M2 (arm64) with Go 1.27, `fused` and `rounded` gave different results for 2,784 of
100,000 values of `sim` between 0.7 and 0.95 with `p = 3`, the first being `0.7900280000000001`
against `0.790028`. The Rust demo `demo/rust-strsim` met this in `jaro_winkler`: every recorded
case matched, and `gate`'s fresh inputs found the one that did not.

## Nil: typed nil in an interface, and nil maps

A typed nil pointer stored in an interface is not `nil`. There is no counterpart in Rust. A
function that returns `error` must return an untyped `nil` when it has no error.

Wrong:

```go
type parseErr struct{ line int }

func (e *parseErr) Error() string { return fmt.Sprintf("line %d", e.line) }

func find(ok bool) error {
	var p *parseErr
	if ok {
		p = &parseErr{line: 3}
	}
	return p // never nil, even when p is nil
}

fmt.Println(find(false) == nil)
```

```text
false
```

Right: return `nil` where the source returns no error.

```go
func find(ok bool) error {
	if !ok {
		return nil
	}
	return &parseErr{line: 3}
}
```

```text
true
```

A nil map is a different trap. Reading it returns the zero value; writing to it panics. A nil
slice is fine to append to. A port that builds its result in a `var m map[...]` must `make` it first.

```go
var m map[string]int
fmt.Println(m["missing"]) // 0: reading a nil map is fine
m["a"] = 1                // panic: assignment to entry in nil map
```

Right: `m := make(map[string]int)` before the first write.

## Dropped errors

Go returns errors as values, and nothing stops a port from ignoring one. `_ =` and a call whose
result is never checked compile without a word. The value that comes back with the error is then
a zero value, and the port answers with it.

Wrong:

```go
n, _ := strconv.Atoi("12a")
fmt.Println(n)
```

```text
0
```

Right: return the error, with the source's error class in its text (the bindings raise it as
that class), as in `ValueError: ...`.

```go
n, err := strconv.Atoi("12a")
if err != nil {
	return 0, fmt.Errorf("ValueError: %w", err)
}
```

```text
ValueError: strconv.Atoi: parsing "12a": invalid syntax
```

A `panic` stands in for an error only where the source cannot fail. Mark that line
`// INFALLIBLE: <why>` (see [how it works](how-it-works.md#what-gate-refuses-to-count)); without the mark it is a finding.

## Android and WebAssembly

**ART's regular expressions are not HotSpot's.** Android's `java.util.regex` is ICU: `\s` is
Unicode White_Space there and ASCII on a desktop JVM, so `split("\\s+")` (Java) or
`Regex("\\s+")` (Kotlin) splits on a no-break space, U+2028 and an ideographic space on a device
and not on the desktop. A port written against a desktop recording then differs on the device; on
the Java and Kotlin fixtures it was 6 cases each, all whitespace. Record with `--profile android`
when the port is for Android, and split as `strings.Fields` does there.

**The generated Java runtime needs API 26, not API 21.** It uses `java.util.Optional` and
`java.util.function` (API 24) and `java.nio.file.Files` (API 26). `build --profile android`
therefore refuses `--api` below 26: a lower library would load but fail in the wrapper before
reaching Go. The 64-bit libraries are linked with `-Wl,-z,max-page-size=16384
-Wl,-z,common-page-size=16384`, or Play rejects them on 16 KB devices.

**ART has no FFM API.** The desktop wrappers load the library with `java.lang.foreign`; on Android
they call one JNI function instead (`<Native>$Jni.call` in Java, `GAJni.call` in Kotlin), which
the Android build adds to the library. A wrapper generated before that path existed is refused by
the Android build: run `refresh`.

**d8 reads no class file newer than its build-tools know.** build-tools 36 refuses JDK 27's class
files (major version 71), so the device's classes are compiled with `--release 22`. A nested
class's nest mates must be dexed together, so the FFM loader goes into the dex too; ART never loads
it.

**A device shell's descriptors are sockets.** `/dev/fd/3` cannot reopen a socket, and an
uncaught exception in `app_process` kills the process with signal 9 (the shell prints only
`Killed`; the stack trace is in `adb logcat`). The device command makes descriptor 3 a pipe to
`cat`. SELinux allows no `mkfifo` in `/data/local/tmp`.

**NDK discovery must ignore half-installed NDKs.** `--ndk` wins, then `ANDROID_NDK_HOME` /
`ANDROID_NDK_ROOT`, then the newest *complete* NDK under `ANDROID_HOME` / `ANDROID_SDK_ROOT`, then
`~/Android/Sdk`, `~/Library/Android/sdk` and `~/Documents/Android/Sdk`. Complete means
`toolchains/llvm/prebuilt/<host>/bin` exists: an interrupted `sdkmanager` download leaves a newer
folder with only `source.properties`, which must not shadow a working NDK.

**Go's WASI runtime asks for preopened folders and stdio flags at start.** A shim that answers
`fd_prestat_get` with ENOSYS instead of EBADF makes the module panic in `syscall`'s init before the
first call; `fd_fdstat_get` must describe descriptors 0 to 2. The shim in `index.cjs` answers
those, the clocks, random bytes, the environment and sleep, and ENOSYS for the rest. Memory can
grow during a call, so the shim takes `memory.buffer` again after each one.

## Found by the two demos and by CI

The two demo ports ([examples](examples.md)) and the first runs of CI found the four traps below. Each
example was run on the machine described in [STATUS](STATUS.md) on 2026-12-03.

### A port's answer can depend on the Go toolchain

Go's `unicode` package carries the Unicode tables of its release, and so does Python's `unicodedata`. A
character assigned in a later Unicode version is a letter in one toolchain and not in another.

```go
package main

import (
	"fmt"
	"unicode"
)

func main() {
	// U+088F is an Arabic letter first assigned in Unicode 17.0.
	r := '\u088F'
	fmt.Println("unicode.Version:", unicode.Version, " IsLetter(U+088F):", unicode.IsLetter(r))
}
```

```text
go 1.25.0:  unicode.Version: 15.0.0  IsLetter(U+088F): false
go 1.26.0:  unicode.Version: 15.0.0  IsLetter(U+088F): false
go 1.27.4:  unicode.Version: 17.0.0  IsLetter(U+088F): true
python 3.14.7: "\u088f".isalpha() is False (unicodedata 16.0.0)
```

The `py-textkit` demo's `isidentifier` depends on these tables. The first CI run, on an older Go than
the port was written with, found the one recorded case where it matters: a zero width non-joiner inside a
key, allowed in identifiers since Unicode 15.1. The port now spells that rule out. A character added to
Unicode after the toolchain's tables would still be judged differently, so a case that depends on the
tables needs the toolchain it was recorded on. The Go toolchains checked here are the ones in the module
cache of this machine; the release that CI uses is the one in its workflow.

### strconv rounds a tie to even; JavaScript's toFixed rounds it up

```go
package main

import (
	"fmt"
	"strconv"
)

func main() {
	for _, x := range []float64{0.5, 1.5, 2.5} {
		fmt.Println("Go FormatFloat(x, 'f', 0, 64):", x, strconv.FormatFloat(x, 'f', 0, 64))
	}
}
```

```text
Go FormatFloat(x, 'f', 0, 64): 0.5 0
Go FormatFloat(x, 'f', 0, 64): 1.5 2
Go FormatFloat(x, 'f', 0, 64): 2.5 2
```

```js
for (const x of [0.5, 1.5, 2.5]) console.log("JS toFixed(0):", x, x.toFixed(0));
```

```text
JS toFixed(0): 0.5 1
JS toFixed(0): 1.5 2
JS toFixed(0): 2.5 3
```

For an exact tie (`2.5`), Go's `strconv` and `%.0f` give the even neighbour and JavaScript's `toFixed`
gives the larger. The `ts-textkit` port writes `toFixed` by hand, with exact fractions. The same goes for
`Math.round`: `Math.round(-2.5)` is -2 in JavaScript, and Go's `math.Round(-2.5)` is -3.

### A Go float64 cannot tell an int from a float

Python keeps `1234567` and `1234567.0` apart, and so does its formatting. A Go `float64` holds only the
value.

```go
package main

import (
	"fmt"
	"strconv"
)

func main() {
	// A Python int and a Python float with the same value.
	var asInt float64 = 1234567
	asFloat := 1234567.0
	fmt.Println("same float64:", asInt == asFloat)
	fmt.Println("Go prints:", strconv.FormatFloat(asInt, 'g', -1, 64), strconv.FormatFloat(asFloat, 'g', -1, 64))
}
```

```text
same float64: true
Go prints: 1.234567e+06 1.234567e+06
```

```python
print("Python prints:", str(1234567), str(1234567.0))
```

```text
Python prints: 1234567 1234567.0
```

The plugin typed `format_number`'s `value` as a number. The `py-textkit` demo's README gives the reason it
overrides that: a Go `float64` cannot tell `1234567` from `1234567.0`, and Python formats the two
differently, so `exports.json` hands every parameter over as a JSON value and the port reads the type itself. Check a port for this whenever a Python
function formats its argument: the same number can be two different Python values.

### An enum member is not its value

A member of a Python `IntEnum`, `IntFlag` or `StrEnum` equals its value, and callers also read its
`.name`. A recording keeps the member (`{"$object": "Level", "attrs": {"_value_": 2, "_name_": "HIGH", ...}}`),
so a port that returns `2` fails `diff`, and a port that returns the recorded object hands callers a `dict`.
`bridge` keeps a function in Python when its return hint names a class of its own file. Without a hint, or with
a class from another file, `record` names it, and `gate` and `enable` refuse it: keep it with
`bridge --force --keep`, or port the part that computes the value and let the original wrap it. Arguments captured by `record --from-tests` or a shadow's journal go
back to the original, and keep the member's value.

### gate needs a Go at least as new as the port's go line

`gate` type-checks the port, so go-anything has to run on a Go at least as new as the `go` line of the port
module's `go.mod`. A module that asks for a newer Go than the tool was built with fails the `panics` check,
which says so. The error from the toolchain itself looks like this:

```go
// go.mod: module example.com/gover, go 1.27.0
package main

import "fmt"

func main() { fmt.Println("hello") }
```

```text
GOTOOLCHAIN=local go build (go 1.25.0): go: go.mod requires go >= 1.27.0 (running go 1.25.0; GOTOOLCHAIN=local)
GOTOOLCHAIN=local go build (go 1.27.4): builds, exit 0
```

The demos pin `golang.org/x/text` to a version that needs Go 1.25, the oldest Go this repository supports.
CI's first run found a port module whose `go.mod` asked for a newer Go than the tool was built with. STATUS
records it as fixed; [install](install.md#what-the-machine-needs) says what to check.
