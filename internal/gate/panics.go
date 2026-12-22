package gate

import (
	"fmt"
	"go/ast"
	"sort"
	"strings"
)

// InfallibleMarker lets a panic or a dropped error stand where the original returns an error:
// `// INFALLIBLE: <why>` on its line or in the comment lines directly above. It is
// core.InfallibleMarker without the slashes, so it is found inside a comment's text.
const InfallibleMarker = "INFALLIBLE:"

// failSite is a panic or a dropped error in the port, in a function an export that fails in the
// original reaches.
type failSite struct {
	file     string
	line     int
	what     string
	function string
	from     string // the failing export that reaches it
}

// funcInfo is one function of the port: its name and what it calls by name.
type funcInfo struct {
	name  string
	full  string // `Type.name` for a method, else name
	file  *goFile
	decl  *ast.FuncDecl
	calls map[string]bool
}

func collectFuncs(files []*goFile) []*funcInfo {
	var out []*funcInfo
	for _, f := range files {
		if f.AST == nil {
			continue
		}
		for _, d := range f.AST.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			fi := &funcInfo{name: fd.Name.Name, full: fd.Name.Name, file: f, decl: fd, calls: map[string]bool{}}
			if t := receiverType(fd); t != "" {
				fi.full = t + "." + fi.name
			}
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				if call, ok := n.(*ast.CallExpr); ok {
					switch fun := call.Fun.(type) {
					case *ast.Ident:
						fi.calls[fun.Name] = true
					case *ast.SelectorExpr:
						fi.calls[fun.Sel.Name] = true
					}
				}
				return true
			})
			out = append(out, fi)
		}
	}
	return out
}

// receiverType is the name of the type a method belongs to; "" for a function.
func receiverType(fd *ast.FuncDecl) string {
	if fd.Recv == nil || len(fd.Recv.List) == 0 {
		return ""
	}
	t := fd.Recv.List[0].Type
	for {
		switch x := t.(type) {
		case *ast.StarExpr:
			t = x.X
		case *ast.ParenExpr:
			t = x.X
		case *ast.IndexExpr:
			t = x.X
		case *ast.IndexListExpr:
			t = x.X
		case *ast.Ident:
			return x.Name
		default:
			return ""
		}
	}
}

// panicSites finds the panics and dropped errors in files that a function named in failing
// reaches, and counts the `// INFALLIBLE:` reasons that excused some. The functions are linked
// by name, as the reference links them: a method and a function of one name are one node, which
// errs towards reporting. A name in failing with its type (`Tally.Add`) starts at that method
// alone, so a method of the same name on another type is not blamed for it; when the type has no
// such method of its own (an embedded or an aliased type holds it), every method of the name is
// read. A site is excused by a comment with a reason on its line or in the comment lines directly
// above; text in a string and test files change nothing.
func panicSites(files []*goFile, failing map[string]bool, dr *drops) (sites []failSite, excused, bare int) {
	funcs := collectFuncs(files)
	calls := map[string]map[string]bool{}
	for _, f := range funcs {
		for _, name := range []string{f.name, f.full} {
			if calls[name] == nil {
				calls[name] = map[string]bool{}
			}
			for c := range f.calls {
				calls[name][c] = true
			}
		}
	}
	reached := map[string]string{}
	entries := make([]string, 0, len(failing))
	for e := range failing {
		entries = append(entries, e)
	}
	sort.Strings(entries)
	for _, entry := range entries {
		start := entry
		if _, method, ok := strings.Cut(entry, "."); ok && calls[entry] == nil {
			start = method
		}
		todo := []string{start}
		for len(todo) > 0 {
			name := todo[len(todo)-1]
			todo = todo[:len(todo)-1]
			if _, ok := reached[name]; ok {
				continue
			}
			reached[name] = entry
			for next := range calls[name] {
				todo = append(todo, next)
			}
		}
	}
	for _, fi := range funcs {
		function := fi.full
		from, ok := reached[fi.full]
		if !ok {
			function = fi.name
			if from, ok = reached[fi.name]; !ok {
				continue
			}
		}
		f := fi.file
		report := func(pos ast.Node, what string) {
			line := f.line(pos.Pos())
			marked, isBare := f.reasonMarker(InfallibleMarker, line)
			if marked {
				excused++
				return
			}
			if isBare {
				bare++
			}
			sites = append(sites, failSite{f.Rel, line, what, function, from})
		}
		ast.Inspect(fi.decl.Body, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.CallExpr:
				if id, ok := x.Fun.(*ast.Ident); ok && id.Name == "panic" {
					report(x, "panic(")
				}
			case *ast.AssignStmt, *ast.ExprStmt:
				if what, ok := dr.at[stmtKey(f.Rel, f.Fset, x.Pos())]; ok {
					report(x, what)
				}
			case *ast.DeferStmt, *ast.GoStmt:
				// `defer f.Close()` is the one dropped error Go code makes everywhere; not read.
			}
			return true
		})
	}
	sort.Slice(sites, func(i, j int) bool {
		if sites[i].file != sites[j].file {
			return sites[i].file < sites[j].file
		}
		return sites[i].line < sites[j].line
	})
	return sites, excused, bare
}

func isBlank(e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == "_"
}

func lastIsBlank(lhs []ast.Expr) bool { return len(lhs) > 0 && isBlank(lhs[len(lhs)-1]) }

func allBlank(lhs []ast.Expr) bool {
	for _, e := range lhs {
		if !isBlank(e) {
			return false
		}
	}
	return true
}

// panicsCheck: where the original returns an error, the port returns one too: no `panic`, and
// no error dropped (`_ =`, `x, _ :=`, a call whose error nobody looks at), in any function a
// failing export reaches, unless a `// INFALLIBLE: <why>` comment says the original also treats
// that state as impossible.
func panicsCheck(moduleDir string, files []*goFile, failing map[string]bool) Check {
	dr := typeDrops(moduleDir, files)
	if dr.problem != "" {
		return Check{Name: "panics", Status: Fail,
			Detail: "what the port drops could not be told, so the check cannot say it drops no error: " + dr.problem,
			Fix:    "make the port type-check (`go build ./...` in the module), then run gate again"}
	}
	bad, excused, bare := panicSites(production(files), failing, dr)
	marks := ""
	switch {
	case excused > 0 && bare == 0:
		marks = fmt.Sprintf(" (%d excused by `// INFALLIBLE:`)", excused)
	case bare > 0:
		marks = fmt.Sprintf(" (%d excused by `// INFALLIBLE:`; %d such comments give no reason and excuse nothing)", excused, bare)
	}
	typed := ""
	if len(bad) == 0 {
		return pass("panics", "no panic and no dropped error where the original returns an error"+marks+typed)
	}
	lines := make([]string, len(bad))
	for i, s := range bad {
		via := ""
		if s.function != s.from {
			via = fmt.Sprintf(" (called from %s)", s.from)
		}
		lines[i] = fmt.Sprintf("%s:%d %s in %s%s", s.file, s.line, s.what, s.function, via)
	}
	return Check{Name: "panics", Status: Fail,
		Detail: "the original returns an error here, so the port must too (return an error, check every error), or mark a state the original also treats as impossible with `// " + InfallibleMarker + " <why>`" + marks + typed + "\n" + strings.Join(lines, "\n"),
		Fix:    "return an error where the original raises, and check every error; or mark a state the original also treats as impossible with `// INFALLIBLE: <why>`"}
}
