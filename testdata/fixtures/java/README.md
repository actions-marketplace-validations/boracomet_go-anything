# Java fixture

`pom.xml`, `src/main/java/com/example/text/{Strings,Nums,ParseException}.java` and `src/test/` are
rust-anything's `tests/fixtures/java`, unchanged. `Effects.java` and `BadInputException.java` are
go-anything's own: methods that change their arguments, print, throw a checked exception or read
the clock. `go-port/port.go.tmpl` is a correct Go port of the unit, used by the end-to-end test.
rust-anything is MIT OR Apache-2.0; see NOTICE at the repository root.
