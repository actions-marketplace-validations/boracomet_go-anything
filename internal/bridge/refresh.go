package bridge

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
)

// Refreshed is what Refresh wrote.
type Refreshed struct {
	// Functions are the exports and classes bound, `class Name` for a class.
	Functions []string
	// Files are the files written, relative to the port module.
	Files []string
	// Changes say what the signatures in port.go changed in the manifest, one per change.
	Changes []string
}

// Refresh regenerates the generated side (main.go, wire.go, goany/) and the wrapper the
// original's callers load from the signatures now in port/port.go, and updates the manifest to
// them (rust-anything's `refresh`, which rebinds from `port.rs`). It reads what a person or an
// agent changed while porting:
//
//   - a parameter the port now takes by pointer to its type (`xs *[]int64`): the original changes
//     it in place, so record's arguments after the call are written back to the caller's object;
//   - a last parameter `stdout *strings.Builder`: the original prints, and the wrapper prints it;
//   - a changed type of a parameter or the result (`int64` where the stub had `float64`), read
//     back into the manifest's types. A pointer to a string, number or boolean is an optional
//     value (`T | undefined`): those cannot change in place in Python or JS. A pointer to a
//     slice or a goany.Value is a parameter changed in place.
//
// port/port.go itself is never written. Adding or removing parameters is refused: that is a
// change of the original's API, which `bridge --force` reads from the original.
func Refresh(moduleDir string) (*Refreshed, error) { return AddBatches(moduleDir, nil) }

// AddBatches adds batch classes (`function:param`, rust-anything's `refresh --batch`) to a
// bridged port module and refreshes it. A batch the port cannot serve leaves the module as it was.
func AddBatches(moduleDir string, specs []string) (*Refreshed, error) {
	moduleDir, err := filepath.Abs(moduleDir)
	if err != nil {
		return nil, err
	}
	m, err := core.ReadManifest(moduleDir)
	if err != nil {
		return nil, err
	}
	for _, spec := range specs {
		b, err := codegen.ParseBatch(spec)
		if err != nil {
			return nil, err
		}
		if !hasBatch(m.Batches, b) {
			m.Batches = append(m.Batches, b)
		}
	}
	before := append([]core.Batch(nil), m.Batches...)
	portPath := filepath.Join(moduleDir, core.PortFile)
	src, err := os.ReadFile(portPath)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", core.PortFile, err)
	}
	file, err := parser.ParseFile(token.NewFileSet(), portPath, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, fmt.Errorf("%s does not parse: %w", core.PortFile, err)
	}
	funcs := map[string]*ast.FuncType{}
	methods := map[string]map[string]*ast.FuncType{}
	for _, d := range file.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok {
			continue
		}
		if fd.Recv == nil {
			funcs[fd.Name.Name] = fd.Type
			continue
		}
		if len(fd.Recv.List) != 1 {
			continue
		}
		recv := types.ExprString(fd.Recv.List[0].Type)
		recv = strings.TrimPrefix(recv, "*")
		if methods[recv] == nil {
			methods[recv] = map[string]*ast.FuncType{}
		}
		methods[recv][fd.Name.Name] = fd.Type
	}
	r := &Refreshed{}
	for i := range m.Exports {
		e := &m.Exports[i]
		goName := codegen.GoExported(e.Name)
		ft, ok := funcs[goName]
		if !ok {
			return nil, fmt.Errorf("%s has no func %s, the port of `%s`: keep the names `bridge` wrote", core.PortFile, goName, e.Name)
		}
		changes, err := refreshSignature(m.Language, e, goName, ft, true)
		if err != nil {
			return nil, err
		}
		r.Changes = append(r.Changes, changes...)
		r.Functions = append(r.Functions, e.Name)
	}
	for i := range m.Classes {
		c := &m.Classes[i]
		goType := codegen.GoExported(c.Name)
		newName := "New" + goType
		ft, ok := funcs[newName]
		if !ok {
			return nil, fmt.Errorf("%s has no func %s, the port of the constructor of `%s`", core.PortFile, newName, c.Name)
		}
		if got := resultTypes(ft); len(got) != 2 || got[0] != "*"+goType || got[1] != "error" {
			return nil, fmt.Errorf("%s: %s returns (%s), want (*%s, error)", core.PortFile, newName, strings.Join(got, ", "), goType)
		}
		ctor := core.Export{Name: c.Name, Params: c.Constructor, Returns: "void"}
		// The constructor's result is the object: only its parameters are read.
		changes, err := refreshParams(m.Language, &ctor, newName, ft, false)
		if err != nil {
			return nil, err
		}
		c.Constructor = ctor.Params
		r.Changes = append(r.Changes, changes...)
		for j := range c.Methods {
			e := &c.Methods[j]
			goName := codegen.GoExported(e.Name)
			ft, ok := methods[goType][goName]
			if !ok {
				return nil, fmt.Errorf("%s has no method %s.%s, the port of `%s.%s`", core.PortFile, goType, goName, c.Name, e.Name)
			}
			changes, err := refreshSignature(m.Language, e, goType+"."+goName, ft, false)
			if err != nil {
				return nil, err
			}
			r.Changes = append(r.Changes, changes...)
		}
		r.Functions = append(r.Functions, "class "+c.Name)
	}
	if len(r.Functions) == 0 {
		return nil, fmt.Errorf("%s binds no function or class: nothing to refresh", core.ManifestFile)
	}
	if _, err := codegen.PlanClasses(m); err != nil {
		return nil, err
	}
	if err := readIndexes(m, portPath); err != nil {
		return nil, err
	}
	for i, b := range m.Batches {
		was := core.Batch{}
		if i < len(before) {
			was = before[i]
		}
		switch {
		case b.Index != "" && was.Index == "":
			r.Changes = append(r.Changes, fmt.Sprintf("the batch of `%s` runs the port's %s", b.Function, b.Index))
		case b.Index == "" && was.Index != "":
			r.Changes = append(r.Changes, fmt.Sprintf("the batch of `%s` runs the default index (%s defines no %s)", b.Function, core.PortFile, was.Index))
		}
		if b.Index != "" && b.IndexRanks != was.IndexRanks {
			if b.IndexRanks {
				r.Changes = append(r.Changes, fmt.Sprintf("the batch of `%s` ranks with %s.Rank", b.Function, b.Index))
			} else {
				r.Changes = append(r.Changes, fmt.Sprintf("the batch of `%s` ranks its results itself (%s has no Rank)", b.Function, b.Index))
			}
		}
	}
	root, err := m.OriginalRoot(moduleDir)
	if err != nil {
		return nil, err
	}
	files, err := codegen.GeneratedGoFiles(m)
	if err != nil {
		return nil, err
	}
	switch m.Language {
	case core.LangPython:
		data, err := codegen.PythonInit(m, root)
		if err != nil {
			return nil, err
		}
		files[filepath.Join(codegen.PythonPackage(m), "__init__.py")] = data
	case core.LangTS:
		data, err := codegen.IndexCJS(m)
		if err != nil {
			return nil, err
		}
		files["index.cjs"] = data
	}
	for path, data := range files {
		full := filepath.Join(moduleDir, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(full, data, 0o644); err != nil {
			return nil, err
		}
		r.Files = append(r.Files, filepath.ToSlash(path))
	}
	if err := m.Write(moduleDir); err != nil {
		return nil, err
	}
	r.Files = append(r.Files, core.ManifestFile)
	sort.Strings(r.Files)
	return r, nil
}

