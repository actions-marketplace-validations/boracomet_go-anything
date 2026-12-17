package kotlin

import (
	"fmt"
	"strings"
)

// Type is a Kotlin type as the bridge reads it: `Map<String, List<Int>>?` is
// {Head: "Map", Args: [{Head: "String"}, {Head: "List", Args: [{Head: "Int"}]}], Nullable: true}.
// A projection `out T` in a parameter reads as T.
type Type struct {
	Head     string
	Args     []Type
	Nullable bool
}

// String is the type as Kotlin writes it.
func (t Type) String() string {
	s := t.Head
	if len(t.Args) > 0 {
		parts := make([]string, len(t.Args))
		for i, a := range t.Args {
			parts[i] = a.String()
		}
		s += "<" + strings.Join(parts, ", ") + ">"
	}
	if t.Nullable {
		s += "?"
	}
	return s
}

// splitTop splits a generic argument list at top-level commas.
func splitTop(text string) []string {
	var out []string
	depth := 0
	var cur strings.Builder
	for _, c := range text {
		switch c {
		case '<', '(':
			depth++
		case '>', ')':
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
	if s := strings.TrimSpace(cur.String()); s != "" {
		out = append(out, s)
	}
	return out
}

func stripKeyword(s, kw string) (string, bool) {
	rest, ok := strings.CutPrefix(s, kw)
	if !ok || rest == "" || (rest[0] != ' ' && rest[0] != '\t') {
		return "", false
	}
	return strings.TrimSpace(rest), true
}

// collectionHeads are the list-like heads the bridge carries, each crossing as a JSON array.
var collectionHeads = map[string]bool{"List": true, "MutableList": true, "Collection": true, "Iterable": true, "ArrayList": true}

// primitiveArrays are Kotlin's primitive arrays the bridge carries, with their element type.
var primitiveArrays = map[string]string{"IntArray": "Int", "LongArray": "Long", "DoubleArray": "Double", "BooleanArray": "Boolean"}

// Packages that Kotlin or its JVM type mappings use for the types the bridge carries as JSON
// values. A name with a package in front of it that is not one of these is a project class
// (`com.acme.String`). Refused types are deliberately absent, so their own reasons stay.
var typePackages = func() map[string][][]string {
	kotlin := [][]string{{"kotlin"}}
	kotlinOrLang := [][]string{{"kotlin"}, {"java", "lang"}}
	collections := [][]string{{"kotlin", "collections"}}
	collectionsOrLang := [][]string{{"kotlin", "collections"}, {"java", "lang"}}
	collectionsOrUtil := [][]string{{"kotlin", "collections"}, {"java", "util"}}
	m := map[string][][]string{}
	for _, n := range []string{"String", "CharSequence", "Long", "Short", "Byte", "Float", "Double", "Boolean"} {
		m[n] = kotlinOrLang
	}
	for _, n := range []string{"Int", "Unit", "Nothing", "Array", "IntArray", "LongArray", "DoubleArray", "BooleanArray"} {
		m[n] = kotlin
	}
	m["MutableList"], m["MutableMap"] = collections, collections
	m["Iterable"] = collectionsOrLang
	for _, n := range []string{"List", "Collection", "Map", "ArrayList", "LinkedHashSet", "LinkedHashMap", "HashMap"} {
		m[n] = collectionsOrUtil
	}
	return m
}()

// inTypePackage accepts an unqualified name, or one whose every package segment (trimmed, a
// backtick escape removed) is one of packages.
func inTypePackage(qualified string, packages [][]string) bool {
	i := strings.LastIndex(qualified, ".")
	if i < 0 {
		return true
	}
	var segments []string
	for _, seg := range strings.Split(qualified[:i], ".") {
		seg = strings.TrimSpace(seg)
		if len(seg) >= 2 && seg[0] == '`' && seg[len(seg)-1] == '`' {
			seg = seg[1 : len(seg)-1]
		}
		segments = append(segments, seg)
	}
	for _, p := range packages {
		if strings.Join(p, ".") == strings.Join(segments, ".") {
			return true
		}
	}
	return false
}

// ParseType reads a Kotlin type the bridge can carry, or says why it cannot, in rust-anything's
// words (`kotlin_to_ts`). inParam accepts a covariant `out T` projection, as a parameter may.
func ParseType(t string, inParam bool) (Type, error) {
	t = strings.TrimSpace(t)
	if t == "*" {
		return Type{}, fmt.Errorf("takes or returns `Any`: values of any type")
	}
	if bound, ok := stripKeyword(t, "out"); ok {
		if inParam && bound != "" {
			return ParseType(bound, true)
		}
		return Type{}, fmt.Errorf("uses a projection `%s`", t)
	}
	if _, ok := stripKeyword(t, "in"); ok {
		return Type{}, fmt.Errorf("uses a projection `%s`", t)
	}
	if strings.Contains(t, "->") {
		return Type{}, fmt.Errorf("takes or returns a function")
	}
	if inner, ok := strings.CutSuffix(t, "?"); ok {
		in, err := ParseType(inner, inParam)
		if err != nil {
			return Type{}, err
		}
		if in.Nullable {
			return Type{}, fmt.Errorf("uses `%s`", t)
		}
		in.Nullable = true
		return in, nil
	}
	if strings.HasPrefix(t, "(") && strings.HasSuffix(t, ")") {
		return ParseType(t[1:len(t)-1], inParam)
	}
	head, args := t, []string(nil)
	if i := strings.Index(t, "<"); i >= 0 && strings.HasSuffix(t, ">") {
		head, args = t[:i], splitTop(t[i+1:len(t)-1])
	}
	qualified := strings.TrimSpace(head)
	head = strings.TrimSpace(qualified[strings.LastIndex(qualified, ".")+1:])
	if packages := typePackages[head]; packages != nil && !inTypePackage(qualified, packages) {
		return Type{}, fmt.Errorf("uses the class `%s`", head)
	}
	arg := func(i int) (Type, error) {
		if i >= len(args) {
			return Type{}, fmt.Errorf("raw `%s`", head)
		}
		return ParseType(args[i], inParam)
	}
	switch head {
	case "String", "CharSequence", "Int", "Long", "Short", "Byte", "Float", "Double", "Boolean", "Unit", "Nothing":
		if head == "CharSequence" {
			head = "String"
		}
		return Type{Head: head}, nil
	case "IntArray", "LongArray", "DoubleArray", "BooleanArray":
		return Type{Head: head}, nil
	case "List", "MutableList", "Collection", "Iterable", "ArrayList", "Array":
		a, err := arg(0)
		if err != nil {
			return Type{}, err
		}
		return Type{Head: head, Args: []Type{a}}, nil
	case "Map", "MutableMap", "LinkedHashMap", "HashMap":
		k, err := arg(0)
		if err != nil {
			return Type{}, err
		}
		if k.Head != "String" || k.Nullable {
			return Type{}, fmt.Errorf("`%s`: JSON object keys are strings", t)
		}
		v, err := arg(1)
		if err != nil {
			return Type{}, err
		}
		return Type{Head: head, Args: []Type{k, v}}, nil
	case "ByteArray", "ShortArray", "FloatArray":
		return Type{}, fmt.Errorf("uses `%s`, which the Java wire cannot carry yet", head)
	case "CharArray":
		return Type{}, fmt.Errorf("uses `CharArray`, UTF-16 code units")
	case "UInt", "ULong", "UShort", "UByte":
		return Type{}, fmt.Errorf("uses `%s`, an unsigned type the Java wire cannot carry", head)
	case "Char":
		return Type{}, fmt.Errorf("uses `Char`, a UTF-16 code unit")
	case "Any":
		return Type{}, fmt.Errorf("takes or returns `Any`: values of any type")
	case "Set", "MutableSet", "HashSet":
		return Type{}, fmt.Errorf("uses `%s`, an unordered collection", head)
	case "Sequence", "Iterator":
		return Type{}, fmt.Errorf("uses `%s`, a lazy sequence", head)
	case "Pair", "Triple":
		return Type{}, fmt.Errorf("uses `%s`, no tuple in the dialect", head)
	case "Function0", "Function1", "Function2":
		return Type{}, fmt.Errorf("takes or returns a function")
	}
	return Type{}, fmt.Errorf("uses the class `%s`", head)
}

// TS is the type in the TS-like dialect (docs/wire.md, "Types").
func (t Type) TS() string {
	var s string
	switch t.Head {
	case "String":
		s = "string"
	case "Int", "Long", "Short", "Byte":
		s = "int"
	case "Float", "Double":
		s = "number"
	case "Boolean":
		s = "boolean"
	case "Unit", "Nothing":
		s = "void"
	case "IntArray", "LongArray":
		s = "int[]"
	case "DoubleArray":
		s = "number[]"
	case "BooleanArray":
		s = "boolean[]"
	case "Map", "MutableMap", "LinkedHashMap", "HashMap":
		s = "Record<string, " + t.Args[1].TS() + ">"
	default: // the list-like heads and Array
		inner := t.Args[0].TS()
		if strings.Contains(inner, " ") {
			inner = "(" + inner + ")"
		}
		s = inner + "[]"
	}
	if t.Nullable {
		s += " | undefined"
	}
	return s
}

// IsCollection reports whether a value of the type changes under the caller when a function
// changes it: arrays, lists and maps (a String, a number and a Boolean do not).
func (t Type) IsCollection() bool {
	if primitiveArrays[t.Head] != "" || t.Head == "Array" || collectionHeads[t.Head] {
		return true
	}
	switch t.Head {
	case "Map", "MutableMap", "LinkedHashMap", "HashMap":
		return true
	}
	return false
}

// IsList is a list-like head, which crosses as a JSON array and is read into a Kotlin list.
func (t Type) IsList() bool { return collectionHeads[t.Head] }

// IsMap is a map head, which crosses as a JSON object.
func (t Type) IsMap() bool {
	switch t.Head {
	case "Map", "MutableMap", "LinkedHashMap", "HashMap":
		return true
	}
	return false
}

// PrimitiveArrayElem is the element type of a primitive array head (`IntArray`: `Int`), or "".
func (t Type) PrimitiveArrayElem() string { return primitiveArrays[t.Head] }
