package java

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/risks"
	"github.com/boracomet/go-anything/internal/syntax"
)

// CommentPrefixes are how a Java line that is only a comment starts.
var CommentPrefixes = []string{"//", "/*", "*"}

// scan reads one Java file's imports and risks (rust-anything's `lang::java::scan`).
func scan(source string) *lang.FileFacts {
	facts := &lang.FileFacts{LOC: syntax.CodeLines(source, CommentPrefixes)}
	b := []byte(source)
	tree, err := syntax.Parse(syntax.Java, b)
	if err != nil {
		return facts
	}
	defer tree.Close()
	root := tree.Root()
	if root.HasError() {
		facts.ParseErrors = 1
	}
	add := func(r risks.Risk, n *sitter.Node) { facts.AddRisk(r, syntax.Line(n)) }
	text := func(n *sitter.Node) string { return syntax.Text(n, b) }
	// A bare `compile(x)` is the regex one only when `Pattern.compile` or `Pattern.*` is
	// statically imported; `Other.compile(x)` is some other method.
	staticCompile := false
	for _, n := range syntax.NamedChildren(root) {
		if n.Kind() != "import_declaration" {
			continue
		}
		switch strings.Join(strings.Fields(text(n)), "") {
		case "importstaticjava.util.regex.Pattern.compile;", "importstaticjava.util.regex.Pattern.*;":
			staticCompile = true
		}
	}
	syntax.Walk(root, func(node *sitter.Node) bool {
		switch node.Kind() {
		case "import_declaration":
			spec := strings.TrimSpace(strings.TrimPrefix(text(node), "import"))
			spec = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(strings.TrimPrefix(spec, "static ")), ";"))
			switch {
			case strings.HasPrefix(spec, "java.lang.reflect"):
				add(risks.Reflection, node)
			case strings.HasPrefix(spec, "java.util.concurrent"):
				add(risks.Concurrency, node)
			case strings.HasPrefix(spec, "java.util.regex"):
				add(risks.RegexSyntax, node)
			case spec == "java.util.HashMap" || spec == "java.util.HashSet":
				add(risks.UnorderedIteration, node)
			}
			facts.Imports = append(facts.Imports, lang.Import{Specifier: spec})
		case "object_creation_expression":
			// `new HashMap<>()` however it was imported (`java.util.*`, a full name).
			if t := syntax.Field(node, "type"); t != nil {
				name, _, _ := strings.Cut(text(t), "<")
				name = name[strings.LastIndex(name, ".")+1:]
				if strings.HasPrefix(name, "HashMap") || strings.HasPrefix(name, "HashSet") || strings.HasPrefix(name, "Hashtable") {
					add(risks.UnorderedIteration, node)
				}
			}
		case "synchronized_statement":
			add(risks.Concurrency, node)
		case "modifiers":
			if t := text(node); strings.Contains(t, "synchronized") || strings.Contains(t, "volatile") {
				add(risks.Concurrency, node)
			}
		case "null_literal":
			add(risks.NullReferences, node)
		case "instanceof_expression", "cast_expression":
			add(risks.DynamicTyping, node)
		case "lambda_expression", "method_reference":
			add(risks.Callbacks, node)
		case "throw_statement", "try_statement", "catch_clause":
			add(risks.Exceptions, node)
		case "superclass", "super_interfaces":
			add(risks.ClassInheritance, node)
		case "binary_expression":
			switch text(syntax.Field(node, "operator")) {
			case "/", "%":
				add(risks.DivisionSemantics, node)
			case "<<", ">>", ">>>", "*":
				add(risks.IntegerSemantics, node)
			}
		case "method_invocation":
			name := text(syntax.Field(node, "name"))
			switch name {
			case "substring", "charAt", "indexOf", "lastIndexOf", "codePointAt", "length":
				add(risks.StringOffsets, node)
			case "getClass", "forName", "getDeclaredMethod", "invoke", "newInstance":
				add(risks.Reflection, node)
			case "matches", "replaceAll", "replaceFirst", "split", "compile":
				if name == "compile" {
					isPattern := staticCompile
					if o := syntax.Field(node, "object"); o != nil {
						ot := text(o)
						isPattern = ot == "Pattern" || ot == "java.util.regex.Pattern"
					}
					if !isPattern {
						break
					}
				}
				var first *sitter.Node
				if args := syntax.Field(node, "arguments"); args != nil {
					if kids := syntax.NamedChildren(args); len(kids) > 0 {
						first = kids[0]
					}
				}
				// `"[" + chars + "]"` starts with a quote, but it is not a literal.
				if first != nil && first.Kind() == "string_literal" {
					p := strings.ReplaceAll(strings.Trim(text(first), `"`), `\\`, `\`)
					// Java's `\s` also takes the vertical tab, Go's does not; lookaround and
					// backreferences are not in RE2.
					if risks.RegexNeedsFancy(p, "") || risks.RegexClassesDifferJS(p) {
						add(risks.RegexSyntax, node)
					}
				} else {
					add(risks.DynamicRegex, node)
				}
			case "hashCode":
				add(risks.IntegerSemantics, node)
			}
			owner, ok := "Self", true
			if o := syntax.Field(node, "object"); o != nil {
				ok = o.Kind() == "identifier" || o.Kind() == "field_access"
				owner = strings.Join(strings.Fields(text(o)), "")
			}
			if ok && IsSingletonCall(owner+"."+name) {
				add(risks.AppState, node)
			}
			if unorderedFactory(node, b, name) {
				add(risks.UnorderedIteration, node)
			}
		case "field_declaration":
			if isStaticMutable(node, b) {
				add(risks.AppState, node)
			}
		case "for_statement", "enhanced_for_statement", "while_statement", "do_statement":
			facts.Loops++
		}
		return true
	})
	scanEffects(source, facts)
	return facts
}

// unorderedFactory reports `Set.of(...)`, `Map.of(...)` and the like, and `Collectors.toSet()`,
// `toMap(...)` and `groupingBy(...)`, with or without their package: a set or map whose order is
// not the order its elements were given in (`Set.of` and `Map.of` even salt it per JVM start).
// `List.of` and `Collectors.toList` keep the order, and so does a collector given a TreeMap or a
// LinkedHashMap.
func unorderedFactory(node *sitter.Node, src []byte, name string) bool {
	object := syntax.Field(node, "object")
	if object == nil {
		return false
	}
	switch object.Kind() {
	case "identifier", "field_access", "scoped_identifier":
	default:
		return false
	}
	o := strings.Join(strings.Fields(syntax.Text(object, src)), "")
	switch o[strings.LastIndex(o, ".")+1:] {
	case "Set":
		return name == "of" || name == "copyOf"
	case "Map":
		return name == "of" || name == "ofEntries" || name == "copyOf"
	case "Collectors":
		switch name {
		case "toSet":
			return true
		case "toMap", "groupingBy":
			return !orderedMapSupplier(node, src, name)
		}
	}
	return false
}

// orderedMapSupplier reports a `toMap` (fourth argument) or `groupingBy` (second of three) given
// an ordered map's constructor.
func orderedMapSupplier(node *sitter.Node, src []byte, name string) bool {
	var args []*sitter.Node
	if a := syntax.Field(node, "arguments"); a != nil {
		args = syntax.NamedChildren(a)
	}
	count, at := 3, 1
	if name == "toMap" {
		count, at = 4, 3
	}
	if len(args) != count {
		return false
	}
	supplier := syntax.Text(args[at], src)
	for _, m := range []string{"TreeMap", "LinkedHashMap", "EnumMap", "SkipListMap"} {
		if strings.Contains(supplier, m) {
			return true
		}
	}
	return false
}
