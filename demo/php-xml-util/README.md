# php-xml-util: PEAR's XML_Util, ported to Go

The first PHP unit taken through go-anything's loop from start to finish. The original is
[XML_Util](https://pear.php.net/package/XML_Util) from PEAR (`XML/Util.php`, 963 lines, New BSD
License, Copyright (c) 2003-2008 Stephan Schmidt; the file is as `pear` installs it, its license
header untouched). rust-anything proved its PHP support on the same package.

`XML_Util` is a class that is not `final`, with `define`s beside it, so a wrapper cannot replace it
(the bridge keeps such a class in PHP and says why). Like the reference, the demo ports a facade of
plain functions over it: `xml_util_facade.php`, eight string functions that each call `XML_Util`
itself, and `cli.php`, a driver that reads one JSON call per line and prints one JSON answer per
line.

## What is here

| | |
| --- | --- |
| `XML/Util.php` | The original, unchanged |
| `xml_util_facade.php`, `cli.php`, `examples.jsonl` | The facade that is ported, and its caller |
| `gen_inputs.php`, `inputs.jsonl` | The inputs given to `record --inputs` (524 calls) |
| `go/xml-util-go/` | The port module: `port/port.go` is the port, the rest is generated or recorded |
| `check.sh` | Builds everything and runs every check |

## How it was made

```sh
go-anything analyze .
go-anything bridge . xml_util_facade.php --name xml-util-go
php gen_inputs.php > inputs.jsonl && cat examples.jsonl >> inputs.jsonl
go-anything record go/xml-util-go --inputs inputs.jsonl --messages
# write go/xml-util-go/port/port.go
go-anything build go/xml-util-go
go-anything diff go/xml-util-go
go-anything gate go/xml-util-go
```

`replace_entities`, `reverse_entities`, `create_end_element`, `create_comment`,
`create_cdata_section`, `split_qualified_name`, `is_valid_name` and `xml_declaration` are ported;
2,244 cases are recorded (349 of them throw) and `diff` matches all of them with error messages
compared. The facade's `check_mode` stays in PHP: it returns nothing, and the port carries its
check itself.

Two decisions the facade makes, which are not XML_Util's:

- The HTML mode of `replaceEntities` (`XML_UTIL_ENTITIES_HTML`, through `htmlentities()` and its
  Latin-1 tables) is left out: the facade accepts modes 0 to 2 and throws `InvalidArgumentException`
  for the others.
- `is_valid_name` answers a bool: XML_Util answers `true` or a `PEAR_Error` object.

## What the port had to carry

- PHP's `strtr` with an array replaces left to right and never looks at what it wrote
  (`&amp;lt;` reverses to `&lt;`, not `<`), which is what `strings.Replacer` does.
- XML names are matched with PCRE's POSIX classes without `/u`: ASCII only, on bytes, so `é` is
  not a letter. Go's `[[:alpha:]]` is ASCII too.
- `explode(':', $qname)[1]` keeps the second part of `a:b:c` and drops the rest.

## Switching it on

PHP cannot redefine a function once the original is loaded, so there is no `enable` and no `shadow`
for PHP (rust-anything has neither). Once `diff` passes, the app requires the generated
`go/xml-util-go/php/xml_util_go.php` where it required the original file; `cli.php` takes the path
from `XML_UTIL_FACADE`, and `check.sh` runs it both ways over the 524 calls and compares the bytes.
The wrapper loads the Go library with PHP's FFI extension: the CLI allows it by default, and a web
server needs `ffi.enable=true`.

`check.sh` puts `go/audit.jsonl` back as it found it: `gate` appends a line to it.

## Known limits

- A parameter that is not a string where the facade says `string` fails with PHP's own
  `TypeError`, in the original and in the wrapper alike, because the wrapper keeps the declared
  parameter types.
- `bench` runs, with the port timed in a child `php` (PHP cannot hold the original and the wrapper
  in one process), and says what the reference says: a call across the bridge costs about 3 µs
  here, so these small functions are slower in Go than in PHP.
