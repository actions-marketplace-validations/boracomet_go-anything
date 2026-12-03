// Port of Prettier 3.10.1 src/language-graphql/printer-graphql.js, print/arguments.js,
// print/description.js, print/directives.js, print/selection-set.js, print/sequence.js,
// print/variable-definitions.js, utilities/has-explicit-operation.js, loc.js and
// parser-graphql.js (parseComments), and the parts of src/main/ast-to-doc.js
// (callPluginPrintFunction) and src/main/print-ignored.js the GraphQL printer goes through.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
// graphql-js is MIT licensed, Copyright (c) GraphQL Contributors (LICENSE-graphql-js).
package graphql

import (
	"strings"

	"format_go/port/doc"
	"format_go/port/options"
)

type printer struct {
	text     string
	o        *options.Options
	comments *Comments
	err      error
}

func (p *printer) fail(err error) {
	if p.err == nil {
		p.err = err
	}
}

// print is mainPrint + callPluginPrintFunction for one node (nil prints "").
func (p *printer) print(n *Node) doc.Doc {
	if n == nil {
		return ""
	}
	var d doc.Doc
	if p.hasPrettierIgnore(n) {
		p.comments.MarkPrintedInRange(n.Start, n.End)
		d = p.text[n.Start:n.End]
	} else {
		d = p.genericPrint(n)
	}
	if len(p.comments.Of(n)) > 0 {
		d = p.comments.PrintComments(n, d)
	}
	return d
}

func (p *printer) hasPrettierIgnore(n *Node) bool {
	for _, c := range p.comments.Of(n) {
		if jsTrim(c.Value) == "prettier-ignore" {
			return true
		}
	}
	return false
}

func (p *printer) printAll(ns []*Node) []doc.Doc {
	out := make([]doc.Doc, len(ns))
	for i, n := range ns {
		out[i] = p.print(n)
	}
	return out
}

// printSequence is print/sequence.js.
func (p *printer) printSequence(ns []*Node) []doc.Doc {
	out := make([]doc.Doc, len(ns))
	for i, n := range ns {
		printed := p.print(n)
		if i < len(ns)-1 && isNextLineEmpty(p.text, n.End) {
			out[i] = []doc.Doc{printed, doc.Hardline}
		} else {
			out[i] = printed
		}
	}
	return out
}

func joinParts(sep doc.Doc, docs []doc.Doc) []doc.Doc { return doc.Join(sep, docs) }

func (p *printer) hasExplicitOperation(n *Node) bool { return p.text[n.Start] != '{' }

// printDescription is print/description.js.
func (p *printer) printDescription(n *Node) doc.Doc {
	if n.Description == nil {
		return ""
	}
	parts := []doc.Doc{p.print(n.Description)}
	if n.Kind == "InputValueDefinition" && !n.Description.Block {
		parts = append(parts, doc.LineD)
	} else {
		parts = append(parts, doc.Hardline)
	}
	return parts
}

// printDirectives is print/directives.js.
func (p *printer) printDirectives(n *Node) doc.Doc {
	if len(n.Directives) == 0 {
		return ""
	}
	printed := joinParts(doc.LineD, p.printAll(n.Directives))
	if n.Kind == "FragmentDefinition" || n.Kind == "OperationDefinition" {
		return doc.GroupB([]doc.Doc{doc.LineD, printed})
	}
	return []doc.Doc{" ", doc.GroupB(doc.IndentB([]doc.Doc{doc.Softline, printed}))}
}

// printArguments is print/arguments.js.
func (p *printer) printArguments(n *Node) doc.Doc {
	if len(n.Arguments) == 0 {
		return ""
	}
	return doc.GroupB([]doc.Doc{
		"(",
		doc.IndentB([]doc.Doc{
			doc.Softline,
			joinParts([]doc.Doc{doc.IfBreakB("", ", "), doc.Softline}, p.printSequence(n.Arguments)),
		}),
		doc.Softline,
		")",
	})
}

