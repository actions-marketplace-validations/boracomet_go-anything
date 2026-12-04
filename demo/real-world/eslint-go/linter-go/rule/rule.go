// Ports the rule-facing half of ESLint 10.15.0's linter: the rule object (`meta`, `create`),
// the rule context (lib/linter/file-context.js and runRules' context in lib/linter/linter.js),
// report descriptors (lib/linter/file-report.js) and the fixer (lib/linter/rule-fixer.js).
//
// Package rule is the API rules are written against. See MAP.md, "The rule API".
package rule

import (
	"fmt"

	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/source"
)

// Rule is a rule definition: its meta and its create function.
type Rule struct {
	Meta   Meta
	Create func(ctx *Context) Listeners
}

// Meta is a rule's meta.
type Meta struct {
	// Type is "problem", "suggestion" or "layout" (what --fix-type filters on).
	Type string
	Docs Docs
	// Fixable is "code" or "whitespace" for a rule that reports fixes, "" otherwise.
	Fixable string
	// HasSuggestions must be true for a rule that reports suggestions.
	HasSuggestions bool
	// Schema is meta.schema as JSON text: an array of option schemas (`[]` for none) or one
	// schema object. "" means meta.schema is undefined (no options allowed), "false" turns
	// validation off.
	Schema string
	// DefaultOptions is meta.defaultOptions as JSON text (an array), "" when absent.
	DefaultOptions string
	// Messages are meta.messages: messageId -> template with {{placeholders}}.
	Messages map[string]string
	// Deprecated is meta.deprecated as JSON text ("true" or an object), "" when absent.
	Deprecated string
	// ReplacedBy is meta.replacedBy (old-style deprecation).
	ReplacedBy []string
}

// Docs is meta.docs.
type Docs struct {
	Description string
	Recommended bool
	URL         string
}

// Listeners are what create returns: selector (or code path event name) -> listener. The
// listener's type depends on the key:
//
//	"Program", "CallExpression:exit", "VariableDeclarator[init!=null]", ...: func(node *ast.Node)
//	"onCodePathStart", "onCodePathEnd":                                    func(codePath *codepath.CodePath, node *ast.Node)
//	"onCodePathSegmentStart", "onCodePathSegmentEnd",
//	"onUnreachableCodePathSegmentStart", "onUnreachableCodePathSegmentEnd":  func(segment *codepath.CodePathSegment, node *ast.Node)
//	"onCodePathSegmentLoop":                                               func(fromSegment, toSegment *codepath.CodePathSegment, node *ast.Node)
type Listeners map[string]any

// LanguageOptions are context.languageOptions.
type LanguageOptions struct {
	// EcmaVersion is the normalized ecmaVersion (2026 for "latest").
	EcmaVersion int
	// SourceType is "module", "script" or "commonjs".
	SourceType string
	// ParserOptions is languageOptions.parserOptions (ecmaFeatures, and the sourceType ESLint
	// copies into it).
	ParserOptions *jsval.Object
	// Globals is languageOptions.globals (undefined: nil).
	Globals *jsval.Object
}

// EcmaFeature reads parserOptions.ecmaFeatures[name] as a boolean.
func (lo LanguageOptions) EcmaFeature(name string) bool {
	ef, _ := lo.ParserOptions.Value("ecmaFeatures").(*jsval.Object)
	return jsval.Truthy(ef.Value(name))
}

// Context is the rule context.
type Context struct {
	// ID is the rule's id ("no-debugger").
	ID string
	// Options are the rule's options (the configured ones merged with meta.defaultOptions):
	// JavaScript values as jsval describes them.
	Options []any
	// Settings are the shared settings (an empty object for CLI runs).
	Settings *jsval.Object
	// SourceCode is context.sourceCode.
	SourceCode *source.SourceCode
	// Filename is context.filename, PhysicalFilename context.physicalFilename, Cwd
	// context.cwd.
	Filename         string
	PhysicalFilename string
	Cwd              string
	LanguageOptions  LanguageOptions

	report func(d Descriptor)
}

