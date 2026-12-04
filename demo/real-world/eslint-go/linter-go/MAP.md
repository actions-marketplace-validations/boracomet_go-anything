# linter-go: map of the port

ESLint 10.15.0 (tag `v10.15.0`, commit a2101d9) and the packages it runs on, ported to Go from
their JavaScript. Every Go file starts with a comment naming the JavaScript file(s) it ports.
Port the JavaScript, function by function, keeping its names (camelCase to Go's MixedCaps) and
its order of operations: output must be byte-identical to ESLint's.

The JavaScript is read from the clone at `.ref/eslint-work/eslint` (the repository root's `.ref`, made by `scripts/setup.sh`; tests find it through `internal/workdir` or `$GO_ANYTHING_ESLINT_WORK`)
(`lib/`, and `node_modules/` for the packages), never copied as JavaScript into the repo.
rust-anything's Rust port (`.ref/rust-anything/demo/real-world/eslint-rs`) may be read for where
the traps are, never copied: port from the JavaScript.

| Package | Ports | Versions |
| --- | --- | --- |
| `ast` | ESTree nodes, tokens, comments; eslint-visitor-keys; `DecodeESTree` reads espree's JSON | eslint-visitor-keys 5.0.1 |
| `parser` | acorn's parser and tokenizer, acorn-jsx, espree's token translation and options | acorn 8.19.0, acorn-jsx 5.3.2, espree 11.2.0 |
| `regexpp` | @eslint-community/regexpp: `RegExpParser`, `RegExpValidator`, `visitRegExpAST`, the AST | 4.12.3 |
| `scope` | eslint-scope: `analyze`, ScopeManager, Scope, Variable, Reference, Definition | 9.1.2 |
| `codepath` | `lib/linter/code-path-analysis/*` | ESLint 10.15.0 |
| `jsval` | JavaScript value semantics the others need: `Number#toString`, `String()`, `JSON.stringify` of strings | |
| `source` | `lib/languages/js/source-code/` (SourceCode, token store) | |
| `rule` | the rule API: rule meta, `context`, `report` descriptors, the fixer | |
| `linter` | `lib/linter/` (traverser, esquery subset, directives, report translator, verify, fix loop), config from flags, rule option validation (ajv subset with `useDefaults`) | |
| `cli` | `lib/cli.js` on the stdin path, `translate-cli-options`, levn for `--rule`, the `json` and `stylish` formatters, exit codes | |
| `eslintutils` | @eslint-community/eslint-utils: `getStaticValue`, `ReferenceTracker`, `getPropertyName`, `isParenthesized`, ... | 4.10.1 |
| `rules` | one file per rule (`lib/rules/<name>.js` -> `rules/<name_with_underscores>.go`), `rules/astutils.go` (`lib/rules/utils/ast-utils.js` and the other utils) | |
| `cmd/check` | runs recorded CLI cases through `cli.Run` in process and diffs them | |

## Conventions

- Text: JavaScript strings are UTF-16. Ranges and columns are UTF-16 code units everywhere.
  `source.SourceCode` keeps the text as a Go string and as `[]uint16`, with `Slice(start, end)`
  taking UTF-16 offsets. Names and literal values are Go strings; a lone surrogate is kept as
  its WTF-8 bytes (`ast.WTF8`, `ast.UTF16`).
- Numbers are float64 with JavaScript's semantics; formatting a number for output goes through
  `jsval.NumberToString` (JavaScript's `Number#toString`).
- Anything not ported (a construct, an option, a code path) must not guess: return an error
  of type `*linter.Unsupported` (or the package's own `Unsupported` error) so the run goes to
  ESLint. A wrong answer is worse than a fallback.
- No dependencies outside the standard library.
- Before handing back: `gofmt -l .` prints nothing for your package, `go vet ./<pkg>/...`, and
  your package's tests pass. Only build and test your own packages (other packages may be
  half-written while you work). Do not commit; do not edit other packages' files (say what you
  need instead).

## The scope API (eslint-scope, pinned so `source`, `linter` and `rules` can be written beside it)

```go
package scope

type ScopeManager struct {
	Scopes      []*Scope
	GlobalScope *Scope
	// unexported: node -> scopes, declared variables
}
func Analyze(program *ast.Node, opts Options) *ScopeManager
type Options struct {
	EcmaVersion int  // 3, 5, 6..17 as eslint-scope gets it (ESLint passes languageOptions.ecmaVersion, 2015+ as a year: 2026 -> pass as given)
	SourceType  string // "script", "module", "commonjs"
	ChildVisitorKeys map[string][]string // ast.VisitorKeys
	Fallback  string // "iteration"
	Nodejs    bool   // globalReturn (ESLint sets nodejsScope from ecmaFeatures.globalReturn || sourceType commonjs)
	ImpliedStrict bool
	JSXPragma  string; JSXFragmentPragma string // ESLint 10 passes jsx: true and these (null) - check eslint's languages/js/index.js
}
func (m *ScopeManager) Acquire(node *ast.Node, inner bool) *Scope
func (m *ScopeManager) GetDeclaredVariables(node *ast.Node) []*Variable
func (m *ScopeManager) IsGlobalReturn() bool; IsModule() bool; IsImpliedStrict() bool; IsStrictModeSupported() bool; IsES6() bool
func (m *ScopeManager) AddGlobals(names []string) // eslint-scope 9's addGlobals, used by ESLint for configured globals

type Scope struct {
	Type          string // "global", "module", "function", "function-expression-name", "block", "switch", "catch", "with", "for", "class", "class-field-initializer", "class-static-block"
	IsStrict      bool
	Upper         *Scope
	ChildScopes   []*Scope
	VariableScope *Scope
	Block         *ast.Node
	Variables     []*Variable          // in declaration order
	Set           map[string]*Variable // name -> variable
	References    []*Reference
	Through       []*Reference
	FunctionExpressionScope bool
	DynamicFlag   bool // scope.dynamic
	Implicit      struct{ Set map[string]*Variable; Variables []*Variable; Left []*Reference } // global scope only
}
func (s *Scope) IsStatic() bool; IsArgumentsMaterialized() bool; IsThisMaterialized() bool; Resolve(ident *ast.Node) *Variable; IsUsedName(name string) bool

type Variable struct {
	Name        string
	Identifiers []*ast.Node
	References  []*Reference
	Defs        []*Definition
	Scope       *Scope
	// set by ESLint, not eslint-scope:
	EslintUsed bool; EslintImplicitGlobalSetting string; EslintExplicitGlobal bool
	EslintExplicitGlobalComments []*ast.Token; Writeable *bool
	// ESLint's linter also attaches these through languages/js/source-code (addDeclaredGlobals)
}

type Reference struct {
	Identifier *ast.Node
	From       *Scope
	Tainted    bool
	Resolved   *Variable
	Flag       int // READ 1, WRITE 2, RW 3
	WriteExpr  *ast.Node
	Partial    bool
	Init       bool // init is undefined unless a write: keep InitSet too
	InitSet    bool
}
func (r *Reference) IsStatic() bool; IsWrite() bool; IsRead() bool; IsReadOnly() bool; IsWriteOnly() bool; IsReadWrite() bool

type Definition struct {
	Type   string // "CatchClause", "ClassName", "FunctionName", "ImplicitGlobalVariable", "ImportBinding", "Parameter", "TDZ", "Variable"
	Name   *ast.Node
	Node   *ast.Node
	Parent *ast.Node // nil when undefined
	Index  int       // Parameter: index; -1 when undefined
	Kind   string    // Variable: var/let/const/using/await using
	Rest   bool      // Parameter: rest
}
```

Ports may add methods and fields; they must not rename or remove these.

## The rule API (package `rule`, run by `linter`)

A rule is one file `rules/<name_with_underscores>.go` that registers itself from `init`
(`rules/registry.go` holds `Registry`; do not edit it to add a rule). Port `create` function by
function; helpers of `lib/rules/utils/ast-utils.js` go in `rules/astutils.go` under their
JavaScript names.

```go
type Rule struct {
	Meta   Meta
	Create func(ctx *Context) Listeners
}
type Meta struct {
	Type           string            // "problem" | "suggestion" | "layout" (--fix-type)
	Docs           Docs              // Description, Recommended, URL
	Fixable        string            // "code" | "whitespace" | "" (reporting a fix without it bails)
	HasSuggestions bool              // must be true to report suggestions
	Schema         string            // meta.schema as JSON text: "[]", "[{...}]", "{...}"; "" = undefined; "false"
	DefaultOptions string            // meta.defaultOptions as JSON text ("" = none)
	Messages       map[string]string // messageId -> template with {{placeholders}}
	Deprecated     string            // JSON text, "" = not deprecated
	ReplacedBy     []string
}
type Listeners map[string]any // selector or code path event -> listener (types below)

type Context struct {
	ID               string
	Options          []any // configured options merged with meta.defaultOptions, validated by Schema
	Settings         *jsval.Object
	SourceCode       *source.SourceCode
	Filename, PhysicalFilename, Cwd string
	LanguageOptions  LanguageOptions // EcmaVersion (2026 for "latest"), SourceType, ParserOptions, Globals; EcmaFeature("jsx")
}
func (c *Context) Report(d Descriptor)
func (c *Context) Option(i int) any // Options[i] or jsval.Undefined

type Descriptor struct {
	Node  *ast.Node           // location: node.loc ...
	Token *ast.Token          // ... or token.loc (the JavaScript's `node: token`)
	Loc   *ast.SourceLocation // ... or loc {start, end} (wins over Node, as in ESLint)
	Point *ast.Position       // ... or loc {line, column} (no end)
	MessageID string          // or Message
	Message   string
	Data      *jsval.Object // rule.D("name", name, "count", 2.0); ordered, String() of each value
	Fix       func(f *Fixer) []Fix // nil = no fix; several fixes are merged (array/generator)
	Suggest   []Suggestion
}
type Suggestion struct {
	MessageID, Desc string
	Data            *jsval.Object
	Fix             func(f *Fixer) []Fix
	Keys            []string // key order of the JS object literal, if not messageId, data, fix
}
type Fix struct{ Range [2]int; Text string } // UTF-16 offsets into SourceCode.Text
// Fixer: InsertTextAfter/Before(n source.Ranged, text), InsertTextAfterRange/BeforeRange(r, text),
// ReplaceText(n, text), ReplaceTextRange(r, text), Remove(n), RemoveRange(r). rule.One(fix) wraps one.

func Bail(format string, args ...any) // anything not ported: panics with *rule.Unsupported, the run goes to ESLint
```

Listener types by key:

| Key | Listener |
| --- | --- |
| any esquery selector: `"Program"`, `"CallExpression:exit"`, `"VariableDeclarator[init!=null]"`, `"MethodDefinition[kind='constructor']"`, `":function"`, `"A, B"`, `"A > B.field"`, `"*.value"`, `":not(...)"`, `":matches(...)"`, `"~"`, `"+"`, `:nth-child(n)` | `func(node *ast.Node)` |
| `onCodePathStart`, `onCodePathEnd` | `func(cp *codepath.CodePath, node *ast.Node)` |
| `onCodePathSegmentStart`, `onCodePathSegmentEnd`, `onUnreachableCodePathSegmentStart`, `onUnreachableCodePathSegmentEnd` | `func(seg *codepath.CodePathSegment, node *ast.Node)` |
| `onCodePathSegmentLoop` | `func(from, to *codepath.CodePathSegment, node *ast.Node)` |

`:has(...)` and regex attribute values bail. Listeners run in ESLint's order (selector
specificity, then rule order), interleaved with the code path events as ESLint emits them.

Option values are JavaScript values (`jsval`): `jsval.Undefined`, `nil` (null), `bool`,
`float64`, `string`, `[]any`, `*jsval.Object` (`Get`, `Value`, `Has`, `Keys`). Use
`jsval.Truthy`, `jsval.ToString`, `jsval.NumberToString` for JavaScript semantics.

`source.SourceCode` (the JavaScript's `sourceCode`): `Text`, `Units` (UTF-16), `Lines`,
`LineStartIndices`, `AST`, `ScopeManager`, `GetText(n, before, after)`, `Slice(start, end)`,
`GetLocFromIndex`, `GetIndexFromLoc`, `GetAllComments`, `GetCommentsBefore/After/Inside`,
`CommentsExistBetween`, `IsSpaceBetween`, `GetNodeByRangeIndex`, `GetScope`,
`GetDeclaredVariables`, `GetAncestors`, `MarkVariableAsUsed(name, node)`, `IsGlobalReference`,
`ParserServices`, and the token store: `GetFirstToken(s)`, `GetLastToken(s)`,
`GetTokenBefore/After`, `GetTokensBefore/After`, `GetFirstToken(s)Between`,
`GetLastToken(s)Between`, `GetTokens(n, before, after)`, `GetTokensOpts`, `GetTokensBetween`,
`GetTokenByRangeStart`. Their options are one optional `*source.Opts` (`IncludeComments`, `Skip`,
`Count`+`HasCount`, `Filter`), with shorthands `source.IncludeComments`, `source.Skip(n)`,
`source.N(count)`, `source.Filter(fn)`. A node, a token or `source.Range{a, b}` is a
`source.Ranged`. Token identity is pointer identity, as in JavaScript.

Worked example (`rules/eqeqeq.go`, abridged):

```go
func init() {
	register("eqeqeq", &rule.Rule{
		Meta: rule.Meta{
			Type: "suggestion", HasSuggestions: true, Fixable: "code",
			Schema:         `{"anyOf": [ ... ]}`,
			DefaultOptions: `["always"]`,
			Messages: map[string]string{
				"unexpected":      "Expected '{{expectedOperator}}' and instead saw '{{actualOperator}}'.",
				"replaceOperator": "Use '{{expectedOperator}}' instead of '{{actualOperator}}'.",
			},
		},
		Create: func(ctx *rule.Context) rule.Listeners {
			config := ctx.Option(0)                      // "always" | "smart" | "allow-null"
			options, _ := ctx.Option(1).(*jsval.Object)  // nil when absent; Value on nil is undefined
			sc := ctx.SourceCode
			report := func(node *ast.Node, expected string) {
				op := sc.GetFirstTokenBetween(node.Left, node.Right,
					source.Filter(func(t *ast.Token) bool { return t.Value == node.Operator }))
				loc := op.Loc
				ctx.Report(rule.Descriptor{
					Node: node, Loc: &loc, MessageID: "unexpected",
					Data: rule.D("expectedOperator", expected, "actualOperator", node.Operator),
					Fix:  func(f *rule.Fixer) []rule.Fix { return rule.One(f.ReplaceText(op, expected)) },
				})
			}
			_ = config; _ = options
			return rule.Listeners{
				"BinaryExpression": func(node *ast.Node) { /* ... */ report(node, node.Operator+"=") },
			}
		},
	})
}
```

Test a rule with `go run ./cmd/check -rule <id> <cases dir>` on recorded cases.

## Rule groups (where the 90 rules live)

The rules are split into packages so several ports can build at once. A rule file in a group
package registers itself with `rules.Register(name, rule)` from `init`; the group is linked in
by `rules/all`. Helpers from `lib/rules/utils/ast-utils.js` (and `keywords.js`) live in the
package `astutils` with exported names (`isParenthesised` -> `astutils.IsParenthesised`); if a
helper is not there yet, a group may keep a private copy under the JavaScript name until it is.
`eslintutils` is @eslint-community/eslint-utils.

| Package | Rules |
| --- | --- |
| `rules` | no-debugger, eqeqeq, no-unused-labels |
| `rules/astrules` | for-direction, no-async-promise-executor, no-case-declarations, no-compare-neg-zero, no-cond-assign, no-constant-condition, no-delete-var, no-dupe-args, no-dupe-class-members, no-dupe-else-if, no-dupe-keys, no-duplicate-case, no-empty, no-empty-pattern, no-empty-static-block, no-sparse-arrays, no-unsafe-finally, no-unsafe-negation, no-unsafe-optional-chaining, no-with, no-nonoctal-decimal-escape, no-octal, no-self-assign, no-unexpected-multiline, valid-typeof, use-isnan, require-yield, no-prototype-builtins, no-irregular-whitespace |
| `rules/regexrules` | no-control-regex, no-empty-character-class, no-invalid-regexp, no-misleading-character-class, no-regex-spaces, no-useless-backreference, no-useless-escape, no-loss-of-precision |
| `rules/scoperules` | no-class-assign, no-const-assign, no-ex-assign, no-func-assign, no-global-assign, no-import-assign, no-redeclare, no-shadow-restricted-names, no-undef, no-unused-vars, no-unassigned-vars, no-shadow, no-use-before-define |
| `rules/globalrules` | no-obj-calls, no-new-native-nonconstructor, no-alert, no-console, no-eval, no-implied-eval, radix, prefer-const, no-var, no-param-reassign |
| `rules/cparules` | constructor-super, getter-return, no-fallthrough, no-this-before-super, no-unreachable, no-useless-return, no-useless-assignment, no-setter-return, no-unused-private-class-members, no-constant-binary-expression, no-extra-boolean-cast, no-useless-catch, preserve-caught-error |
| `rules/stylerules` | curly, dot-notation, yoda, no-else-return, prefer-template, object-shorthand, no-unneeded-ternary, no-lonely-if, no-nested-ternary, no-new-wrappers, no-throw-literal, default-case, no-empty-function, no-useless-constructor |
