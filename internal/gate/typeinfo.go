package gate

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/tools/go/packages"
)

// drops is what the type checker found out about the values the port's code throws away: every
// place a value of type `error` is dropped, by the position of the statement. `problem` is why the
// types could not be read, when they could not: the `panics` check then fails and says so, it never
// falls back to judging by syntax (the comma-ok forms `v, ok := m[k]` and `b, _ := x.AsBool()` drop
// no error at all, and only types can tell them from `n, _ := strconv.Atoi(s)`).
type drops struct {
	// at maps `file:line:column` of a statement to what it drops.
	at      map[string]string
	problem string
}

func stmtKey(rel string, fset *token.FileSet, pos token.Pos) string {
	p := fset.Position(pos)
	return fmt.Sprintf("%s:%d:%d", rel, p.Line, p.Column)
}

// neverFailing are the functions whose error result is always nil, so that checking it is noise:
// the ones errcheck leaves out by default.
var neverFailing = map[string]bool{
	"fmt.Print": true, "fmt.Printf": true, "fmt.Println": true,
	"(*strings.Builder).Write": true, "(*strings.Builder).WriteByte": true, "(*strings.Builder).WriteRune": true, "(*strings.Builder).WriteString": true,
	"(*bytes.Buffer).Write": true, "(*bytes.Buffer).WriteByte": true, "(*bytes.Buffer).WriteRune": true, "(*bytes.Buffer).WriteString": true,
	"(hash.Hash).Write": true,
}

// typeDrops loads the packages the production files belong to with go/packages (the module is
// built by `go list`, so module-local imports such as the generated runtime resolve) and walks
// their syntax with the type checker's answers.
func typeDrops(moduleDir string, files []*goFile) *drops {
	d := &drops{at: map[string]string{}}
	byPath := map[string]*goFile{}
	dirs := map[string]bool{}
	for _, f := range files {
		if f.Test || f.Generated || f.AST == nil {
			continue
		}
		byPath[f.Path] = f
		dirs[filepath.Dir(f.Path)] = true
	}
	if len(dirs) == 0 {
		return d
	}
	var patterns []string
	for dir := range dirs {
		rel, err := filepath.Rel(moduleDir, dir)
		if err != nil {
			d.problem = err.Error()
			return d
		}
		patterns = append(patterns, "./"+filepath.ToSlash(rel))
	}
	sort.Strings(patterns)
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles | packages.NeedImports |
			packages.NeedDeps | packages.NeedTypes | packages.NeedSyntax | packages.NeedTypesInfo | packages.NeedTypesSizes,
		Dir: moduleDir,
		Env: append(osEnviron(), "GOWORK=off", "GOFLAGS=-mod=mod"),
	}
	pkgs, err := packages.Load(cfg, patterns...)
	if err != nil {
		d.problem = "go/packages could not load the port: " + err.Error()
		return d
	}
	var errs []string
	for _, p := range pkgs {
		for _, e := range p.Errors {
			errs = append(errs, e.Error())
		}
	}
	if len(errs) > 0 {
		sort.Strings(errs)
		if len(errs) > 5 {
			errs = append(errs[:5], fmt.Sprintf("%d more", len(errs)-5))
		}
		d.problem = "the port does not type-check, so what it drops cannot be told: " + strings.Join(errs, "; ")
		return d
	}
	errType := types.Universe.Lookup("error").Type().Underlying().(*types.Interface)
	isError := func(t types.Type) bool {
		if t == nil {
			return false
		}
		if _, ok := t.Underlying().(*types.Tuple); ok {
			return false
		}
		return types.Implements(t, errType)
	}
	for _, p := range pkgs {
		for i, sf := range p.Syntax {
			name := p.CompiledGoFiles[i]
			if i < len(p.GoFiles) {
				name = p.GoFiles[i]
			}
			f := byPath[name]
			if f == nil {
				// A file go list named that the walk did not (cgo output, say): not the port's text.
				continue
			}
			info := p.TypesInfo
			ast.Inspect(sf, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.AssignStmt:
					for i, lhs := range x.Lhs {
						if !isBlank(lhs) {
							continue
						}
						t := assignedType(info, x, i)
						if isError(t) {
							what := "`_ =` drops an error"
							if len(x.Lhs) > 1 {
								what = "`, _ :=` drops an error"
							}
							d.at[stmtKey(f.Rel, p.Fset, x.Pos())] = what
						}
					}
				case *ast.ExprStmt:
					call, ok := x.X.(*ast.CallExpr)
					if !ok {
						return true
					}
					tv, ok := info.Types[call]
					if !ok || tv.IsType() || tv.Type == nil {
						return true
					}
					returnsErr := false
					if tup, ok := tv.Type.(*types.Tuple); ok {
						for j := 0; j < tup.Len(); j++ {
							returnsErr = returnsErr || isError(tup.At(j).Type())
						}
					} else {
						returnsErr = isError(tv.Type)
					}
					if returnsErr && !neverFails(info, call) {
						d.at[stmtKey(f.Rel, p.Fset, x.Pos())] = "an unchecked error"
					}
				}
				return true
			})
		}
	}
	return d
}

// assignedType is the type of the value the i-th left-hand side receives.
func assignedType(info *types.Info, as *ast.AssignStmt, i int) types.Type {
	if len(as.Rhs) == len(as.Lhs) {
		return info.TypeOf(as.Rhs[i])
	}
	if len(as.Rhs) != 1 {
		return nil
	}
	t := info.TypeOf(as.Rhs[0])
	if tup, ok := t.(*types.Tuple); ok {
		if i < tup.Len() {
			return tup.At(i).Type()
		}
		return nil
	}
	// A comma-ok form (map index, type assertion, channel receive): the second value is a bool.
	return types.Typ[types.Bool]
}

// calledFunc is the function a call names, when it names one.
func calledFunc(info *types.Info, call *ast.CallExpr) *types.Func {
	var id *ast.Ident
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		id = fun
	case *ast.SelectorExpr:
		id = fun.Sel
	default:
		return nil
	}
	fn, _ := info.Uses[id].(*types.Func)
	return fn
}

func osEnviron() []string { return os.Environ() }

// neverFails: the call is one errcheck leaves out because its error is always nil: fmt.Print*, a
// write to a strings.Builder or bytes.Buffer, and fmt.Fprint* into one of those.
func neverFails(info *types.Info, call *ast.CallExpr) bool {
	fn := calledFunc(info, call)
	if fn == nil {
		return false
	}
	name := fn.FullName()
	if neverFailing[name] {
		return true
	}
	switch name {
	case "fmt.Fprint", "fmt.Fprintf", "fmt.Fprintln":
		if len(call.Args) > 0 {
			switch info.TypeOf(call.Args[0]).String() {
			case "*strings.Builder", "*bytes.Buffer":
				return true
			}
		}
	}
	return false
}