// NewContext is used by the linter to build a context.
func NewContext(id string, options []any, report func(d Descriptor)) *Context {
	return &Context{ID: id, Options: options, report: report}
}

// Report is context.report(descriptor).
func (c *Context) Report(d Descriptor) { c.report(d) }

// Option returns Options[i] or undefined.
func (c *Context) Option(i int) any {
	if i < len(c.Options) {
		return c.Options[i]
	}
	return jsval.Undefined
}

// Descriptor is a report descriptor. Exactly one of Node, Loc and Point gives the location:
// Node reports node.loc; Loc a range ({start, end}); Point a single position (`loc: {line,
// column}`, which has no end). Exactly one of MessageID and Message gives the message.
type Descriptor struct {
	Node *ast.Node
	// Token reports token.loc (the JavaScript's `node: token`).
	Token     *ast.Token
	Loc       *ast.SourceLocation
	Point     *ast.Position
	MessageID string
	Message   string
	// Data fills the message's {{placeholders}} (nil: no data).
	Data *jsval.Object
	// Fix returns the fixes of this report (nil or empty: none). Several fixes are merged into
	// one, as the JavaScript does with an array or a generator.
	Fix     func(f *Fixer) []Fix
	Suggest []Suggestion
}

// Suggestion is one entry of a descriptor's suggest.
type Suggestion struct {
	MessageID string
	Desc      string
	Data      *jsval.Object
	Fix       func(f *Fixer) []Fix
	// Keys is the order the rule's object literal writes its keys in, for the JSON output
	// (the JavaScript spreads the object). Empty means messageId (or desc), data, fix.
	Keys []string
}

// D builds message data from key, value pairs: D("name", name, "count", 2.0).
func D(kv ...any) *jsval.Object { return jsval.Obj(kv...) }

// Fix is a fix: replace Range (UTF-16 offsets into the text without BOM) with Text.
type Fix struct {
	Range [2]int
	Text  string
}

// One wraps a single fix for a Fix function's result.
func One(f Fix) []Fix { return []Fix{f} }

// Fixer is the RuleFixer.
type Fixer struct{}

// InsertTextAfter inserts text after the node or token.
func (Fixer) InsertTextAfter(n source.Ranged, text string) Fix {
	return Fix{Range: [2]int{n.End(), n.End()}, Text: text}
}

// InsertTextAfterRange inserts text after the range.
func (Fixer) InsertTextAfterRange(r [2]int, text string) Fix {
	return Fix{Range: [2]int{r[1], r[1]}, Text: text}
}

// InsertTextBefore inserts text before the node or token.
func (Fixer) InsertTextBefore(n source.Ranged, text string) Fix {
	return Fix{Range: [2]int{n.Start(), n.Start()}, Text: text}
}

// InsertTextBeforeRange inserts text before the range.
func (Fixer) InsertTextBeforeRange(r [2]int, text string) Fix {
	return Fix{Range: [2]int{r[0], r[0]}, Text: text}
}

// ReplaceText replaces the node's or token's text.
func (Fixer) ReplaceText(n source.Ranged, text string) Fix {
	return Fix{Range: [2]int{n.Start(), n.End()}, Text: text}
}

// ReplaceTextRange replaces the text in the range.
func (Fixer) ReplaceTextRange(r [2]int, text string) Fix { return Fix{Range: r, Text: text} }

// Remove removes the node or token.
func (Fixer) Remove(n source.Ranged) Fix { return Fix{Range: [2]int{n.Start(), n.End()}} }

// RemoveRange removes the text in the range.
func (Fixer) RemoveRange(r [2]int) Fix { return Fix{Range: r} }

// Unsupported is the error that sends a run back to ESLint: something the port does not
// answer (an option, a construct, a JavaScript exception ESLint would print).
type Unsupported struct{ Reason string }

func (u *Unsupported) Error() string { return "unsupported: " + u.Reason }

// Bail stops the run with an Unsupported error: a rule calls it where it meets something it
// does not port (ESLint then runs the file).
func Bail(format string, args ...any) {
	panic(&Unsupported{Reason: fmt.Sprintf(format, args...)})
}