// printVariableDefinitions is print/variable-definitions.js.
func (p *printer) printVariableDefinitions(n *Node) doc.Doc {
	if len(n.VariableDefinitions) == 0 {
		return ""
	}
	return doc.GroupB([]doc.Doc{
		"(",
		doc.IndentB([]doc.Doc{
			doc.Softline,
			joinParts([]doc.Doc{doc.IfBreakB("", ", "), doc.Softline}, p.printAll(n.VariableDefinitions)),
		}),
		doc.Softline,
		")",
	})
}

// printSelectionSet is print/selection-set.js printSelectionSet.
func (p *printer) printSelectionSet(n *Node) doc.Doc {
	parts := []doc.Doc{"{"}
	if len(n.Selections) > 0 {
		parts = append(parts,
			doc.IndentB([]doc.Doc{doc.Hardline, joinParts(doc.Hardline, p.printSequence(n.Selections))}),
			doc.Hardline)
	} else if dangling := p.comments.PrintDanglingComments(n, DanglingOptions{Indent: true}); dangling != nil {
		parts = append(parts, dangling, doc.Hardline)
	}
	return append(parts, "}")
}

// printSelectionSetField is print/selection-set.js printSelectionSetField. Its
// OperationDefinition branch tests node.type, which GraphQL nodes do not have, so it never
// applies.
func (p *printer) printSelectionSetField(n *Node) doc.Doc {
	if n.SelectionSet == nil {
		return ""
	}
	return []doc.Doc{" ", p.print(n.SelectionSet)}
}

func (p *printer) printBlockBody(ns []*Node) doc.Doc {
	return []doc.Doc{
		" {",
		doc.IndentB([]doc.Doc{doc.Hardline, joinParts(doc.Hardline, p.printSequence(ns))}),
		doc.Hardline,
		"}",
	}
}

