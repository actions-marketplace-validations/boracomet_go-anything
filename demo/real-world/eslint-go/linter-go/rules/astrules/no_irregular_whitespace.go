// Ports eslint/lib/rules/no-irregular-whitespace.js (ESLint 10.15.0).

package astrules

import (
	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/rules"
)

func init() {
	rules.Register("no-irregular-whitespace", &rule.Rule{
		Meta: rule.Meta{
			Type:           "problem",
			DefaultOptions: `[{"skipComments": false, "skipJSXText": false, "skipRegExps": false, "skipStrings": true, "skipTemplates": false}]`,
			Docs: rule.Docs{
				Description: "Disallow irregular whitespace",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-irregular-whitespace",
			},
			Schema:   `[{"type": "object", "properties": {"skipComments": {"type": "boolean"}, "skipStrings": {"type": "boolean"}, "skipTemplates": {"type": "boolean"}, "skipRegExps": {"type": "boolean"}, "skipJSXText": {"type": "boolean"}}, "additionalProperties": false}]`,
			Messages: map[string]string{"noIrregularWhitespace": "Irregular whitespace not allowed."},
		},
		Create: noIrregularWhitespaceCreate,
	})
}

// isIrregularWhitespace is the class of IRREGULAR_WHITESPACE.
func isIrregularWhitespace(c uint16) bool {
	switch {
	case c == '\f', c == '\v', c == 0x85, c == 0xfeff, c == 0xa0, c == 0x1680, c == 0x180e,
		c >= 0x2000 && c <= 0x200b, c == 0x202f, c == 0x205f, c == 0x3000:
		return true
	}
	return false
}

// isIrregularLineTerminator is the class of IRREGULAR_LINE_TERMINATORS.
func isIrregularLineTerminator(c uint16) bool { return c == 0x2028 || c == 0x2029 }

// hasAllIrregulars is ALL_IRREGULARS.test(s).
func hasAllIrregulars(s string) bool {
	for _, c := range ast.UTF16(s) {
		if isIrregularWhitespace(c) || isIrregularLineTerminator(c) {
			return true
		}
	}
	return false
}

func noIrregularWhitespaceCreate(ctx *rule.Context) rule.Listeners {
	opts, _ := ctx.Option(0).(*jsval.Object)
	skipComments := jsval.Truthy(opts.Value("skipComments"))
	skipStrings := jsval.Truthy(opts.Value("skipStrings"))
	skipRegExps := jsval.Truthy(opts.Value("skipRegExps"))
	skipTemplates := jsval.Truthy(opts.Value("skipTemplates"))
	skipJSXText := jsval.Truthy(opts.Value("skipJSXText"))

	sourceCode := ctx.SourceCode
	commentNodes := sourceCode.GetAllComments()

	type wsError struct {
		node *ast.Node
		loc  ast.SourceLocation
	}
	var errors []wsError

	removeWhitespaceError := func(locStart, locEnd ast.Position) {
		kept := errors[:0:0]
		for _, e := range errors {
			s := e.loc.Start
			if s.Line < locStart.Line ||
				(s.Line == locStart.Line && s.Column < locStart.Column) ||
				(s.Line == locEnd.Line && s.Column >= locEnd.Column) ||
				s.Line > locEnd.Line {
				kept = append(kept, e)
			}
		}
		errors = kept
	}

	removeInvalidNodeErrorsInLiteral := func(node *ast.Node) {
		shouldCheckStrings := skipStrings && node.LitKind == ast.LitString
		shouldCheckRegExps := skipRegExps && node.Regex != nil
		if shouldCheckStrings || shouldCheckRegExps {
			if hasAllIrregulars(node.Raw) {
				removeWhitespaceError(node.Loc.Start, node.Loc.End)
			}
		}
	}
	removeInvalidNodeErrorsInTemplateLiteral := func(node *ast.Node) {
		if hasAllIrregulars(node.Raw) {
			removeWhitespaceError(node.Loc.Start, node.Loc.End)
		}
	}
	removeInvalidNodeErrorsInComment := func(node *ast.Token) {
		if hasAllIrregulars(node.Value) {
			removeWhitespaceError(node.Loc.Start, node.Loc.End)
		}
	}
	removeInvalidNodeErrorsInJSXText := func(node *ast.Node) {
		if hasAllIrregulars(node.Raw) {
			removeWhitespaceError(node.Loc.Start, node.Loc.End)
		}
	}

	checkForIrregularWhitespace := func(node *ast.Node) {
		for lineIndex, sourceLine := range sourceCode.Lines {
			lineNumber := lineIndex + 1
			u := ast.UTF16(sourceLine)
			for i := 0; i < len(u); {
				if !isIrregularWhitespace(u[i]) {
					i++
					continue
				}
				j := i
				for j < len(u) && isIrregularWhitespace(u[j]) {
					j++
				}
				errors = append(errors, wsError{node: node, loc: ast.SourceLocation{
					Start: ast.Position{Line: lineNumber, Column: i},
					End:   ast.Position{Line: lineNumber, Column: j},
				}})
				i = j
			}
		}
	}

	checkForIrregularLineTerminators := func(node *ast.Node) {
		src := sourceCode.Units
		sourceLines := sourceCode.Lines
		// linebreaks = source.match(LINE_BREAK): every \r\n, \r, \n,  ,  .
		var linebreaks []string
		for i := 0; i < len(src); i++ {
			switch src[i] {
			case '\r':
				if i+1 < len(src) && src[i+1] == '\n' {
					linebreaks = append(linebreaks, "\r\n")
					i++
				} else {
					linebreaks = append(linebreaks, "\r")
				}
			case '\n':
				linebreaks = append(linebreaks, "\n")
			case 0x2028:
				linebreaks = append(linebreaks, " ")
			case 0x2029:
				linebreaks = append(linebreaks, " ")
			}
		}
		lastLineIndex := -1
		for _, c := range src {
			if !isIrregularLineTerminator(c) {
				continue
			}
			m := string(rune(c))
			lineIndex := -1
			for k := lastLineIndex + 1; k < len(linebreaks); k++ {
				if linebreaks[k] == m {
					lineIndex = k
					break
				}
			}
			if lineIndex < 0 {
				rule.Bail("no-irregular-whitespace: line terminator not found")
			}
			errors = append(errors, wsError{node: node, loc: ast.SourceLocation{
				Start: ast.Position{Line: lineIndex + 1, Column: len(ast.UTF16(sourceLines[lineIndex]))},
				End:   ast.Position{Line: lineIndex + 2, Column: 0},
			}})
			lastLineIndex = lineIndex
		}
	}

	nodes := rule.Listeners{}
	if hasAllIrregulars(sourceCode.Text) {
		nodes["Program"] = func(node *ast.Node) {
			checkForIrregularWhitespace(node)
			checkForIrregularLineTerminators(node)
		}
		nodes["Literal"] = removeInvalidNodeErrorsInLiteral
		if skipTemplates {
			nodes["TemplateElement"] = removeInvalidNodeErrorsInTemplateLiteral
		}
		if skipJSXText {
			nodes["JSXText"] = removeInvalidNodeErrorsInJSXText
		}
		nodes["Program:exit"] = func(*ast.Node) {
			if skipComments {
				for _, c := range commentNodes {
					removeInvalidNodeErrorsInComment(c)
				}
			}
			for _, e := range errors {
				loc := e.loc
				ctx.Report(rule.Descriptor{Node: e.node, MessageID: "noIrregularWhitespace", Loc: &loc})
			}
		}
	}
	return nodes
}
