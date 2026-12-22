package gate

import (
	"go/ast"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
)

// SafetyMarker excuses a use of `unsafe`: `// SAFETY: <why>` on its line or just above.
const SafetyMarker = "SAFETY:"

// Files that put code other than Go into the build of a module.
var foreignSource = map[string]bool{".s": true, ".c": true, ".h": true, ".cc": true, ".cpp": true, ".cxx": true, ".m": true, ".syso": true, ".f": true}

// unsafeCheck: the port is pure, checked Go. `unsafe` needs a `// SAFETY:` comment; cgo,
// `//go:linkname`, the `plugin` package, reflect's pointer tricks and code in other languages
// are refused outright. The scan covers every Go file of the module (tests included, as cargo
// compiles a crate's tests) and any file that is not Go.
func unsafeCheck(moduleDir string, all []*goFile) Check { return unsafeCheckOf(moduleDir, all, nil) }

// unsafeCheckOf is unsafeCheck without the folders skip names (paths from the module, with /).
func unsafeCheckOf(moduleDir string, all []*goFile, skip func(rel string) bool) Check {
	files := owned(all)
	var bad []string
	explained := 0
	add := func(f *goFile, line int, what string) {
		bad = append(bad, itoaPad(f.Rel, line)+" "+what)
	}
	for _, f := range files {
		if f.AST == nil {
			continue
		}
		alias, byPath := importAliases(f)
		aliasOf := func(path string) string {
			for name, p := range alias {
				if p == path {
					return name
				}
			}
			return ""
		}
		unsafeName, reflectName := aliasOf("unsafe"), aliasOf("reflect")
		excuse := func(line int, what string) {
			if marked, _ := f.reasonMarker(SafetyMarker, line); marked {
				explained++
				return
			}
			add(f, line, what+" without a `// SAFETY:` comment")
		}
		if imp, ok := byPath["unsafe"]; ok {
			excuse(f.line(imp.Pos()), "imports unsafe")
		}
		if imp, ok := byPath["C"]; ok {
			add(f, f.line(imp.Pos()), "uses cgo (`import \"C\"`): the port is pure Go")
		}
		if imp, ok := byPath["plugin"]; ok {
			add(f, f.line(imp.Pos()), "imports plugin, which loads code at run time")
		}
		for line, texts := range f.comments {
			for _, t := range texts {
				if strings.HasPrefix(t, "//go:linkname") {
					add(f, line, "`//go:linkname` reaches into another package's internals")
				}
			}
		}
		ast.Inspect(f.AST, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			line := f.line(sel.Pos())
			if id, ok := sel.X.(*ast.Ident); ok {
				switch {
				case unsafeName != "" && id.Name == unsafeName:
					excuse(line, "`unsafe."+sel.Sel.Name+"`")
				case reflectName != "" && id.Name == reflectName:
					switch sel.Sel.Name {
					case "SliceHeader", "StringHeader", "NewAt":
						add(f, line, "`reflect."+sel.Sel.Name+"` is a pointer trick")
					}
				}
			}
			switch sel.Sel.Name {
			case "UnsafeAddr", "UnsafePointer":
				excuse(line, "`."+sel.Sel.Name+"()`")
			}
			return true
		})
	}
	// Code in other languages that the Go build compiles in.
	_ = filepath.WalkDir(moduleDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(moduleDir, path)
		if d.IsDir() {
			if rel != "." && (skippedDirs[d.Name()] || skip != nil && skip(filepath.ToSlash(rel))) {
				return filepath.SkipDir
			}
			return nil
		}
		if foreignSource[strings.ToLower(filepath.Ext(path))] {
			bad = append(bad, filepath.ToSlash(rel)+" is "+strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")+" source the Go build compiles in: the port is pure Go")
		}
		return nil
	})
	sort.Strings(bad)
	if len(bad) > 0 {
		return Check{Name: "unsafe", Status: Fail, Detail: "the port is not pure, checked Go:\n" + strings.Join(bad, "\n"),
			Fix: "remove the listed lines; where `unsafe` is really needed, say why in a `// SAFETY: <why>` comment above it"}
	}
	switch explained {
	case 0:
		return pass("unsafe", "no unsafe code, cgo, linkname, plugin or reflect pointer tricks")
	case 1:
		return pass("unsafe", "1 unsafe use, with a `// SAFETY:` comment")
	}
	return pass("unsafe", itoa(explained)+" unsafe uses, each with a `// SAFETY:` comment")
}

func itoaPad(file string, line int) string { return file + ":" + itoa(line) }

// portDirExists is true when the module has the pure-Go package the port is written in.
func portDirExists(moduleDir string) bool {
	info, err := os.Stat(filepath.Join(moduleDir, core.PortDir))
	return err == nil && info.IsDir()
}

// stubs counts the places a port still has a stub: a `panic("go-anything: not ported: ...")`,
// or a function whose whole body is a panic.
func stubs(files []*goFile) (places []string) {
	for _, f := range files {
		if f.AST == nil {
			continue
		}
		marked := map[int]bool{}
		ast.Inspect(f.AST, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.FuncDecl:
				if x.Body != nil && len(x.Body.List) == 1 {
					if es, ok := x.Body.List[0].(*ast.ExprStmt); ok && isPanicCall(es.X) {
						places = append(places, f.at(x.Pos()))
						marked[f.line(es.Pos())] = true
					}
				}
			case *ast.BasicLit:
				if strings.Contains(x.Value, core.StubMarker) && !marked[f.line(x.Pos())] {
					places = append(places, f.at(x.Pos()))
				}
			}
			return true
		})
	}
	sort.Strings(places)
	return places
}

func isPanicCall(e ast.Expr) bool {
	call, ok := e.(*ast.CallExpr)
	if !ok {
		return false
	}
	id, ok := call.Fun.(*ast.Ident)
	return ok && id.Name == "panic"
}

// portedCheck: nothing in the port is still a stub.
func portedCheck(moduleDir string, files []*goFile) Check {
	if !isFile(filepath.Join(moduleDir, filepath.FromSlash(core.PortFile))) {
		return fail("ported", "cannot read "+core.PortFile)
	}
	var port []*goFile
	for _, f := range production(files) {
		if strings.HasPrefix(f.Rel, core.PortDir+"/") {
			port = append(port, f)
		}
	}
	places := stubs(port)
	if len(places) == 0 {
		return pass("ported", "nothing in "+core.PortDir+"/ is `panic(\""+core.StubMarker+"\")` or a function that only panics")
	}
	return Check{Name: "ported", Status: Fail,
		Detail: count(len(places), "place") + " in " + core.PortDir + "/ " + plural(len(places), "is still a stub", "are still stubs") + " (`panic(\"" + core.StubMarker + ": ...\")`, or a function that only panics): " + strings.Join(places, ", "),
		Fix:    "port the functions still stubbed in " + core.PortFile + ", then gate again"}
}
