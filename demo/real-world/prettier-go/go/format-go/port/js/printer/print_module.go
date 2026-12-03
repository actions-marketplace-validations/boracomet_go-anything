// Port of Prettier 3.10.1 src/language-js/print/module.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"strings"

	"format_go/port/doc"
	"format_go/port/js/ast"
)

// printImportDeclaration is printImportDeclaration (`ImportDeclaration`).
func (p *printer) printImportDeclaration() D {
	n := p.path.Node()
	var phase D = ""
	if ph := n.S("phase"); ph != "" {
		phase = " " + ph
	}
	return []D{
		"import",
		phase,
		p.printImportKind(n, true),
		p.printModuleSpecifiers(),
		p.printModuleSource(),
		p.printImportAttributes(),
		p.printSemicolon(),
	}
}

func isDefaultExport(n *ast.Node) bool {
	return n.Type == "ExportDefaultDeclaration" || (n.Type == "DeclareExportDeclaration" && n.B("default"))
}

// printExportDeclaration is printExportDeclaration (`ExportDefaultDeclaration`,
// `ExportNamedDeclaration`, `ExportAllDeclaration`).
func (p *printer) printExportDeclaration() D {
	n := p.path.Node()
	if n.Type == "DeclareExportDeclaration" || n.Type == "DeclareExportAllDeclaration" {
		p.unsupported("flow %s", n.Type)
	}
	var phase, def D = "", ""
	if ph := n.S("phase"); ph != "" {
		phase = " " + ph
	}
	if isDefaultExport(n) {
		def = " default"
	}
	parts := []D{
		p.printDecoratorsBeforeExport(),
		p.printDeclareToken(),
		"export",
		phase,
		def,
	}

	declaration, exported := n.N("declaration"), n.N("exported")

	if hasComment(n, cfDangling) {
		parts = append(parts, " ", p.printDanglingComments(danglingOpts{}))
		if needsHardlineAfterDanglingComment(n) {
			parts = append(parts, doc.Hardline)
		}
	}

	if declaration != nil {
		parts = append(parts, " ", p.print("declaration"))
	} else {
		parts = append(parts, printExportKind(n))
		if n.Type == "ExportAllDeclaration" || n.Type == "DeclareExportAllDeclaration" {
			parts = append(parts, " *")
			if exported != nil {
				parts = append(parts, " as ", p.print("exported"))
			}
		} else {
			parts = append(parts, p.printModuleSpecifiers())
		}
		parts = append(parts, p.printModuleSource(), p.printImportAttributes())
	}

	parts = append(parts, p.printSemicolonAfterExportDeclaration(n))
	return parts
}

var shouldOmitSemicolonAfterExport = typeCheck("ClassDeclaration", "StructDeclaration", "ComponentDeclaration",
	"FunctionDeclaration", "TSInterfaceDeclaration", "DeclareClass", "DeclareComponent", "DeclareFunction",
	"DeclareHook", "HookDeclaration", "TSDeclareFunction", "EnumDeclaration")

func (p *printer) printSemicolonAfterExportDeclaration(n *ast.Node) D {
	if n.N("declaration") == nil || (isDefaultExport(n) && !shouldOmitSemicolonAfterExport(n.N("declaration"))) {
		return p.printSemicolon()
	}
	return ""
}

func printImportOrExportKind(kind string, spaceBeforeKind bool) D {
	if kind == "" || kind == "value" {
		return ""
	}
	if spaceBeforeKind {
		return " " + kind
	}
	return kind + " "
}

// printImportKind is printImportKind(node, spaceBeforeKind) (JS default for spaceBeforeKind
// is true).
func (p *printer) printImportKind(n *ast.Node, spaceBeforeKind bool) D {
	return printImportOrExportKind(n.S("importKind"), spaceBeforeKind)
}

func printExportKind(n *ast.Node) D {
	return printImportOrExportKind(n.S("exportKind"), true)
}

func (p *printer) printModuleSource() D {
	n := p.path.Node()
	if n.N("source") == nil {
		return ""
	}
	var from D = ""
	if p.shouldPrintSpecifiers(n) {
		from = " from"
	}
	return []D{from, " ", p.print("source")}
}

