package recording

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/lang/ts"
)

// TypesOf are the types a parameter of a function in file (relative to root, the original's
// repository) can name: what a TypeScript file declares and imports, the dataclasses of a Python
// file and its neighbours. Other languages have none.
func TypesOf(m *core.Manifest, root, file string) []LocalType {
	switch m.Language {
	case core.LangPython:
		return PythonTypes(root, file)
	case core.LangTS:
		text, err := os.ReadFile(filepath.Join(root, file))
		if err != nil {
			return nil
		}
		var out []LocalType
		for _, t := range ts.TypesInScope(root, file, string(text)) {
			out = append(out, LocalType{Name: t.Name, Text: t.Text, Alias: t.Alias})
		}
		return out
	}
	return nil
}

// Fits: every argument is a value of its parameter's declared type, with the types the
// unit declares in scope (rust-anything's `call_conforms`). A rest parameter and arguments beyond
// the declared ones are not judged; an optional parameter also takes null and undefined.
func Fits(params []core.Param, args []jsonv.Value, types []LocalType) bool {
	for i, a := range args {
		if i >= len(params) || params[i].Rest {
			continue
		}
		if params[i].Optional && (a.Kind() == jsonv.Null || isMarker(a, "$undefined")) {
			continue
		}
		if !fitsShape(ParseShape(params[i].TSType), a, types, 0) {
			return false
		}
	}
	return true
}

func isMarker(v jsonv.Value, key string) bool {
	if v.Kind() != jsonv.Object {
		return false
	}
	m := v.Members()
	return len(m) == 1 && m[0].Key == key
}

// isAnyMarker: v is one of the record codec's markers (`{"$undefined": true}`, `{"$num": "NaN"}`,
// `{"$utf16": [..]}`), an object of one key that starts with `$`.
func isAnyMarker(v jsonv.Value) bool {
	m := v.Members()
	return v.Kind() == jsonv.Object && len(m) == 1 && strings.HasPrefix(m[0].Key, "$")
}

// fitsShape: v is a value of the type `s`, as far as the type says (rust-anything's `conforms`).
// A type this does not model (`unknown`, a library type, a name not in scope) accepts anything;
// deeper than a few levels nothing is judged.
func fitsShape(s Shape, v jsonv.Value, types []LocalType, depth int) bool {
	if depth > 8 {
		return true
	}
	next := depth + 1
	undefined := isMarker(v, "$undefined")
	switch s.Kind {
	case ShAny, ShBytes, ShPath:
		return true
	case ShUnion:
		if len(s.Items) == 0 {
			return true
		}
		for _, item := range s.Items {
			if fitsShape(item, v, types, next) {
				return true
			}
		}
		return false
	case ShRef:
		r := ResolveShapeIn(s.Str, s.Items, types)
		return r.Kind == ShAny || fitsShape(r, v, types, next)
	case ShUndefined:
		return undefined
	case ShNull:
		return v.Kind() == jsonv.Null
	}
	if undefined {
		return false
	}
	switch s.Kind {
	case ShStr:
		return v.Kind() == jsonv.String || isMarker(v, "$utf16")
	case ShNum:
		return v.Kind() == jsonv.Number || isMarker(v, "$num") || isMarker(v, "$float")
	case ShInt:
		return v.Kind() == jsonv.Number || isMarker(v, "$int") || isMarker(v, "$num")
	case ShBool:
		return v.Kind() == jsonv.Bool
	case ShLitStr:
		return v.Kind() == jsonv.String && v.Str() == s.Str
	case ShLitBool:
		return v.Kind() == jsonv.Bool && v.Bool() == s.Bool
	case ShLitNum:
		f, ok := v.Float()
		return ok && f == s.Num
	case ShArray:
		if v.Kind() != jsonv.Array {
			return false
		}
		for _, item := range v.Items() {
			if !fitsShape(*s.Elem, item, types, next) {
				return false
			}
		}
		return true
	case ShTuple:
		if v.Kind() != jsonv.Array {
			return false
		}
		for i, item := range v.Items() {
			if i < len(s.Items) && !fitsShape(s.Items[i], item, types, next) {
				return false
			}
		}
		return true
	case ShObject:
		if v.Kind() != jsonv.Object || isAnyMarker(v) {
			return false
		}
		absent := jsonv.ObjectValue(jsonv.Member{Key: "$undefined", Value: jsonv.BoolValue(true)})
		for _, p := range s.Props {
			if x, ok := v.Get(p.Name); ok {
				if !fitsShape(p.Shape, x, types, next) {
					return false
				}
			} else if !p.Optional && !fitsShape(p.Shape, absent, types, next) {
				return false
			}
		}
		if s.Index != nil {
			for _, m := range v.Members() {
				named := false
				for _, p := range s.Props {
					named = named || p.Name == m.Key
				}
				if !named && !fitsShape(*s.Index, m.Value, types, next) {
					return false
				}
			}
		}
		return true
	}
	return true
}