// changeable is whether a value of type t can be changed in place by its callee: a list, an
// array, a bytearray, an object; not a string, number or boolean.
func changeable(t codegen.Type) bool {
	switch t.Kind {
	case codegen.Slice, codegen.Bytes, codegen.JSON:
		return true
	}
	return false
}

func resultTypes(ft *ast.FuncType) []string {
	var out []string
	if ft.Results == nil {
		return nil
	}
	for _, f := range ft.Results.List {
		t := types.ExprString(f.Type)
		for range max(len(f.Names), 1) {
			out = append(out, t)
		}
	}
	return out
}

type goParam struct{ name, typ string }

func paramTypes(ft *ast.FuncType) []goParam {
	var out []goParam
	for _, f := range ft.Params.List {
		t := types.ExprString(f.Type)
		if len(f.Names) == 0 {
			out = append(out, goParam{"_", t})
		}
		for _, n := range f.Names {
			out = append(out, goParam{n.Name, t})
		}
	}
	return out
}

// refreshSignature reads one function's or method's parameters and result from port.go into e.
func refreshSignature(lang core.Lang, e *core.Export, where string, ft *ast.FuncType, mayEffect bool) ([]string, error) {
	changes, err := refreshParams(lang, e, where, ft, mayEffect)
	if err != nil {
		return nil, err
	}
	results := resultTypes(ft)
	switch {
	case len(results) == 1 && results[0] == "error":
		if codegen.ParseType(e.Returns).Kind != codegen.Unit {
			changes = append(changes, fmt.Sprintf("`%s` returns nothing (was %s)", e.Name, e.Returns))
			e.Returns = "void"
			if lang == core.LangPython {
				e.Returns = "None"
			}
		}
	case len(results) == 2 && results[1] == "error":
		if codegen.GoType(codegen.ParseType(e.Returns)) == results[0] {
			break
		}
		ts, err := dialect(lang, results[0])
		if err != nil {
			return nil, fmt.Errorf("%s: the result of %s: %w", core.PortFile, where, err)
		}
		if got := codegen.GoType(codegen.ParseType(ts)); got != results[0] {
			return nil, fmt.Errorf("%s: the result of %s is %s, which the wire cannot carry back (it would be %s)", core.PortFile, where, results[0], got)
		}
		changes = append(changes, fmt.Sprintf("`%s` returns %s (was %s)", e.Name, ts, e.Returns))
		e.Returns = ts
	default:
		return nil, fmt.Errorf("%s: %s returns (%s): a port returns (T, error) or error", core.PortFile, where, strings.Join(results, ", "))
	}
	return changes, nil
}

