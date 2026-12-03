# linter-go: map of the port

ESLint 10.15.0 (tag `v10.15.0`, commit a2101d9) and the packages it runs on, ported to Go from
their JavaScript. Every Go file starts with a comment naming the JavaScript file(s) it ports.
Port the JavaScript, function by function, keeping its names (camelCase to Go's MixedCaps) and
its order of operations: output must be byte-identical to ESLint's.

The JavaScript is read from the clone at `/Users/boradev/Desktop/golay/.ref/eslint-work/eslint`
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
