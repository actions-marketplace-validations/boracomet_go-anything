package obligations

import (
	"strings"
)

// named is a name exported by a file.
type named struct {
	Name string
	Line int
	// Detail is the kind of thing exported: `value`, `enum`, `re-export`, `static method`...
	Detail *string
}

func newNamed(name string, line int, detail string) named {
	n := named{Name: name, Line: line}
	if detail != "" {
		n.Detail = &detail
	}
	return n
}

// raise is a statement that raises an error, with the function that contains it.
type raise struct {
	// Owner is the nearest named function (`Class.method`), or `(module)` at file level.
	Owner string
	Line  int
	// Statement is the exact text of the statement, whitespace collapsed to one space.
	Statement string
}

type siteAt struct {
	Line   int
	Reason string
}

type reexport struct {
	Line      int
	Specifier string
}

// fileFacts is what reading a source file gives the registry, whatever the language.
type fileFacts struct {
	ParseErrors int
	Named       []named
	// Unresolved is what is exported without being nameable.
	Unresolved []siteAt
	// RelativeReexports are the relative re-exports without a rename: the registry checks that
	// the target is inventoried.
	RelativeReexports []reexport
	// Unreadable is what the file hides from every family without naming it: nesting that is too
	// deep, a relative import whose specifier is not a literal.
	Unreadable []siteAt
	// Raises are the error-raising sites of the whole file.
	Raises []raise
}

// maxDepth is the depth beyond which a tree is no longer read: the node becomes an unenumerated
// site.
const maxDepth = 256

// collapse writes whitespace (newlines included) as one space.
func collapse(text string) string { return strings.Join(strings.Fields(text), " ") }

// dedupeLast keeps one named per name: the last assignment wins (a reassigned CommonJS export),
// at the place its first appearance held.
func dedupeLast(in []named) []named {
	var out []named
	index := map[string]int{}
	for _, n := range in {
		if i, ok := index[n.Name]; ok {
			out[i] = n
			continue
		}
		index[n.Name] = len(out)
		out = append(out, n)
	}
	return out
}

// normalize writes a path without `.` or `..`, with `/` separators; ok is false when it would
// leave the root.
func normalize(p string) (string, bool) {
	var parts []string
	for _, part := range strings.Split(p, "/") {
		switch part {
		case "", ".":
		case "..":
			if len(parts) == 0 {
				return "", false
			}
			parts = parts[:len(parts)-1]
		default:
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, "/"), true
}
