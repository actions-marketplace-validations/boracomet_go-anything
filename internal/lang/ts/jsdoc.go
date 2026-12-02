package ts

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/syntax"
)

// Types for untyped JavaScript: JSDoc `@param`/`@returns` tags and sibling `.d.ts`
// declarations, written in the same TS dialect the TypeScript path reads.

// ParamTag is one `@param` tag.
type ParamTag struct {
	Name     string
	TSType   string // "" when the tag has no usable type
	HasType  bool
	Optional bool
}

// JsDoc is the tags of one doc comment that matter here.
type JsDoc struct {
	Params     []ParamTag
	Returns    string
	HasReturns bool
}

// Param finds the tag of a parameter.
func (d *JsDoc) Param(name string) *ParamTag {
	if d == nil {
		return nil
	}
	for i := range d.Params {
		if d.Params[i].Name == name {
			return &d.Params[i]
		}
	}
	return nil
}

// leadingDoc reads the `/** ... */` comment that ends right before offset, if any.
func leadingDoc(source string, offset int) *JsDoc {
	before := strings.TrimRight(source[:offset], " \t\r\n")
	body, ok := strings.CutSuffix(before, "*/")
	if !ok {
		return nil
	}
	start := strings.LastIndex(body, "/**")
	if start < 0 {
		return nil
	}
	body = body[start+3:]
	if strings.Contains(body, "*/") {
		return nil
	}
	return parseDoc(body)
}

type nestedTag struct {
	parent, field string
	tsType        string
	hasType       bool
	optional      bool
}

func parseDoc(body string) *JsDoc {
	var chunks []string
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimLeft(line, " \t\r")
		line = strings.TrimSpace(strings.TrimPrefix(line, "*"))
		if tag, ok := strings.CutPrefix(line, "@"); ok {
			chunks = append(chunks, tag)
		} else if len(chunks) > 0 {
			chunks[len(chunks)-1] += "\n" + line
		}
	}
	doc := &JsDoc{}
	var nested []nestedTag
	for _, chunk := range chunks {
		tag, rest := chunk, ""
		if i := strings.IndexFunc(chunk, isSpace); i >= 0 {
			tag, rest = chunk[:i], chunk[i:]
		}
		rest = strings.TrimLeftFunc(rest, isSpace)
		rawType, hasRaw := "", false
		if t, after, ok := braced(rest); ok {
			rawType, hasRaw = t, true
			rest = strings.TrimLeftFunc(after, isSpace)
		}
		switch tag {
		case "param", "arg", "argument":
			name, bracketed, ok := paramName(rest)
			if !ok {
				continue
			}
			tsType, optionalType, hasType := "", false, false
			if hasRaw {
				if t, opt, ok := ToTS(rawType); ok {
					tsType, optionalType, hasType = t, opt, true
				}
			}
			optional := bracketed || optionalType
			if parent, field, ok := strings.Cut(name, "."); ok {
				nested = append(nested, nestedTag{parent, field, tsType, hasType, optional})
			} else {
				doc.Params = append(doc.Params, ParamTag{Name: name, TSType: tsType, HasType: hasType, Optional: optional})
			}
		case "returns", "return":
			doc.Returns, doc.HasReturns = "", false
			if hasRaw {
				if t, _, ok := ToTS(rawType); ok {
					doc.Returns, doc.HasReturns = t, true
				}
			}
		}
	}
	for i := range doc.Params {
		p := &doc.Params[i]
		var fields []nestedTag
		for _, n := range nested {
			if n.parent == p.Name {
				fields = append(fields, n)
			}
		}
		if len(fields) == 0 || !(p.HasType && (p.TSType == "object" || p.TSType == "Object")) {
			continue
		}
		bad := false
		for _, f := range fields {
			if strings.Contains(f.field, ".") || !f.hasType {
				bad = true
			}
		}
		if bad {
			p.TSType, p.HasType = "", false
			continue
		}
		members := make([]string, len(fields))
		for j, f := range fields {
			opt := ""
			if f.optional {
				opt = "?"
			}
			members[j] = f.field + opt + ": " + f.tsType
		}
		p.TSType, p.HasType = "{ "+strings.Join(members, "; ")+" }", true
	}
	return doc
}

func isSpace(r rune) bool {
	return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' || r == '\v'
}

func braced(text string) (inner, after string, ok bool) {
	rest, ok := strings.CutPrefix(text, "{")
	if !ok {
		return "", "", false
	}
	depth := 1
	for i, c := range rest {
		switch c {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return rest[:i], rest[i+1:], true
			}
		}
	}
	return "", "", false
}

