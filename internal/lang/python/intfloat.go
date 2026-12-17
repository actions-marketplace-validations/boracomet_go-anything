package python

import (
	"fmt"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/syntax"
)

// intFloatNotes finds the module-level functions with a parameter that `inferNumbers` types
// `number` (the reference's inference, kept as it is: a comparison or arithmetic with a number
// says "number") although the body tells an int from a float with `isinstance(param, int)`.
// A Go `float64` loses that difference: 3 and 3.0 are the same value, so the port cannot answer
// as the original does for one of them. The reference has the same weakness, so the export keeps
// its type; the note says that the port has to take the value as JSON (`unknown`) instead.
func intFloatNotes(root *sitter.Node, s src) []lang.Note {
	var notes []lang.Note
	for _, item := range syntax.NamedChildren(root) {
		_, def := unwrapDecorated(item, s)
		if def == nil || def.Kind() != "function_definition" {
			continue
		}
		nameNode, paramsNode, body := syntax.Field(def, "name"), syntax.Field(def, "parameters"), syntax.Field(def, "body")
		if nameNode == nil || paramsNode == nil || body == nil {
			continue
		}
		params, _ := parameters(paramsNode, s, false, nil)
		before := map[string]bool{}
		for _, p := range params {
			before[p.Name] = p.TSType == "unknown" && p.Default == ""
		}
		inferNumbers(params, body, s)
		numeric := map[string]bool{}
		for _, p := range params {
			if before[p.Name] && p.TSType == "number" {
				numeric[p.Name] = true
			}
		}
		if len(numeric) == 0 {
			continue
		}
		reported := map[string]bool{}
		syntax.Walk(body, func(n *sitter.Node) bool {
			if n.Kind() != "call" || s.text(syntax.Field(n, "function")) != "isinstance" {
				return true
			}
			args := syntax.Field(n, "arguments")
			if args == nil {
				return true
			}
			parts := syntax.NamedChildren(args)
			if len(parts) < 2 || parts[0].Kind() != "identifier" {
				return true
			}
			name := s.text(parts[0])
			kinds := s.text(parts[1])
			if !numeric[name] || reported[name] || !(strings.Contains(kinds, "int") || strings.Contains(kinds, "Integral")) || strings.Contains(kinds, "float") || strings.Contains(kinds, "Real") {
				return true
			}
			reported[name] = true
			notes = append(notes, lang.Note{
				Line: syntax.Line(n),
				Text: fmt.Sprintf("%s: `%s` is typed `number` but the body tells an int from a float with `isinstance(%s, %s)`; "+
					"a Go float64 cannot, so the port must take it as JSON (`unknown`)", s.text(nameNode), name, name, strings.TrimSpace(kinds)),
			})
			return true
		})
	}
	return notes
}
