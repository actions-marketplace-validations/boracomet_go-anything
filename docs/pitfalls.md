# Pitfalls of porting to Go

The traps a port to Go falls into, and the Go that does the same thing as the source. These are
the differences `analyze` and `gate` are built around ([PLAN.md](../PLAN.md#what-changes-in-substance-not-only-in-name)).
The examples were run with `go run` (Go 1.27) in a scratch folder, and the output under each one is
what it printed. Where a Python line is shown, it is what Python 3.14 prints for the same input. Back to
the [README](../README.md).

Nothing here is a check by itself. `gate` (in progress, see [STATUS](STATUS.md)) is what refuses a
port that falls into one of these, by comparing it with the recorded behavior.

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
