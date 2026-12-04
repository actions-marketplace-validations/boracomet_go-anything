package port

import (
	"fmt"
	"format_go/port/js/ast"
	"regexp"
	"strings"

	"format_go/port/doc"
	"format_go/port/js/parse"
	"format_go/port/js/printer"
	"format_go/port/options"
)

// jsDoc is the babel and typescript parsers' path: the Go parser builds typescript-estree's
// tree (for .js files too, ADR-002) and the estree printer prints it.
func jsDoc(text string, o *options.Options) (doc.Doc, error) {
	path := o.Filepath
	if o.Parser == "babel" && !jsExtension(path) {
		// Babel reads JavaScript with JSX whatever the file is called (a Markdown code block,
		// a file with another extension); the Go parser decides from the name, so name it so.
		path = "embedded.js"
	}
	prog, err := parse.ParseJS(text, path, o.Parser == "babel")
	var d doc.Doc
	if err == nil && o.Parser == "babel" {
		err = babelRejects(prog.Root)
	}
	if err == nil {
		d, err = printer.Doc(prog, o)
	}
	if err != nil && o.Parser == "babel" {
		if se := babelSyntaxError(text, path, o); se != nil {
			return nil, se
		}
	}
	return d, err
}

// babelSyntaxError is the error Prettier's babel parser (src/language-js/parse/babel.js with
// @babel/parser 8.1.0) throws for text, when the port is sure of it, else nil. Two of Babel's
// errors are answered:
//
//   - "Unexpected character 'c'." where the tokenizer meets a character no token starts with:
//     a thrown error, so it is the error when the text before it parses without one;
//   - "Missing semicolon." where semicolon() finds none: recorded, the parse goes on, and
//     Prettier throws the first recorded error once the parse ends.
//
// Both rest on what the port is built on (the port formats a text only when Babel parses it
// and Prettier prints it the same): the text before the character, or the whole text, with a
// semicolon put where each one is missing, must be a text the port formats. Babel then reads
// it without error, so the original's errors are exactly the missing semicolons Babel records
// (and the character it throws on). Prettier tries each source type and reports the first
// one's error (module, unless the file is .cjs); `await`, the only word the two read
// differently without an error code Prettier allows, makes the answer unsure, as do the
// pragmas and operators that switch Prettier to other parsers or plugins.
func babelSyntaxError(text, path string, o *options.Options) error {
	if babelUnsure.MatchString(text) || strings.Contains(text, "|>") {
		return nil
	}
	res := parse.BabelErrors(text, path)
	accepts := func(t string, semis []int) bool {
		t = insertSemicolons(t, semis)
		if strings.TrimFunc(t, jsWhitespace) == "" {
			return true
		}
		prog, err := parse.ParseJS(t, path, true)
		if err == nil {
			err = babelRejects(prog.Root)
		}
		if err == nil {
			_, err = printer.Doc(prog, o)
		}
		return err == nil
	}
	switch {
	case res.Invalid >= 0:
		prefix := text[:res.Invalid]
		pre := parse.BabelErrors(prefix, path)
		if !pre.Complete || pre.Invalid >= 0 || !accepts(prefix, pre.Semis) {
			return nil
		}
		return options.NewSyntaxError(fmt.Sprintf("Unexpected character '%c'.", res.Char), res.Invalid)
	case res.Complete && len(res.Semis) > 0:
		if !accepts(text, res.Semis) {
			return nil
		}
		return options.NewSyntaxError("Missing semicolon.", res.Semis[0])
	}
	return nil
}

// babelUnsure: `await` (read differently as module and script), a flow pragma (the babel-flow
// parser), `%A` (the v8intrinsic plugin).
var babelUnsure = regexp.MustCompile(`\bawait\b|@(?:no)?flow\b|%[A-Z]`)

func insertSemicolons(text string, at []int) string {
	if len(at) == 0 {
		return text
	}
	var b strings.Builder
	last := 0
	for _, i := range at {
		b.WriteString(text[last:i])
		b.WriteByte(';')
		last = i
	}
	b.WriteString(text[last:])
	return b.String()
}

func jsExtension(path string) bool {
	for _, e := range []string{".js", ".mjs", ".cjs", ".jsx"} {
		if strings.HasSuffix(strings.ToLower(path), e) {
			return true
		}
	}
	return false
}

// babelRejects finds what @babel/parser 8.1.0 rejects in a tree TypeScript's parser builds
// without a parse error (TypeScript leaves these to its checker): an object getter with
// parameters or a setter without exactly one ("A 'get' accessor must not have any formal
// parameters.", "A 'set' accessor must have exactly one formal parameter."), a regular
// expression with both the u and v flags, a `using` declaration binding `let`, and decorators
// on a rest parameter ("Unexpected token"), a label inside a statement with the same label
// ("Label 'a' is already declared."), and a JSX attribute set to an empty expression ("JSX
// attributes must only be assigned a non-empty expression."). The file
// then goes to Prettier.
func babelRejects(root *ast.Node) error {
	var found error
	var labels []string // the labels around the node, in its function (Babel's state.labels)
	var walk func(n *ast.Node)
	walk = func(n *ast.Node) {
		if found != nil || n == nil {
			return
		}
		switch n.Type {
		case "Property", "MethodDefinition":
			if fn := n.N("value"); fn != nil {
				params := len(fn.L("params"))
				if n.S("kind") == "get" && params != 0 || n.S("kind") == "set" && params != 1 {
					found = options.Unsupported("babel: %s accessor with %d parameters", n.S("kind"), params)
					return
				}
			}
		case "Literal":
			if re := n.N("regex"); re != nil {
				if f := re.S("flags"); strings.Contains(f, "u") && strings.Contains(f, "v") {
					found = options.Unsupported("babel: regular expression with the u and v flags")
					return
				}
			}
		case "JSXAttribute":
			if v := n.N("value"); v != nil && v.Type == "JSXExpressionContainer" && v.N("expression") != nil && v.N("expression").Type == "JSXEmptyExpression" {
				found = options.Unsupported("babel: empty JSX attribute expression")
				return
			}
		case "LabeledStatement":
			name := n.N("label").S("name")
			for _, l := range labels {
				if l == name {
					found = options.Unsupported("babel: label %q already declared", name)
					return
				}
			}
			labels = append(labels, name)
			walk(n.N("body"))
			labels = labels[:len(labels)-1]
			return
		case "FunctionDeclaration", "FunctionExpression", "ArrowFunctionExpression", "StaticBlock":
			saved := labels
			labels = nil
			n.Children(func(_ string, _ int, c *ast.Node) { walk(c) })
			labels = saved
			return
		case "RestElement":
			if len(n.L("decorators")) > 0 {
				found = options.Unsupported("babel: decorators on a rest parameter")
				return
			}
		case "VariableDeclaration":
			if k := n.S("kind"); k == "using" || k == "await using" {
				for _, d := range n.L("declarations") {
					if id := d.N("id"); id != nil && id.Type == "Identifier" && id.S("name") == "let" {
						found = options.Unsupported("babel: using binding let")
						return
					}
				}
			}
		}
		n.Children(func(_ string, _ int, c *ast.Node) { walk(c) })
	}
	walk(root)
	return found
}