// refreshParams reads one signature's parameters: which the port changes in place, whether it
// prints, and their types.
func refreshParams(lang core.Lang, e *core.Export, where string, ft *ast.FuncType, mayEffect bool) ([]string, error) {
	var changes []string
	params := paramTypes(ft)
	prints := len(params) > 0 && params[len(params)-1].typ == "*strings.Builder"
	if prints {
		params = params[:len(params)-1]
	}
	if prints != e.Prints {
		if prints && !mayEffect {
			return nil, fmt.Errorf("%s: %s takes stdout, but a constructor or method cannot print through the bridge: keep the class in the original", core.PortFile, where)
		}
		if prints {
			changes = append(changes, fmt.Sprintf("`%s` prints", e.Name))
		} else {
			changes = append(changes, fmt.Sprintf("`%s` no longer prints", e.Name))
		}
		e.Prints = prints
	}
	if len(params) != len(e.Params) {
		return nil, fmt.Errorf("%s: %s takes %d parameters, the original's `%s` takes %d: refresh reads changed types, not added or removed parameters (run `%s bridge --force` when the original's API changed)",
			core.PortFile, where, len(params), e.Name, len(e.Params), core.Name)
	}
	wasMutated := map[string]bool{}
	for _, n := range e.Mutates {
		wasMutated[n] = true
	}
	var mutates []string
	for i := range e.Params {
		p := &e.Params[i]
		got := params[i].typ
		planned := codegen.ParamType(*p)
		plain := codegen.GoType(planned)
		mutated := false
		switch {
		case got == plain:
			// A *goany.Map is changed through itself: its type says nothing either way.
			mutated = planned.Kind == codegen.Map && wasMutated[p.Name]
		case got == "*"+plain && changeable(planned):
			mutated = true
		default:
			inner, isPtr := strings.CutPrefix(got, "*")
			target := got
			if isPtr && (strings.HasPrefix(inner, "[]") || inner == "goany.Value") {
				target, mutated = inner, true
			}
			ts, err := dialect(lang, target)
			if err != nil {
				return nil, fmt.Errorf("%s: parameter %s of %s: %w", core.PortFile, params[i].name, where, err)
			}
			before := p.TSType
			p.TSType = ts
			check := codegen.Param{Param: *p, Type: codegen.ParamType(*p), Mutated: mutated}
			if check.GoParamType() != got {
				p.TSType = before
				return nil, fmt.Errorf("%s: parameter %s of %s is %s, which the wire cannot carry (it would be %s)", core.PortFile, params[i].name, where, got, check.GoParamType())
			}
			changes = append(changes, fmt.Sprintf("`%s` takes `%s` as %s (was %s)", e.Name, p.Name, ts, before))
		}
		if mutated {
			if !mayEffect {
				return nil, fmt.Errorf("%s: %s takes %s by pointer, but a constructor or method cannot change its caller's arguments through the bridge", core.PortFile, where, params[i].name)
			}
			mutates = append(mutates, p.Name)
		}
		if mutated != wasMutated[p.Name] {
			if mutated {
				changes = append(changes, fmt.Sprintf("`%s` changes `%s` in place", e.Name, p.Name))
			} else {
				changes = append(changes, fmt.Sprintf("`%s` no longer changes `%s` in place", e.Name, p.Name))
			}
		}
	}
	e.Mutates = mutates
	return changes, nil
}

// dialect is a Go type of port.go in the manifest's TS-like dialect, the reverse of
// codegen.GoType.
func dialect(lang core.Lang, goType string) (string, error) {
	switch goType {
	case "string":
		return "string", nil
	case "float64":
		return "number", nil
	case "int64":
		return "int", nil
	case "bool":
		return "boolean", nil
	case "goany.Value":
		return "unknown", nil
	case "[]byte":
		if lang == core.LangPython {
			return "pybytes", nil
		}
	}
	if inner, ok := strings.CutPrefix(goType, "*goany.Map["); ok && strings.HasSuffix(inner, "]") {
		elem, err := dialect(lang, strings.TrimSuffix(inner, "]"))
		if err != nil {
			return "", err
		}
		return "Record<string, " + elem + ">", nil
	}
	if inner, ok := strings.CutPrefix(goType, "[]"); ok {
		elem, err := dialect(lang, inner)
		if err != nil {
			return "", err
		}
		if strings.Contains(elem, "|") {
			elem = "(" + elem + ")"
		}
		return elem + "[]", nil
	}
	if inner, ok := strings.CutPrefix(goType, "*"); ok {
		elem, err := dialect(lang, inner)
		if err != nil {
			return "", err
		}
		return elem + " | undefined", nil
	}
	return "", fmt.Errorf("%s does not cross the wire: use string, float64, int64, bool, []byte (Python), []T, *T for an optional value, *goany.Map[T] or goany.Value", goType)
}
