package python

import "strings"

// ToTSType maps a Python type hint into the TS-like type dialect: `list[str]` -> `string[]`,
// `Optional[int]` -> `int | undefined`, `Callable[...]` -> a function type (which keeps the
// export in Python).
func ToTSType(hint string) string {
	hint = strings.Trim(strings.TrimSpace(hint), "\"'")
	hint = strings.TrimPrefix(hint, "typing.")
	if top := splitTop(hint, '|'); len(top) > 1 {
		parts := make([]string, len(top))
		for i, p := range top {
			parts[i] = ToTSType(p)
		}
		return strings.Join(parts, " | ")
	}
	head := hint
	var args []string
	if i := strings.Index(hint, "["); i >= 0 && strings.HasSuffix(hint, "]") {
		head = hint[:i]
		args = splitTop(hint[i+1:len(hint)-1], ',')
	}
	head = strings.TrimSpace(head)
	head = strings.TrimPrefix(head, "typing.")
	arg := func(i int) string {
		if i < len(args) {
			return ToTSType(args[i])
		}
		return "unknown"
	}
	switch head {
	case "str", "Text":
		return "string"
	case "int":
		return "int"
	case "float":
		return "number"
	case "bool":
		return "boolean"
	case "bytes", "bytearray", "memoryview":
		return "pybytes"
	// A path object, not a string: code calls `.stem` and `.is_dir()` on it. The classes that
	// name a flavour (`PureWindowsPath`, `PosixPath`, ...) stay named classes: a value rebuilt
	// as `pathlib.Path` would follow this platform's rules, not theirs.
	case "Path", "PurePath", "PathLike", "pathlib.Path", "pathlib.PurePath", "os.PathLike":
		return "pypath"
	case "None", "NoneType":
		return "undefined"
	case "list", "List", "Sequence", "Iterable", "MutableSequence", "Collection":
		return wrap(arg(0)) + "[]"
	case "Optional":
		return arg(0) + " | undefined"
	case "Union":
		parts := make([]string, len(args))
		for i, a := range args {
			parts[i] = ToTSType(a)
		}
		return strings.Join(parts, " | ")
	case "dict", "Dict", "Mapping", "MutableMapping":
		if arg(0) == "string" {
			return "Record<string, " + arg(1) + ">"
		}
		return head
	case "Literal":
		parts := make([]string, len(args))
		for i, a := range args {
			parts[i] = strings.ReplaceAll(strings.TrimSpace(a), "\"", "'")
		}
		return strings.Join(parts, " | ")
	case "Callable":
		return "(...args: unknown[]) => unknown"
	case "Any", "object":
		return "unknown"
	}
	// Tuples, sets, other dicts and named classes cross as JSON.
	return head
}

func wrap(ts string) string {
	if strings.Contains(ts, "|") {
		return "(" + ts + ")"
	}
	return ts
}

// splitTop splits on sep outside brackets.
func splitTop(text string, sep rune) []string {
	var out []string
	depth := 0
	var cur strings.Builder
	for _, c := range text {
		switch c {
		case '[', '(':
			depth++
		case ']', ')':
			depth--
		}
		if c == sep && depth == 0 {
			out = append(out, strings.TrimSpace(cur.String()))
			cur.Reset()
		} else {
			cur.WriteRune(c)
		}
	}
	if s := strings.TrimSpace(cur.String()); s != "" {
		out = append(out, s)
	}
	return out
}
