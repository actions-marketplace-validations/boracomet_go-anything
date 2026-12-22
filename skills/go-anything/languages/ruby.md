# Ruby ports

The port is a C shared library. The wrapper the original's callers load is `ruby/<name>.rb` in the
port module: it loads the library through Fiddle (part of Ruby 3 and later), reopens the original's
modules and redefines each ported module function with the original's parameter list. Load it
after the original files: `require "textkit"` then `require "<module>/ruby/textkit_go"`. There is no
`enable` for Ruby (rust-anything has none either): `shadow` writes `shadow/<name>_shadow.rb`, which
you require after the original to run both and compare.

## What `bridge` makes of a function

Only module functions cross: `def self.name`, methods after `module_function` (or named by
`module_function :name`), methods of a module that calls `extend self`, and methods inside
`class << self`. Instance methods of classes stay in Ruby. Types come from YARD tags:

- `@param name [String]` is `string`, `[Integer]` is `int64`, `[Float]` or `[Numeric]` is
  `float64`, `[Boolean]` is `bool`, `[Array<Integer>]` is `[]int64`, `[Hash{String => Integer}]`
  is a `goany.Value` parameter (and a `*goany.Map[int64]` result), `[String, nil]` is `*string`.
- An untagged parameter takes its default's type (`sep = "-"` is `string`), else `float64` when the
  body does arithmetic with it, else `goany.Value`.
- `*args`, `**options`, `&block`, a method that `yield`s, a name ending in `!` or `=`, a Symbol in a
  tag, `$stderr`/`STDOUT`/`warn`, `Time.now` and `rand`, `ENV`, and `@`/`@@` variables keep the
  function in Ruby, each with its reason.
- A parameter the body changes in place (`s << "!"`, `xs.sort!`, `h[k] = v`) is a pointer, and a
  function that prints (`puts`, `print`, `pp`, `$stdout`) takes `stdout *strings.Builder` last. A
  Ruby String changes in place, unlike a Python or JS one.

## Constructs

- **Errors**: return `errors.New("ArgumentError: message")`: the wrapper raises the class the text
  names, `Textkit::ParseError` included (it is looked up by name), else a `RuntimeError` of the
  whole text. Recordings keep the class in `error_type` and the message in `error`; `diff` compares
  the class, and the message after `record --messages`.
- **nil**: `slug[0, -1]` is `nil` in Ruby, and the next method call on it raises `NoMethodError`:
  port that raise (`errors.New("NoMethodError: ...")`), not a Go panic.
- **Numbers**: Ruby integers never overflow. Past int64 the recording holds `{"$int": "digits"}`
  and the port wraps: list it in `known-diffs.jsonl` (`"when": "int-beyond-int64"`) or compute with
  `math/big`. Callers pass Integers where Floats go: `[1, 2].sum / 2` is `1`, an Integer. A
  parameter that can be either is a `goany.Value`.
- **Symbols and hashes**: inside JSON values a Symbol is `{"$sym": "name"}` and a Hash with keys
  that are not Strings is `{"$hash": [[k, v], ..]}`.

## Traps

- **Division**: `/` and `%` on Integers floor (`-7 / 2` is `-4`); Go truncates.
- **Case mapping**: `downcase` lowers each character alone (`ΣΑΣ` is `σασ`) and `İ` becomes `i̇`
  (two characters); `upcase` maps `ß` to `SS`; `capitalize` title-cases the first character.
- **Whitespace**: `split` with no argument and `\s` in a regex are ASCII whitespace only.
- **`String#sum`** is a byte checksum, not a numeric sum: a method that takes any value meets it.
- **Array#sum** adds Integers exactly and Floats with Kahan-Babuska compensation.

## Proven on

`demo/ruby-shellwords`: Ruby's own `shellwords.rb` (Ruby 4.0.7), 671/671 recorded cases with
error messages compared, `gate` passes, and a caller, unchanged, prints the same bytes on the port.
