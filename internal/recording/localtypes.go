package recording

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/lang/python"
	"github.com/boracomet/go-anything/internal/syntax"
	"unicode/utf16"
	"unicode/utf8"
)

// LocalType is a type a source file declares, which a parameter's type may name
// (rust-anything's `LocalType`).
type LocalType struct {
	Name string
	// Text is the whole declaration (an interface) or what the name stands for (an alias).
	Text string
	// Alias: the name stands for Text.
	Alias bool
}

// PythonTypes are the `@dataclass` classes of a Python file and of the .py files beside it
// (rust-anything's `python_types`): a parameter typed as one gets an instance, which the driver
// builds from `{"$object": name, "attrs": {..}}`.
func PythonTypes(root, file string) []LocalType {
	path := filepath.Join(root, file)
	files := []string{path}
	if entries, err := os.ReadDir(filepath.Dir(path)); err == nil {
		var siblings []string
		for _, e := range entries {
			p := filepath.Join(filepath.Dir(path), e.Name())
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".py") && p != path {
				siblings = append(siblings, p)
			}
		}
		sort.Strings(siblings)
		files = append(files, siblings...)
	}
	var out []LocalType
	for _, f := range files {
		if raw, err := os.ReadFile(f); err == nil {
			if text, ok := decodeSourceBytes(raw); ok {
				out = append(out, DataclassTypes([]byte(text))...)
			}
		}
	}
	return out
}

// decodeSourceBytes decodes UTF-8 (stripping a leading BOM) or UTF-16LE/BE with BOM.
func decodeSourceBytes(data []byte) (string, bool) {
	if len(data) >= 3 && data[0] == 0xef && data[1] == 0xbb && data[2] == 0xbf {
		data = data[3:]
	}
	if utf8.Valid(data) {
		return string(data), true
	}
	if len(data) >= 2 && (len(data)-2)%2 == 0 {
		le := data[0] == 0xff && data[1] == 0xfe
		be := data[0] == 0xfe && data[1] == 0xff
		if le || be {
			body := data[2:]
			units := make([]uint16, len(body)/2)
			for i := range units {
				if le {
					units[i] = uint16(body[2*i]) | uint16(body[2*i+1])<<8
				} else {
					units[i] = uint16(body[2*i])<<8 | uint16(body[2*i+1])
				}
			}
			return string(utf16.Decode(units)), true
		}
	}
	return "", false
}

// DataclassTypes are the top-level `@dataclass` classes of a Python source, each as the shape
// `{ $object: "Name"; attrs: { field: type; with_default?: type } }` (rust-anything's
// `lang::python::dataclass_types`). ClassVar fields are left out.
func DataclassTypes(source []byte) []LocalType {
	tree, err := syntax.Parse(syntax.Python, source)
	if err != nil {
		return nil
	}
	defer tree.Close()
	var out []LocalType
	for _, item := range syntax.NamedChildren(tree.Root()) {
		def := item
		var decorators []string
		if item.Kind() == "decorated_definition" {
			for _, d := range syntax.NamedChildren(item) {
				if d.Kind() == "decorator" {
					decorators = append(decorators, syntax.Text(d, source))
				}
			}
			if d := syntax.Field(item, "definition"); d != nil {
				def = d
			}
		}
		dataclass := false
		for _, d := range decorators {
			dataclass = dataclass || strings.Contains(d, "dataclass")
		}
		if def.Kind() != "class_definition" || !dataclass {
			continue
		}
		name := syntax.Field(def, "name")
		if name == nil {
			continue
		}
		var fields []string
		if body := syntax.Field(def, "body"); body != nil {
			for _, st := range syntax.NamedChildren(body) {
				var assignment *sitter.Node
				for _, n := range syntax.NamedChildren(st) {
					if n.Kind() == "assignment" {
						assignment = n
						break
					}
				}
				if assignment == nil {
					continue
				}
				left, ty := syntax.Field(assignment, "left"), syntax.Field(assignment, "type")
				if left == nil || ty == nil {
					continue
				}
				hint := syntax.Text(ty, source)
				if strings.HasPrefix(hint, "ClassVar") || strings.HasPrefix(hint, "typing.ClassVar") {
					continue
				}
				optional := ""
				if syntax.Field(assignment, "right") != nil {
					optional = "?"
				}
				fields = append(fields, fmt.Sprintf("%s%s: %s", syntax.Text(left, source), optional, python.ToTSType(hint)))
			}
		}
		n := syntax.Text(name, source)
		out = append(out, LocalType{Name: n, Text: fmt.Sprintf("{ $object: %q; attrs: { %s } }", n, strings.Join(fields, "; ")), Alias: true})
	}
	return out
}