func paramName(text string) (name string, bracketed, ok bool) {
	if inner, found := strings.CutPrefix(text, "["); found {
		end := strings.Index(inner, "]")
		if end < 0 {
			return "", false, false
		}
		n := strings.TrimSpace(strings.SplitN(inner[:end], "=", 2)[0])
		if !validName(n) {
			return "", false, false
		}
		return n, true, true
	}
	n := text
	if i := strings.IndexFunc(text, isSpace); i >= 0 {
		n = text[:i]
	}
	n = strings.TrimRight(n, "-,")
	if !validName(n) {
		return "", false, false
	}
	return n, false, true
}

func validName(name string) bool {
	if name == "" {
		return false
	}
	for _, c := range name {
		if !(isIdentRune(c) || c == '.') {
			return false
		}
	}
	return true
}

// ToTS maps a JSDoc type to the TS dialect; ok is false for a type with no mapping (a function
// type, or text that is not a type). optional is set for `{T=}`.
func ToTS(jsdoc string) (ts string, optional, ok bool) {
	t := strings.TrimSpace(jsdoc)
	optional = strings.HasSuffix(t, "=")
	t = strings.TrimSpace(strings.TrimRight(t, "="))
	rest := strings.HasPrefix(t, "...")
	t = strings.TrimSpace(strings.TrimPrefix(t, "..."))
	if strings.Contains(t, "function(") || strings.Contains(t, "=>") {
		return "", false, false
	}
	switch t {
	case "", "*", "?":
		ts = "unknown"
	default:
		nullable, inner := false, t
		if s, found := strings.CutPrefix(t, "?"); found {
			nullable, inner = true, s
		} else if s, found := strings.CutPrefix(t, "!"); found {
			inner = s
		}
		inner = normalizeJSDoc(strings.TrimSpace(inner))
		if nullable {
			ts = "(" + inner + ") | null"
		} else {
			ts = inner
		}
	}
	if rest {
		ts = "(" + ts + ")[]"
	}
	if !isType(ts) {
		return "", false, false
	}
	return ts, optional, true
}

func normalizeJSDoc(t string) string {
	t = strings.ReplaceAll(t, "Object.<", "Record<")
	t = strings.ReplaceAll(t, ".<", "<")
	var out, word strings.Builder
	flush := func() {
		switch w := word.String(); w {
		case "String":
			out.WriteString("string")
		case "Number":
			out.WriteString("number")
		case "Boolean":
			out.WriteString("boolean")
		case "Object":
			out.WriteString("object")
		default:
			out.WriteString(w)
		}
		word.Reset()
	}
	for _, c := range t {
		if isIdentRune(c) {
			word.WriteRune(c)
		} else {
			flush()
			out.WriteRune(c)
		}
	}
	flush()
	return out.String()
}

// isType reports whether text parses as a TS type.
func isType(ts string) bool {
	tree, err := syntax.Parse(syntax.TypeScript, []byte("type __T = "+ts+";"))
	if err != nil {
		return false
	}
	defer tree.Close()
	if tree.HasError() {
		return false
	}
	return len(named(tree.Root())) == 1
}

// declarationFile finds the sibling declaration file of a JS module.
func declarationFile(root, file string) (string, bool) {
	dot := strings.LastIndex(file, ".")
	if dot < 0 {
		return "", false
	}
	stem, ext := file[:dot], file[dot+1:]
	var own string
	switch ext {
	case "mjs":
		own = "d.mts"
	case "cjs":
		own = "d.cts"
	case "js", "jsx":
		own = "d.ts"
	default:
		return "", false
	}
	for _, d := range []string{own, "d.ts", "d.mts", "d.cts"} {
		candidate := stem + "." + d
		if isFile(filepath.Join(root, filepath.FromSlash(candidate))) {
			return candidate, true
		}
	}
	return "", false
}

// applyDeclarations types the functions of a JS module from its sibling declaration file: a
// declared parameter or return type replaces `unknown`, and a function the file declares once.
func applyDeclarations(root, file string, fns []exportedFn) {
	declFile, ok := declarationFile(root, file)
	if !ok {
		return
	}
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(declFile)))
	if err != nil {
		return
	}
	declared := declaredFunctions(declFile, string(data))
	for i := range fns {
		f := &fns[i]
		var matching []*exportedFn
		for j := range declared {
			if declared[j].Name == f.Name {
				matching = append(matching, &declared[j])
			}
		}
		if len(matching) != 1 {
			continue
		}
		d := matching[0]
		for k := range f.Params {
			if k >= len(d.Params) {
				break
			}
			p, dp := &f.Params[k], d.Params[k]
			if dp.Rest != p.Rest {
				break
			}
			if dp.TSType != "unknown" {
				p.TSType = dp.TSType
			}
			p.Optional = p.Optional || dp.Optional
		}
		if d.Returns != "unknown" {
			f.Returns = d.Returns
		}
	}
}