func (p *printer) printModuleSpecifiers() D {
	n := p.path.Node()
	if !p.shouldPrintSpecifiers(n) {
		return ""
	}
	parts := []D{" "}
	specs := n.L("specifiers")
	if len(specs) > 0 {
		var standalone, grouped []D
		p.path.Each(func(int) {
			s := p.path.Node()
			if isNamespaceSpecifier(s) || s.Type == "ExportDefaultSpecifier" || s.Type == "ImportDefaultSpecifier" {
				standalone = append(standalone, p.print())
			} else if s.Type == "ExportSpecifier" || s.Type == "ImportSpecifier" {
				grouped = append(grouped, p.print())
			} else {
				p.unsupported("unexpected specifier %s", s.Type)
			}
		}, "specifiers")

		parts = append(parts, doc.Join(", ", standalone))

		if len(grouped) > 0 {
			if len(standalone) > 0 {
				parts = append(parts, ", ")
			}
			canBreak := len(grouped) > 1 || len(standalone) > 0
			if !canBreak {
				for _, s := range specs {
					if hasComment(s, 0) {
						canBreak = true
						break
					}
				}
			}
			if canBreak {
				var spacing D = doc.Softline
				if p.o.BracketSpacing {
					spacing = doc.LineD
				}
				parts = append(parts, doc.GroupB([]D{
					"{",
					doc.IndentB([]D{spacing, doc.Join([]D{",", doc.LineD}, grouped)}),
					p.printTrailingComma(""),
					spacing,
					"}",
				}))
			} else {
				sp := ""
				if p.o.BracketSpacing {
					sp = " "
				}
				inner := []D{"{", sp}
				inner = append(inner, grouped...)
				inner = append(inner, sp, "}")
				parts = append(parts, inner)
			}
		}
	} else {
		parts = append(parts, "{}")
	}
	return parts
}

func (p *printer) shouldPrintSpecifiers(n *ast.Node) bool {
	if n.Type != "ImportDeclaration" || len(n.L("specifiers")) > 0 || n.S("importKind") == "type" {
		return true
	}
	text := p.stripComments()[locStart(n):locStart(n.N("source"))]
	return strings.HasSuffix(trimEndJS(text), "from")
}

func (p *printer) getImportAttributesKeyword(n *ast.Node) string {
	end := locEnd(n)
	attrs := n.L("attributes")
	if len(attrs) > 0 && attrs[0] != nil {
		end = locStart(attrs[0])
	}
	between := trimStartJS(p.stripComments()[locEnd(n.N("source")):end])
	if strings.HasPrefix(between, "assert") {
		if p.o.Parser != "typescript" {
			// Babel (Prettier 3.10.1) rejects the `assert` form: a syntax error there.
			p.unsupported("import attributes with `assert` under %s", p.o.Parser)
		}
		return "assert"
	}
	if strings.HasPrefix(between, "with") {
		return "with"
	}
	if len(attrs) > 0 {
		return "with"
	}
	return ""
}

func isSingleTypeImportAttributes(n *ast.Node) bool {
	attrs := n.L("attributes")
	if len(attrs) != 1 {
		return false
	}
	a := attrs[0]
	key, value := a.N("key"), a.N("value")
	return a.Type == "ImportAttribute" &&
		((key.Type == "Identifier" && key.S("name") == "type") || (isStringLiteral(key) && key.S("value") == "type")) &&
		isStringLiteral(value) &&
		!hasComment(a, 0) && !hasComment(key, 0) && !hasComment(value, 0)
}

// printImportAttributes is printImportAttributes.
func (p *printer) printImportAttributes() D {
	n := p.path.Node()
	if n.N("source") == nil {
		return ""
	}
	keyword := p.getImportAttributesKeyword(n)
	if keyword == "" {
		return ""
	}
	attributesDoc := p.printObject()
	if isSingleTypeImportAttributes(n) {
		attributesDoc = doc.RemoveLines(attributesDoc)
	}
	return []D{" " + keyword + " ", attributesDoc}
}

// printModuleSpecifier is printModuleSpecifier (Import/Export(Default|Namespace)Specifier).
func (p *printer) printModuleSpecifier() D {
	n := p.path.Node()
	typ := n.Type
	isImportSpecifier := strings.HasPrefix(typ, "Import")
	leftProp, rightProp := "local", "exported"
	if isImportSpecifier {
		leftProp, rightProp = "imported", "local"
	}
	leftNode, rightNode := n.N(leftProp), n.N(rightProp)
	var left, right D = "", ""
	if isNamespaceSpecifier(n) {
		if n.Has("exportsFilter") && n.N("exportsFilter") != nil {
			p.unsupported("namespace specifier exportsFilter")
		}
		left = "*"
	} else if leftNode != nil {
		left = p.print(leftProp)
	}
	if rightNode != nil && !isShorthandSpecifier(n) {
		right = p.print(rightProp)
	}
	kind := n.S("exportKind")
	if typ == "ImportSpecifier" {
		kind = n.S("importKind")
	}
	var as D = ""
	if truthyDoc(left) && truthyDoc(right) {
		as = " as "
	}
	return []D{printImportOrExportKind(kind, false), left, as, right}
}
