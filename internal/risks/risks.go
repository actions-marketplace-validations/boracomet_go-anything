// Package risks is the catalog of source-language behaviors to account for when porting to Go.
//
// It is the counterpart of rust-anything's `risks.rs`. The 36 risks keep their order, so a plan
// lists them in the same sequence, but the target is Go, so several change their text and three
// change their severity (see docs/risks.md and the decisions recorded in the final report of the
// analyze area): insertion-ordered maps, URL and encoding APIs, and JSON round-trips.
package risks

import "strings"

// Risk is a construct whose source-language semantics differ from the obvious Go translation.
// The numeric order is the order rust-anything's `Risk` enum declares them in: a unit's risks
// are listed in it before they are sorted by severity and count.
type Risk int

const (
	StringOffsets Risk = iota
	RegexSyntax
	DynamicRegex
	DynamicCode
	DynamicTyping
	OrderedCollections
	Exceptions
	Async
	Generators
	ClassInheritance
	Reflection
	Callbacks
	NumberSemantics
	JSON
	// IntegerSemantics is unbounded or differently sized integers (Python `int`, C/Go/Java
	// widths and overflow).
	IntegerSemantics
	// DivisionSemantics is floor division and modulo that differ from Go's (`//`, `%` on
	// negatives, C `/` by zero).
	DivisionSemantics
	// UnorderedIteration is iteration over hash sets or maps whose order a port cannot
	// reproduce.
	UnorderedIteration
	// Pointers is raw pointers, pointer arithmetic, manual memory.
	Pointers
	// Concurrency is threads, goroutines, locks, shared mutable state.
	Concurrency
	// NullReferences is null references that any object value may hold (Java, Go nil, C NULL).
	NullReferences
	// Monkeypatching is changing classes, modules or methods at runtime.
	Monkeypatching
	// AlreadyCompiled is code already compiled to machine code (numba, Cython, JAX): Go gains
	// little speed.
	AlreadyCompiled
	// ArrayParameters is parameters typed as numpy arrays, which `record` cannot generate.
	ArrayParameters
	// PlatformSpecific is C that depends on the target.
	PlatformSpecific
	// ClockAndRandom is reads of the clock or random numbers, which change between runs.
	ClockAndRandom
	PipelineOutput
	CaseInsensitive
	LooseConversion
	// Intl is JS `Intl` and locale-aware string methods.
	Intl
	// DateParsing is `Date.parse` and `new Date(string)`.
	DateParsing
	// WebApis is WHATWG `URL`/`URLSearchParams` and the encoding APIs.
	WebApis
	SwiftTraps
	GraphemeStrings
	DoubleFormatting
	// SharedState is module, package or global variables that a function reads or changes, and
	// the environment it reads.
	SharedState
	// AppState is reads of state the running app owns: singletons, static fields that change.
	AppState

	count // number of risks
)

// All lists every risk in declaration order.
func All() []Risk {
	out := make([]Risk, count)
	for i := range out {
		out[i] = Risk(i)
	}
	return out
}

// Severity is how much a risk costs a unit's readiness.
type Severity int

const (
	Low Severity = iota
	Medium
	High
)

// String is the severity as `--json` writes it.
func (s Severity) String() string {
	switch s {
	case Low:
		return "low"
	case Medium:
		return "medium"
	default:
		return "high"
	}
}

// MarshalText makes a Severity read as `"high"` in JSON.
func (s Severity) MarshalText() ([]byte, error) { return []byte(s.String()), nil }

// Weight is the severity's weight in the readiness score.
func (s Severity) Weight() float64 {
	switch s {
	case Low:
		return 1
	case Medium:
		return 3
	default:
		return 6
	}
}