func (p *printer) genericPrint(n *Node) doc.Doc {
	switch n.Kind {
	case "Document":
		return append(joinParts(doc.Hardline, p.printSequence(n.Definitions)), doc.Hardline)

	case "OperationDefinition":
		hasOperation := p.hasExplicitOperation(n)
		hasName := n.Name != nil
		parts := []doc.Doc{p.printDescription(n)}
		if hasOperation {
			parts = append(parts, n.Value)
		} else {
			parts = append(parts, "")
		}
		if hasOperation && hasName {
			parts = append(parts, []doc.Doc{" ", p.print(n.Name)})
		} else {
			parts = append(parts, "")
		}
		if hasOperation && !hasName && len(n.VariableDefinitions) > 0 {
			parts = append(parts, " ")
		} else {
			parts = append(parts, "")
		}
		parts = append(parts, p.printVariableDefinitions(n), p.printDirectives(n))
		if !hasOperation && !hasName {
			parts = append(parts, "")
		} else {
			parts = append(parts, " ")
		}
		return append(parts, p.print(n.SelectionSet))

	case "FragmentDefinition":
		return []doc.Doc{
			p.printDescription(n),
			"fragment ",
			p.print(n.Name),
			p.printVariableDefinitions(n),
			" on ",
			p.print(n.TypeCondition),
			p.printDirectives(n),
			p.printSelectionSetField(n),
		}

	case "SelectionSet":
		return p.printSelectionSet(n)

	case "Field":
		var alias doc.Doc = ""
		if n.Alias != nil {
			alias = []doc.Doc{p.print(n.Alias), ": "}
		}
		return doc.GroupB([]doc.Doc{
			alias,
			p.print(n.Name),
			p.printArguments(n),
			p.printDirectives(n),
			p.printSelectionSetField(n),
		})

	case "Name":
		return n.Value

	case "StringValue":
		if n.Block {
			lines := strings.Split(strings.ReplaceAll(n.Value, `"""`, `\"""`), "\n")
			if len(lines) == 1 {
				lines[0] = jsTrim(lines[0])
			}
			allEmpty := true
			for _, l := range lines {
				if l != "" {
					allEmpty = false
				}
			}
			if allEmpty {
				lines = nil
			}
			parts := []doc.Doc{`"""`}
			for _, l := range lines {
				parts = append(parts, l)
			}
			parts = append(parts, `"""`)
			return joinParts(doc.Hardline, parts)
		}
		v := strings.NewReplacer(`"`, `\"`, `\`, `\\`, "\r", `\r`, "\n", `\n`).Replace(n.Value)
		return []doc.Doc{`"`, v, `"`}

	case "IntValue", "FloatValue", "EnumValue":
		return n.Value

	case "BooleanValue":
		if n.Bool {
			return "true"
		}
		return "false"

	case "NullValue":
		return "null"

	case "Variable":
		return []doc.Doc{"$", p.print(n.Name)}

	case "ListValue":
		var body doc.Doc = ""
		if len(n.Values) > 0 {
			body = doc.IndentB([]doc.Doc{
				doc.Softline,
				joinParts([]doc.Doc{doc.IfBreakB("", ", "), doc.Softline}, p.printAll(n.Values)),
			})
		}
		return doc.GroupB([]doc.Doc{
			"[",
			orEmpty(p.comments.PrintDanglingComments(n, DanglingOptions{Indent: true})),
			body,
			doc.Softline,
			"]",
		})

	case "ObjectValue":
		bracketSpace := ""
		if p.o.BracketSpacing && len(n.Fields) > 0 {
			bracketSpace = " "
		}
		var body doc.Doc = ""
		if len(n.Fields) > 0 {
			body = doc.IndentB([]doc.Doc{
				doc.Softline,
				joinParts([]doc.Doc{doc.IfBreakB("", ", "), doc.Softline}, p.printAll(n.Fields)),
			})
		}
		return doc.GroupB([]doc.Doc{
			"{",
			bracketSpace,
			orEmpty(p.comments.PrintDanglingComments(n, DanglingOptions{Indent: true})),
			body,
			doc.Softline,
			doc.IfBreakB("", bracketSpace),
			"}",
		})

	case "ObjectField", "Argument", "FragmentArgument":
		return []doc.Doc{p.print(n.Name), ": ", p.print(n.ValueNode)}

	case "Directive":
		return []doc.Doc{"@", p.print(n.Name), p.printArguments(n)}

	case "NamedType":
		return p.print(n.Name)

	case "VariableDefinition":
		var def doc.Doc = ""
		if n.DefaultValue != nil {
			def = []doc.Doc{" = ", p.print(n.DefaultValue)}
		}
		return []doc.Doc{
			p.printDescription(n),
			p.print(n.Variable),
			": ",
			p.print(n.Type),
			def,
			p.printDirectives(n),
		}

	case "ObjectTypeExtension", "ObjectTypeDefinition", "InputObjectTypeExtension",
		"InputObjectTypeDefinition", "InterfaceTypeExtension", "InterfaceTypeDefinition":
		kind := n.Kind
		var parts []doc.Doc
		if strings.HasSuffix(kind, "TypeDefinition") {
			parts = append(parts, p.printDescription(n))
		} else {
			parts = append(parts, "extend ")
		}
		switch {
		case strings.HasPrefix(kind, "ObjectType"):
			parts = append(parts, "type")
		case strings.HasPrefix(kind, "InputObjectType"):
			parts = append(parts, "input")
		default:
			parts = append(parts, "interface")
		}
		parts = append(parts, " ", p.print(n.Name))
		if !strings.HasPrefix(kind, "InputObjectType") && len(n.Interfaces) > 0 {
			parts = append(parts, " implements ",
				doc.IndentB([]doc.Doc{doc.GroupB(joinParts([]doc.Doc{" &", doc.LineD}, p.printAll(n.Interfaces)))}))
		}
		parts = append(parts, p.printDirectives(n))
		if len(n.Fields) > 0 {
			parts = append(parts, p.printBlockBody(n.Fields))
		}
		return parts

	case "FieldDefinition":
		return []doc.Doc{
			p.printDescription(n),
			p.print(n.Name),
			p.printArguments(n),
			": ",
			p.print(n.Type),
			p.printDirectives(n),
		}

	case "DirectiveDefinition":
		repeatable := ""
		if n.Repeatable {
			repeatable = " repeatable"
		}
		parts := []doc.Doc{
			p.printDescription(n),
			"directive ",
			"@",
			p.print(n.Name),
			p.printArguments(n),
			p.printDirectives(n),
			repeatable,
			" on ",
		}
		return append(parts, joinParts(" | ", p.printAll(n.Locations))...)

	case "DirectiveExtension":
		return []doc.Doc{"extend directive @", p.print(n.Name), p.printDirectives(n)}

	case "EnumTypeExtension", "EnumTypeDefinition":
		ext := ""
		if n.Kind == "EnumTypeExtension" {
			ext = "extend "
		}
		var body doc.Doc = ""
		if len(n.Values) > 0 {
			body = p.printBlockBody(n.Values)
		}
		return []doc.Doc{p.printDescription(n), ext, "enum ", p.print(n.Name), p.printDirectives(n), body}

	case "EnumValueDefinition":
		return []doc.Doc{p.printDescription(n), p.print(n.Name), p.printDirectives(n)}

	case "InputValueDefinition":
		var def doc.Doc = ""
		if n.DefaultValue != nil {
			def = []doc.Doc{" = ", p.print(n.DefaultValue)}
		}
		return []doc.Doc{
			p.printDescription(n),
			p.print(n.Name),
			": ",
			p.print(n.Type),
			def,
			p.printDirectives(n),
		}

	case "SchemaExtension":
		parts := []doc.Doc{"extend schema", p.printDirectives(n)}
		if len(n.OperationTypes) > 0 {
			body := p.printBlockBody(n.OperationTypes).([]doc.Doc)
			parts = append(parts, body...)
		}
		return parts

	case "SchemaDefinition":
		var body doc.Doc = ""
		if len(n.OperationTypes) > 0 {
			body = doc.IndentB([]doc.Doc{doc.Hardline, joinParts(doc.Hardline, p.printSequence(n.OperationTypes))})
		}
		return []doc.Doc{p.printDescription(n), "schema", p.printDirectives(n), " {", body, doc.Hardline, "}"}

	case "OperationTypeDefinition":
		return []doc.Doc{n.Value, ": ", p.print(n.Type)}

	case "FragmentSpread":
		return []doc.Doc{"...", p.print(n.Name), p.printArguments(n), p.printDirectives(n)}

	case "InlineFragment":
		var cond doc.Doc = ""
		if n.TypeCondition != nil {
			cond = []doc.Doc{" on ", p.print(n.TypeCondition)}
		}
		return []doc.Doc{"...", cond, p.printDirectives(n), p.printSelectionSetField(n)}

	case "UnionTypeExtension", "UnionTypeDefinition":
		ext := ""
		if n.Kind == "UnionTypeExtension" {
			ext = "extend "
		}
		var types doc.Doc = ""
		if len(n.Types) > 0 {
			types = []doc.Doc{
				" =",
				doc.IfBreakB("", " "),
				doc.IndentB([]doc.Doc{
					doc.IfBreakB([]doc.Doc{doc.LineD, "| "}, ""),
					joinParts([]doc.Doc{doc.LineD, "| "}, p.printAll(n.Types)),
				}),
			}
		}
		return doc.GroupB([]doc.Doc{
			p.printDescription(n),
			doc.GroupB([]doc.Doc{ext, "union ", p.print(n.Name), p.printDirectives(n), types}),
		})

	case "ScalarTypeExtension", "ScalarTypeDefinition":
		ext := ""
		if n.Kind == "ScalarTypeExtension" {
			ext = "extend "
		}
		return []doc.Doc{p.printDescription(n), ext, "scalar ", p.print(n.Name), p.printDirectives(n)}

	case "NonNullType":
		return []doc.Doc{p.print(n.Type), "!"}

	case "ListType":
		return []doc.Doc{"[", p.print(n.Type), "]"}
	}
	p.fail(options.Unsupported("graphql node %s", n.Kind))
	return ""
}

func orEmpty(d doc.Doc) doc.Doc {
	if d == nil {
		return ""
	}
	return d
}
