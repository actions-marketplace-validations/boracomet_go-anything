package swift

import (
	"fmt"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/syntax"
)

// splitTop splits at top-level commas (outside `<>`, `[]` and `()`).
func splitTop(text string) []string {
	var out []string
	depth := 0
	var cur strings.Builder
	for _, c := range text {
		switch c {
		case '<', '[', '(':
			depth++
		case '>', ']', ')':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(cur.String()))
				cur.Reset()
				continue
			}
		}
		cur.WriteRune(c)
	}
	if strings.TrimSpace(cur.String()) != "" {
		out = append(out, strings.TrimSpace(cur.String()))
	}
	return out
}

// topColon is the position of the top-level `:` of a dictionary type's inside, `K: V`.
func topColon(text string) int {
	depth := 0
	for i, c := range text {
		switch c {
		case '<', '[', '(':
			depth++
		case '>', ']', ')':
			depth--
		case ':':
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func element(inner string, reason string) (string, string) {
	if reason != "" {
		return "", reason
	}
	if strings.Contains(inner, " ") {
		return "(" + inner + ")[]", ""
	}
	return inner + "[]", ""
}

func dictionary(key, value, whole string) (string, string) {
	k, why := ToTS(key)
	if why != "" {
		return "", why
	}
	if k != "string" {
		return "", fmt.Sprintf("`%s`: JSON object keys are strings", whole)
	}
	v, why := ToTS(value)
	if why != "" {
		return "", why
	}
	return "Record<string, " + v + ">", ""
}

// ToTS is a Swift type in the TS-like dialect, or why the bridge cannot carry it.
func ToTS(t string) (ts, reason string) {
	t = strings.TrimSpace(t)
	switch {
	case strings.Contains(t, "->"):
		return "", "takes or returns a closure"
	case strings.HasPrefix(t, "inout "):
		return "", "takes an `inout` parameter"
	case strings.HasPrefix(t, "some ") || strings.HasPrefix(t, "any "):
		return "", fmt.Sprintf("uses an existential or opaque type `%s`", t)
	}
	if inner, ok := cutOptional(t); ok {
		i, why := ToTS(inner)
		if why != "" {
			return "", why
		}
		return i + " | undefined", ""
	}
	if inside, ok := strings.CutPrefix(t, "["); ok && strings.HasSuffix(inside, "]") {
		inside = strings.TrimSuffix(inside, "]")
		if i := topColon(inside); i >= 0 {
			return dictionary(inside[:i], inside[i+1:], t)
		}
		i, why := ToTS(inside)
		return element(i, why)
	}
	if strings.HasPrefix(t, "(") {
		if t == "()" {
			return "void", ""
		}
		return "", "uses a tuple"
	}
	head, args := t, []string(nil)
	if i := strings.Index(t, "<"); i >= 0 && strings.HasSuffix(t, ">") {
		head, args = t[:i], splitTop(t[i+1:len(t)-1])
	}
	head = strings.TrimSpace(head)
	head = strings.TrimPrefix(head, "Swift.")
	arg := func(i int) (string, string) {
		if i >= len(args) {
			return "", fmt.Sprintf("raw `%s`", head)
		}
		return ToTS(args[i])
	}
	switch head {
	case "String":
		return "string", ""
	case "Int", "Int64", "Int32", "Int16", "Int8", "UInt32", "UInt16", "UInt8":
		return "int", ""
	case "UInt", "UInt64":
		// Above Int64.max: the port takes uint64, which keeps the whole range, and the wrapper's
		// codec reads and writes it (rust-anything's `unsigned_port_type` gives its port u64).
		return "uint", ""
	case "Double", "Float", "Float64", "Float32":
		return "number", ""
	case "Bool":
		return "boolean", ""
	case "Void", "Never":
		return "void", ""
	case "Optional":
		a, why := arg(0)
		if why != "" {
			return "", why
		}
		return a + " | undefined", ""
	case "Array", "ContiguousArray":
		a, why := arg(0)
		return element(a, why)
	case "Dictionary":
		if len(args) == 2 {
			return dictionary(args[0], args[1], t)
		}
		return "", fmt.Sprintf("raw `%s`", head)
	case "Set":
		return "", "uses a `Set`, whose order changes from run to run"
	case "Character":
		return "", "uses a `Character`: one grapheme cluster"
	case "Substring":
		return "", "uses a `Substring`, which shares its string's storage"
	case "Any", "AnyObject":
		return "", "takes or returns `Any`: values of any type"
	case "Decimal":
		return "", "uses `Decimal`, a decimal no JSON number keeps exactly"
	case "Date", "URL", "Data", "UUID":
		return "", fmt.Sprintf("uses the Foundation type `%s`", head)
	}
	return "", lang.UsesClass(head)
}

func cutOptional(t string) (string, bool) {
	if s, ok := strings.CutSuffix(t, "?"); ok {
		return s, true
	}
	return strings.CutSuffix(t, "!")
}

// Param is one parameter of a Swift function as declared.
type Param struct {
	// Label is the argument label callers write; "" for `_`.
	Label string
	// Name is the name inside the function.
	Name     string
	Type     string
	Default  string
	Variadic bool
}

// Sig is a Swift function declaration, read from its text.
type Sig struct {
	Name     string
	Params   []Param
	Throws   bool
	Rethrows bool
	// TypedThrows is `throws(ParseError)`; `throws(any Error)` is an ordinary throwing function.
	TypedThrows     bool
	TypedThrowsText string
	Async           bool
	Generic         bool
	// Ret is the result type as written; `Void` when there is none.
	Ret string
}

func readSignature(fn *sitter.Node, s []byte) (Sig, bool) {
	nameNode := syntax.Field(fn, "name")
	if nameNode == nil {
		return Sig{}, false
	}
	sig := Sig{Name: syntax.Text(nameNode, s)}
	ret, afterArrow := "", false
	cs := syntax.Children(fn)
	for i, child := range cs {
		field := fn.FieldNameForChild(uint32(i))
		switch {
		case child.Kind() == "parameter":
			p, ok := readParam(child, s)
			if !ok {
				return Sig{}, false
			}
			sig.Params = append(sig.Params, p)
		case field == "default_value":
			if n := len(sig.Params); n > 0 {
				sig.Params[n-1].Default = syntax.Text(child, s)
			}
		case child.Kind() == "type_parameters" || child.Kind() == "type_constraints":
			sig.Generic = true
		case child.Kind() == "async":
			sig.Async = true
		case child.Kind() == "throws" || child.Kind() == "throws_clause":
			text := strings.TrimSpace(syntax.Text(child, s))
			if strings.HasPrefix(text, "rethrows") {
				sig.Rethrows = true
			} else {
				sig.Throws = true
				if rest, ok := strings.CutPrefix(text, "throws"); ok {
					if inner := strings.TrimSpace(rest); strings.HasPrefix(inner, "(") && !strings.Contains(inner, "any Error") {
						sig.TypedThrows, sig.TypedThrowsText = true, text
					}
				}
			}
		case child.Kind() == "->":
			afterArrow = true
		case afterArrow && ret == "" && field == "name":
			ret = signatureType(child, s)
		}
	}
	sig.Ret = ret
	if sig.Ret == "" {
		sig.Ret = "Void"
	}
	return sig, true
}

// signatureType is the type written at node, an implicitly unwrapped optional (`UInt64!`, the `!`
// is the next token of the declaration, not part of the type node) read as the optional it is.
func signatureType(node *sitter.Node, s []byte) string {
	ty := strings.TrimSpace(syntax.Text(node, s))
	next := node.NextSibling()
	for next != nil && next.IsExtra() {
		next = next.NextSibling()
	}
	if next != nil && next.Kind() == "!" {
		ty += "?"
	}
	return ty
}

func readParam(p *sitter.Node, s []byte) (Param, bool) {
	var label, name, ty, modifiers string
	hasLabel, variadic := false, false
	for i, n := range syntax.Children(p) {
		field := p.FieldNameForChild(uint32(i))
		switch {
		case field == "external_name":
			label, hasLabel = syntax.Text(n, s), true
		case field == "name" && n.Kind() == "simple_identifier" && name == "":
			name = syntax.Text(n, s)
		case n.Kind() == "parameter_modifiers":
			modifiers = syntax.Text(n, s) + " "
		case n.Kind() == "...":
			variadic = true
		case field == "name":
			ty = modifiers + signatureType(n, s)
		}
	}
	if name == "" {
		return Param{}, false
	}
	switch {
	case hasLabel && label == "_":
		label = ""
	case !hasLabel:
		label = name
	}
	if ty == "" {
		ty = "Any"
	}
	return Param{Label: label, Name: name, Type: ty, Variadic: variadic}, true
}

// Signature reads a declaration back from an export's declared text (`func f(_ a: Int) throws
// -> Int`): its labels, defaults and `throws`, which the wrapper redeclares.
func Signature(prototype string) (Sig, bool) {
	source := []byte(prototype + " {}\n")
	tree, err := syntax.Parse(syntax.Swift, source)
	if err != nil {
		return Sig{}, false
	}
	defer tree.Close()
	for _, n := range syntax.NamedChildren(tree.Root()) {
		if n.Kind() == "function_declaration" {
			return readSignature(n, source)
		}
	}
	return Sig{}, false
}

// BindUnnamedParameters is a prototype whose parameters that have no internal name
// (`func pick(_: Int)`) are given one (`_ raIgnored0: Int`), so a wrapper can read their value;
// the call-site labels stay as they were. A prototype without such a parameter is returned as is.
func BindUnnamedParameters(prototype string) string {
	source := []byte(prototype + " {}\n")
	tree, err := syntax.Parse(syntax.Swift, source)
	if err != nil {
		return prototype
	}
	defer tree.Close()
	var fn *sitter.Node
	for _, n := range syntax.NamedChildren(tree.Root()) {
		if n.Kind() == "function_declaration" {
			fn = n
			break
		}
	}
	if fn == nil {
		return prototype
	}
	taken := string(source)
	type insert struct {
		at   int
		text string
	}
	var inserts []insert
	index := 0
	for _, c := range syntax.Children(fn) {
		if c.Kind() != "parameter" {
			continue
		}
		i := index
		index++
		hasLabel := false
		var name *sitter.Node
		for j, n := range syntax.Children(c) {
			field := c.FieldNameForChild(uint32(j))
			switch {
			case field == "external_name":
				hasLabel = true
			case field == "name" && n.Kind() == "simple_identifier" && name == nil:
				name = n
			}
		}
		if hasLabel || name == nil || syntax.Text(name, source) != "_" {
			continue
		}
		bound := fmt.Sprintf("raIgnored%d", i)
		for strings.Contains(taken, bound) {
			bound += "_"
		}
		inserts = append(inserts, insert{int(name.EndByte()), " " + bound})
	}
	if len(inserts) == 0 {
		return prototype
	}
	out := string(source)
	for k := len(inserts) - 1; k >= 0; k-- {
		out = out[:inserts[k].at] + inserts[k].text + out[inserts[k].at:]
	}
	return strings.TrimSuffix(out, " {}\n")
}