var names = [count]string{
	"string-offsets", "regex-syntax", "dynamic-regex", "dynamic-code", "dynamic-typing",
	"ordered-collections", "exceptions", "async", "generators", "class-inheritance",
	"reflection", "callbacks", "number-semantics", "json", "integer-semantics",
	"division-semantics", "unordered-iteration", "pointers", "concurrency", "null-references",
	"monkeypatching", "already-compiled", "array-parameters", "platform-specific",
	"clock-and-random", "pipeline-output", "case-insensitive", "loose-conversion", "intl",
	"date-parsing", "web-apis", "swift-traps", "grapheme-strings", "double-formatting",
	"shared-state", "app-state",
}

// Name is the risk's id as `--json` writes it (kebab-case, like rust-anything's).
func (r Risk) Name() string { return names[r] }

// MarshalText makes a Risk read as `"string-offsets"` in JSON.
func (r Risk) MarshalText() ([]byte, error) { return []byte(r.Name()), nil }

// Severity is what `analyze` scores the risk with.
func (r Risk) Severity() Severity {
	switch r {
	case StringOffsets, RegexSyntax, DynamicRegex, DynamicCode,
		Pointers, Monkeypatching, UnorderedIteration, PlatformSpecific,
		ArrayParameters, Intl, DateParsing,
		// The three that Go raises over the reference (docs/risks.md):
		OrderedCollections, WebApis:
		return High
	case DynamicTyping, Async, Generators, ClassInheritance, Reflection, Callbacks,
		IntegerSemantics, DivisionSemantics, Concurrency, NullReferences, AlreadyCompiled,
		PipelineOutput, CaseInsensitive, LooseConversion, SwiftTraps, GraphemeStrings,
		SharedState, AppState,
		JSON:
		return Medium
	default: // Exceptions, NumberSemantics, ClockAndRandom, DoubleFormatting
		return Low
	}
}

// Title is the risk as plans and docs/risks.md print it.
func (r Risk) Title() string {
	switch r {
	case StringOffsets:
		return "String offsets and slicing"
	case RegexSyntax:
		return "Regex features Go's `regexp` lacks"
	case DynamicRegex:
		return "Regexes built at runtime"
	case DynamicCode:
		return "Dynamic code (eval, code built at runtime, computed import)"
	case DynamicTyping:
		return "Dynamic typing"
	case OrderedCollections:
		return "Insertion-ordered maps and object keys"
	case Exceptions:
		return "Exceptions"
	case Async:
		return "Async and promises"
	case Generators:
		return "Generators"
	case ClassInheritance:
		return "Class inheritance"
	case Reflection:
		return "Reflection and prototypes"
	case Callbacks:
		return "Callback-shaped APIs"
	case NumberSemantics:
		return "Number semantics"
	case JSON:
		return "JSON round-trips"
	case IntegerSemantics:
		return "Integer width and overflow"
	case DivisionSemantics:
		return "Division and modulo"
	case UnorderedIteration:
		return "Hash iteration order"
	case Pointers:
		return "Pointers and manual memory"
	case Concurrency:
		return "Concurrency"
	case NullReferences:
		return "Null references"
	case Monkeypatching:
		return "Runtime changes to code"
	case AlreadyCompiled:
		return "Already compiled (numba, Cython, JAX)"
	case ArrayParameters:
		return "numpy array parameters"
	case PlatformSpecific:
		return "Platform-specific C (asm, volatile, bitfields, packing)"
	case ClockAndRandom:
		return "Clock and random numbers"
	case PipelineOutput:
		return "Implicit output and the pipeline"
	case CaseInsensitive:
		return "Case-insensitive comparison"
	case LooseConversion:
		return "Implicit type conversion"
	case Intl:
		return "Intl and locale-aware strings"
	case DateParsing:
		return "Date parsing"
	case WebApis:
		return "URL and encoding APIs"
	case SwiftTraps:
		return "Runtime traps (overflow, `!`, index out of range)"
	case GraphemeStrings:
		return "Strings counted in grapheme clusters"
	case DoubleFormatting:
		return "Double to text"
	case SharedState:
		return "State outside the arguments (globals, environment)"
	default:
		return "Global and app state"
	}
}

