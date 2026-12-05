package swift

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/risks"
	"github.com/boracomet/go-anything/internal/syntax"
)

// graphemeMembers are the String members that count, index or slice by grapheme cluster.
var graphemeMembers = map[string]bool{
	"count": true, "index": true, "startIndex": true, "endIndex": true, "prefix": true, "suffix": true,
	"dropFirst": true, "dropLast": true, "reversed": true, "first": true, "last": true,
	"unicodeScalars": true, "utf16": true,
}

// hashed reports a Set or Dictionary type, generic or not (`Set<String>`, `Swift.Set<Int>`),
// and not a member type of one (`Set<Int>.Element`): its order is the hash order.
func hashed(name string) bool {
	name = strings.TrimPrefix(strings.TrimSpace(name), "Swift.")
	base := strings.TrimRight(strings.SplitN(name, "<", 2)[0], " \t")
	args := strings.TrimLeft(name[len(base):], " \t")
	return (base == "Set" || base == "Dictionary") && (args == "" || (strings.HasPrefix(args, "<") && strings.HasSuffix(args, ">")))
}

func scan(source string) *lang.FileFacts {
	facts := &lang.FileFacts{LOC: syntax.CodeLines(source, []string{"//"})}
	b := []byte(source)
	tree, err := syntax.Parse(syntax.Swift, b)
	if err != nil {
		return facts
	}
	defer tree.Close()
	root := tree.Root()
	if root.HasError() {
		facts.ParseErrors = 1
	}
	usesFloats := strings.Contains(source, "Double") || strings.Contains(source, "Float")
	add := func(r risks.Risk, n *sitter.Node) { facts.AddRisk(r, syntax.Line(n)) }
	text := func(n *sitter.Node) string { return syntax.Text(n, b) }
	op := func(n *sitter.Node) string { return text(syntax.Field(n, "op")) }
	syntax.Walk(root, func(node *sitter.Node) bool {
		switch node.Kind() {
		case "import_declaration":
			for _, c := range syntax.NamedChildren(node) {
				if c.Kind() == "identifier" {
					facts.Imports = append(facts.Imports, lang.Import{Specifier: text(c)})
					break
				}
			}
		case "throw_keyword", "catch_block", "try_operator":
			add(risks.Exceptions, node)
		case "await_expression":
			add(risks.Concurrency, node)
		case "lambda_literal":
			add(risks.Callbacks, node)
		case "for_statement", "while_statement", "repeat_while_statement":
			facts.Loops++
		case "class_declaration":
			kind := text(syntax.Field(node, "declaration_kind"))
			if kind == "actor" {
				add(risks.Concurrency, node)
			}
			if kind == "class" {
				for _, c := range syntax.NamedChildren(node) {
					if c.Kind() == "inheritance_specifier" {
						add(risks.ClassInheritance, node)
						break
					}
				}
			}
		case "multiplicative_expression", "additive_expression":
			switch op(node) {
			case "+", "-", "*", "/", "%":
				add(risks.SwiftTraps, node)
			}
		case "bitwise_operation":
			switch op(node) {
			case "<<", ">>":
				add(risks.IntegerSemantics, node)
			}
		case "custom_operator":
			switch text(node) {
			case "&+", "&-", "&*", "&<<", "&>>":
				add(risks.IntegerSemantics, node)
			}
		case "bang":
			if p := node.Parent(); p != nil && p.Kind() == "postfix_expression" {
				add(risks.SwiftTraps, node)
			}
		case "navigation_suffix":
			member := text(syntax.Field(node, "suffix"))
			if graphemeMembers[member] {
				add(risks.GraphemeStrings, node)
			}
			if member == "random" {
				add(risks.ClockAndRandom, node)
			}
		case "user_type":
			if hashed(text(node)) {
				add(risks.UnorderedIteration, node)
			}
			switch text(node) {
			case "Character", "String.Index":
				add(risks.GraphemeStrings, node)
			case "Mirror":
				add(risks.Reflection, node)
			case "NSRegularExpression", "Regex":
				add(risks.RegexSyntax, node)
			}
		case "dictionary_type":
			add(risks.UnorderedIteration, node)
		case "interpolated_expression":
			if usesFloats {
				add(risks.DoubleFormatting, node)
			}
		case "call_expression":
			kids := syntax.NamedChildren(node)
			callee := ""
			if len(kids) > 0 {
				callee = text(kids[0])
			}
			if hashed(callee) {
				add(risks.UnorderedIteration, node)
			}
			switch callee {
			case "Int", "Int32", "Int64", "UInt", "UInt8", "fatalError", "precondition":
				add(risks.SwiftTraps, node)
			case "Date", "UUID":
				add(risks.ClockAndRandom, node)
			case "Mirror":
				add(risks.Reflection, node)
			case "NSRegularExpression", "Regex":
				add(risks.RegexSyntax, node)
			case "String":
				if usesFloats {
					add(risks.DoubleFormatting, node)
				}
			case "DispatchQueue.main.async", "DispatchQueue.global", "Task":
				add(risks.Concurrency, node)
			}
		}
		return true
	})
	for _, decl := range syntax.NamedChildren(root) {
		if decl.Kind() != "function_declaration" {
			continue
		}
		for _, c := range syntax.Children(decl) {
			if c.Kind() == "async" {
				add(risks.Async, decl)
				break
			}
		}
	}
	scanEffects(source, facts)
	return facts
}
