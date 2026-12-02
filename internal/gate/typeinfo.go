package gate

import (
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"sync"
)

// The standard library is type-checked from source, once per process: parsing `fmt` and what it
// imports takes a second, and every gate in one process asks for it.
var (
	srcMu       sync.Mutex
	srcFset     = token.NewFileSet()
	srcImporter = importer.ForCompiler(srcFset, "source", nil)
)

// callTypes says, for every call of the port's code, whether its results end in an `error`.
// `known` holds the calls the type checker could say something about; a call outside it is
// judged by its syntax alone. Keys are `file:line:column`.
type callTypes struct {
	returnsError map[string]bool
	// neverFails holds the calls whose error is documented as always nil: fmt.Println, a write to
	// a strings.Builder or bytes.Buffer. They are not unchecked errors.
	neverFails map[string]bool
	known      map[string]bool
	// problem is why the types could not be read at all, when they could not.
	problem string
}

func callKey(f *goFile, pos token.Pos) string {
	p := f.Fset.Position(pos)
	return fmt.Sprintf("%s:%d:%d", f.Rel, p.Line, p.Column)
}

// typeCalls type-checks each folder of the port's files as a package and records which calls
// return an error. Type errors (a missing dependency, say) do not stop it: whatever was
// resolved is used.
func typeCalls(files []*goFile) *callTypes {
	srcMu.Lock()
	defer srcMu.Unlock()
	ct := &callTypes{returnsError: map[string]bool{}, neverFails: map[string]bool{}, known: map[string]bool{}}
	byDir := map[string][]*goFile{}
	var dirs []string
	for _, f := range files {
		if f.Test || f.AST == nil {
			continue
		}
		d := filepath.Dir(f.Path)
		if _, ok := byDir[d]; !ok {
			dirs = append(dirs, d)
		}
		byDir[d] = append(byDir[d], f)
	}
	errType := types.Universe.Lookup("error").Type()
	for _, dir := range dirs {
		var parsed []*ast.File
		byParsed := map[*ast.File]*goFile{}
		for _, f := range byDir[dir] {
			pf, err := parser.ParseFile(srcFset, f.Path, f.Src, parser.SkipObjectResolution)
			if err != nil || pf == nil {
				continue
			}
			parsed = append(parsed, pf)
			byParsed[pf] = f
		}
		if len(parsed) == 0 {
			continue
		}
		info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Uses: map[*ast.Ident]types.Object{}}
		conf := types.Config{Importer: srcImporter, Error: func(error) {}, FakeImportC: true}
		_, _ = conf.Check(parsed[0].Name.Name, srcFset, parsed, info)
		for pf, gf := range byParsed {
			ast.Inspect(pf, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				tv, ok := info.Types[call]
				if !ok || tv.IsType() || tv.Type == nil {
					return true
				}
				// The key uses the original parse's positions: same source, same line and column.
				p := srcFset.Position(call.Pos())
				key := fmt.Sprintf("%s:%d:%d", gf.Rel, p.Line, p.Column)
				ct.known[key] = true
				last := tv.Type
				if tup, ok := tv.Type.(*types.Tuple); ok {
					if tup.Len() == 0 {
						return true
					}
					last = tup.At(tup.Len() - 1).Type()
				}
				if types.Identical(last, errType) {
					ct.returnsError[key] = true
					if fn := calledFunc(info, call); fn != nil && neverFailing[fn.FullName()] {
						ct.neverFails[key] = true
					}
				}
				return true
			})
		}
	}
	if len(ct.known) == 0 && len(dirs) > 0 {
		ct.problem = "the port's types could not be resolved"
	}
	return ct
}

// neverFailing are the functions whose error result is always nil, so that checking it is noise:
// the ones errcheck leaves out by default.
var neverFailing = map[string]bool{
	"fmt.Print": true, "fmt.Printf": true, "fmt.Println": true,
	"(*strings.Builder).Write": true, "(*strings.Builder).WriteByte": true, "(*strings.Builder).WriteRune": true, "(*strings.Builder).WriteString": true,
	"(*bytes.Buffer).Write": true, "(*bytes.Buffer).WriteByte": true, "(*bytes.Buffer).WriteRune": true, "(*bytes.Buffer).WriteString": true,
	"(hash.Hash).Write": true,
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