// Guidance says what to do about the risk in a Go port.
func (r Risk) Guidance() string {
	return strings.Join(strings.Fields(guidance[r]), " ")
}

var guidance = [count]string{
	StringOffsets: `Go strings are UTF-8 bytes: len, indexing and slicing count bytes and can cut a
		character in half, and ranging over a string yields code points. Convert offsets from the
		source's indexing units (UTF-16 units, code points, bytes) as needed and test with
		non-ASCII text.`,
	RegexSyntax: `Go's regexp is RE2: no lookaround, no backreferences and no y flag. Rewrite those
		patterns by hand (or match in two steps), and test on non-ASCII text: \d, \w, \s and \b are
		ASCII in Go, so a Python 3 or Ruby pattern, which is Unicode by default, now matches less
		(write \p{L}, \p{Nd}, [\p{L}\p{N}_]), and JS \s covers more spaces than Go's. Go's (?i)
		folds like Rust's: ſ matches s and the Kelvin sign matches k, where JS /i without u never
		does, so write the class out ([Kk]).`,
	DynamicRegex: `Patterns come from data or config, in the original language's regex syntax. RE2
		syntax differs, so user-visible behavior can change, and regexp.Compile returns an error
		where the original may have accepted the pattern. Pin it with tests on real patterns.`,
	DynamicCode: `eval, code built and run at runtime, and computed imports have no Go equivalent.
		Keep this part in the original language or replace it with an explicit registry.`,
	DynamicTyping: `Values whose shape is checked at runtime need an explicit sum type (an interface
		with a closed set of implementations) or a decoded tree of any. A type assertion that
		fails panics unless it is written with the comma-ok form.`,
	OrderedCollections: `JS Map, Set and object keys, Python dict and Ruby hashes keep insertion order.
		Go's map iterates in random order on purpose, differently on every run: use an ordered
		type (a slice of keys beside the map, or internal/jsonv's ordered object) wherever order
		reaches output, and mind that delete must also remove the key from the order. Sorting
		without a comparator (JS .sort()) compares as UTF-16 strings, not as Go's sort does.`,
	Exceptions: `Represent source exceptions with (T, error). Preserve the original exception class
		and message when errors cross the bridge, and never drop an err: the compiler does not
		make you check it.`,
	Async: `Promises become goroutines and channels, or a plain blocking call. The bridge call is
		synchronous: keep the async shell in the original and port the sync core.`,
	Generators: `Lazy generators become iter.Seq (range-over-func), or return a collected slice across
		the bridge.`,
	ClassInheritance: `Go has no inheritance: class hierarchies become interfaces plus embedding or
		composition; instanceof checks become type switches.`,
	Reflection: `Proxy, Reflect, Symbol and prototype tricks need a redesign, not a translation. Go's
		reflect cannot add methods or change a type at run time.`,
	Callbacks: `Function-typed parameters and methods cross the bridge on every call, and a C shared
		library cannot hold a function of the caller without a C trampoline. Keep boundaries
		coarse: pass data in, get data out.`,
	NumberSemantics: `JS numbers are float64; bitwise ops truncate to int32; parseInt is lenient.
		Pick Go integer types deliberately. Printing differs: ${n} gives 1e+21, 1e-7 and 0 for -0,
		where strconv.FormatFloat(x, 'f', -1, 64) and fmt do not, so write the JS rule out.
		Math.round rounds halves up (-2.5 gives -2), math.Round away from zero. toFixed rounds
		exact halves up, fmt's %.0f to even.`,
	JSON: `encoding/json writes object keys of a map sorted, escapes <, > and & as < unless the
		encoder turns it off, replaces invalid UTF-8, matches struct fields case-insensitively,
		decodes every number into float64 inside any, and prints floats its own way. Key order
		and number formatting must match the original's output if the result is user-visible:
		use internal/jsonv, or encode by hand.`,
	IntegerSemantics: `Python ints never overflow; C, Go and Java ints wrap. Go wraps silently and
		never panics, so a port that keeps int64 where the original grew into a bignum is wrong
		with no sign at run time: use math/big, or check the range and return an error.`,
	DivisionSemantics: `Python // and % floor toward negative infinity (the remainder takes the sign
		of the divisor); Go's / and % truncate toward zero. Write q := a / b; if a%b != 0 &&
		(a < 0) != (b < 0) { q-- } and r := a % b; if r != 0 && (r < 0) != (b < 0) { r += b }, and
		record negative divisors. Integer division by zero panics in Go; float division gives Inf
		or NaN.`,
	UnorderedIteration: `Set and map iteration order comes from the source language's hash function. A
		port cannot reproduce it, and Go's own map order is randomized per run, so a port that
		ranges over a map differs from itself: sort before output, or make the order part of the
		contract.`,
	Pointers: `Pointer arithmetic and manual memory become slices, indices and values. Code that
		exposes pointers across the boundary needs unsafe or cgo, isolated and explained.`,
	Concurrency: `Threads and locks need a design in Go (goroutines, channels, sync), not a
		line-by-line translation; keep concurrency in the caller where possible.`,
	NullReferences: `Any reference may be null in the source: decide per parameter whether it is a
		pointer and what nil means. A nil map panics on write, a nil slice does not, and a typed
		nil inside an interface is not == nil.`,
	Monkeypatching: `Code that rewrites classes or modules at runtime has no Go equivalent: keep it in
		the source language and port the stable parts.`,
	AlreadyCompiled: `numba, Cython and JAX already compile this code to machine code: a Go port is
		unlikely to run much faster, and Go does not vectorize. Port it for a pure Go app, not for
		speed, and profile first. Its floats may not match Go's bit for bit (fastmath, operation
		order, fused multiply-add on arm64): record with --float-tolerance.`,
	ArrayParameters: `record passes JSON values, never numpy arrays, so a function that takes
		np.ndarray gets no valid cases on the unit path. Record the app instead (app record, app
		replay), or port the function together with a caller that takes and returns plain lists.`,
	PlatformSpecific: `This C depends on its target: register access, memory layout, the compiler's
		type sizes or its assembly. A recording on this machine says nothing about the target,
		and battle-tested driver or firmware code gains little from a rewrite: keep it in C and
		port the portable logic around it.`,
	ClockAndRandom: `Results that depend on the time or on random numbers differ on every run, so a
		plain recording cannot pin them down. Record with record --pin-clock (TS/JS and Python):
		Date.now(), new Date() and Math.random (time.time, datetime.now and random) then return
		fixed values during record, diff and gate, and the port reads the same ones from
		port/pinned.go (NowMs(), Random(), a documented mulberry32). Or pass the time and the seed
		in as parameters.`,
	PipelineOutput: `Every value a PowerShell function does not assign or discard is output, not only
		what return names, and arrays unroll on the way out: no output reads as $null, one item as
		that item, ,@(x) keeps the array. $r = f ... is what callers see, so the bridge records
		and compares that value; the port returns it whole (a slice for several items).
		Write-Host text and non-terminating Write-Error records go to other streams: recorded as
		output, which a port cannot produce, so such cases fail until the function stops writing
		them.`,
	CaseInsensitive: `-eq, -ne, -like, -match, -replace, -split, -contains, -in, switch and @{} keys
		ignore case unless written -ceq, -cmatch, switch -CaseSensitive. Go's ==, strings.Contains
		and map do not: compare with strings.EqualFold or lower both sides, write regexes with
		(?i), and key maps by a folded string. Test with non-ASCII letters: .NET folds with
		invariant culture rules.`,
	LooseConversion: `PowerShell converts the right operand to the left one's type ('10' -eq 10 is
		true, 10 -eq '10.0' is true, 'a' + 1 is a1), / on two integers gives a double (5 / 2 is
		2.5), an [int] that overflows becomes a [double], and [int] casts round halves to even
		([int]2.5 is 2). $null -eq $x and $x -eq $null differ when $x is an array (the second
		filters it). Write each conversion out in Go and record cases at the edges.`,
	Intl: `Intl.Segmenter, Intl.Collator, normalize and the toLocale* methods run on the engine's
		ICU data. Go's standard library has none of it: golang.org/x/text covers collation and
		normalization with its own tables, and engines still differ at the edges (V8 splits a
		katakana compound such as "ドラゴンクエスト" with its CJK dictionary). Record CJK, Thai and
		accented inputs, and list a difference you accept in known-diffs.jsonl.`,
	DateParsing: `Date.parse and new Date(string) accept implementation-defined formats: V8 takes
		Wed, 25 Nov 2026 10:00:00 GMT, May 1, 21 and Wed Sep 1 2021 08:43:51 (Coordinated
		Universal Time), rolls 2026-02-30 over to 2 March, and reads a date-time without a zone in
		local time. time.Parse takes one layout at a time and rejects 2026-02-30. Port the formats
		the data really holds, and test them with a generator of date strings, not only the
		recorded cases: dates inside other encodings rarely come out of record or fuzz.`,
	WebApis: `new URL and URLSearchParams follow the WHATWG URL standard; Go's net/url follows
		RFC 3986: it does not lowercase or Punycode the host, keeps a default port, parses
		backslashes and some opaque paths differently, and url.Values sorts keys on Encode. atob
		validates its input before decoding, TextDecoder replaces bad UTF-8 and drops a leading
		BOM, btoa takes Latin-1: port each exactly (golang.org/x/net/idna for hosts), and record
		malformed inputs.`,
	SwiftTraps: `Swift stops the program where Go goes on: Int arithmetic that overflows (Go wraps
		silently), ! on nil, an array index out of range (Go panics, and the bridge must turn it
		into a trap), Int(x) of a Double out of range, division by zero. record keeps such a case
		as a trap, and diff compares a trap with a trap. Swift's &+, &- and &* wrap like Go's
		operators; plain + on overflow must become a checked add.`,
	GraphemeStrings: `A Swift String's count, indices, prefix, reversed and first work on grapheme
		clusters ("👍🏽" is 1, "e\u{301}" is 1), and == compares canonical equivalence ("é" equals
		"e\u{301}"). Go's range counts code points and == compares bytes: segment with a grapheme
		library (github.com/rivo/uniseg) and compare NFC forms (golang.org/x/text/unicode/norm).
		Record emoji, flags and combining marks.`,
	DoubleFormatting: `\(x), String(x) and description of a Double print the shortest digits that read
		back the same, with .0 on whole numbers (1.0), exponents from 1e16 and below 1e-4 (1e+16,
		1e-05), and inf, -inf, nan. strconv.FormatFloat(x, 'g', -1, 64) and fmt's %v print 1,
		1e+16 and 1e-05 their own way. Write Swift's rules out in the port and record whole
		numbers, tiny and huge values.`,
	SharedState: `A function that reads or changes a module, package or global variable, or reads
		the environment, does not depend on its arguments alone: a port owns a second copy of
		the variable (other code of the source module no longer sees its changes) and a recording
		holds this machine's value. bridge keeps such an export in the source language; port it
		together with the state, or pass the state in as a parameter.`,
	AppState: `The result depends on state the running app owns: a singleton reached through a
		static accessor (LocaleManager.instance(), getInstance()) or a static field that
		changes. A port has no such state to read, so bridge keeps a function that reads it,
		directly or through the unit's other functions, in the original. Port the pure part with
		that state as parameters (the locale, the visitor id) and leave the read in the caller.`,
}
