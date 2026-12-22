package bridge

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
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
	// The wrapper's folder carries the name, so one such as `../../x` would write outside the module.
	if err := validName(m.ModuleName); err != nil {
		return nil, fmt.Errorf("%s: %w", core.ManifestFile, err)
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
	portFiles, err := parsePort(filepath.Dir(portPath))
	if err != nil {
		return nil, err
	}
	if len(portFiles) == 0 {
		return nil, fmt.Errorf("reading %s: %w", core.PortFile, fs.ErrNotExist)
	}
	funcs := map[string]*ast.FuncType{}
	methods := map[string]map[string]*ast.FuncType{}
	aliases := portAliases(portFiles)
	for _, file := range portFiles {
		for _, d := range file.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok {
				continue
			}
			resolveAliases(fd.Type, aliases)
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
	}
	r := &Refreshed{}
	// A function the port does not define is left to the original: the generated side binds the
	// rest, and its calls go to the original (rust-anything's refresh binds what port.rs has).
	// The manifest keeps it, so adding it back to port.go and refreshing again binds it.
	var dropped []core.Kept
	for i := range m.Exports {
		e := &m.Exports[i]
		goName := codegen.ExportGoName(m, e.Name)
		ft, ok := funcs[goName]
		if !ok {
			dropped = append(dropped, core.Kept{Name: e.Name, File: e.File, Line: e.Line, Reason: fmt.Sprintf("not in %s (no func %s): its calls go to the original", core.PortFile, goName)})
			r.Changes = append(r.Changes, fmt.Sprintf("`%s` is not in %s (no func %s): its calls go to the original until it is", e.Name, core.PortFile, goName))
			continue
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
	gen := m
	if len(dropped) > 0 {
		gen = boundOnly(m, dropped)
	}
	files, err := codegen.GeneratedGoFiles(gen)
	if err != nil {
		return nil, err
	}
	wrapper, err := codegen.WrapperFiles(gen, root, false)
	if err != nil {
		return nil, err
	}
	for path, data := range wrapper {
		files[path] = data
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
	if _, needed := files["goany/bigint.go"]; !needed {
		// Left from when the port took a *big.Int: unused, and gate would read it as the port's own.
		stale := filepath.Join(moduleDir, "goany", "bigint.go")
		if data, err := os.ReadFile(stale); err == nil && bytes.Equal(data, codegen.BigIntFile) {
			if err := os.Remove(stale); err != nil {
				return nil, err
			}
		}
	}
	if err := m.Write(moduleDir); err != nil {
		return nil, err
	}
	r.Files = append(r.Files, core.ManifestFile)
	sort.Strings(r.Files)
	return r, nil
}

// portAliases are the port's own names for types (`type Settings = goany.Value`), which mean
// the type they stand for (rust-anything's refresh binds `pub type Settings = serde_json::Value`).
func portAliases(files []*ast.File) map[string]ast.Expr {
	out := map[string]ast.Expr{}
	for _, file := range files {
		for _, d := range file.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.TYPE {
				continue
			}
			for _, spec := range gd.Specs {
				if ts, ok := spec.(*ast.TypeSpec); ok && ts.Assign.IsValid() && ts.TypeParams == nil {
					out[ts.Name.Name] = ts.Type
				}
			}
		}
	}
	return out
}

// parsePort parses the files of the port package in dir as `go build` would: every non-test
// .go file whose build constraints hold, all of one package. port.go itself may be split over
// files (the ESLint demo's report-go keeps its functions in port/report.go). A missing folder is
// no files.
func parsePort(dir string) ([]*ast.File, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	fset := token.NewFileSet()
	var files []*ast.File
	pkg := ""
	for _, ent := range entries {
		name := ent.Name()
		if ent.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		if ok, err := build.Default.MatchFile(dir, name); err != nil || !ok {
			continue
		}
		rel := filepath.ToSlash(filepath.Join(filepath.Dir(core.PortFile), name))
		src, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		file, err := parser.ParseFile(fset, rel, src, parser.SkipObjectResolution)
		if err != nil {
			return nil, fmt.Errorf("%s does not parse: %w", rel, err)
		}
		switch {
		case pkg == "":
			pkg = file.Name.Name
		case file.Name.Name != pkg:
			return nil, fmt.Errorf("%s is package %s, but the other files of %s are package %s", rel, file.Name.Name, filepath.Dir(core.PortFile), pkg)
		}
		files = append(files, file)
	}
	return files, nil
}

// resolveAliases replaces the port's aliases in a signature by what they stand for, through
// aliases of aliases.
func resolveAliases(ft *ast.FuncType, aliases map[string]ast.Expr) {
	if len(aliases) == 0 {
		return
	}
	var walk func(e ast.Expr, depth int) ast.Expr
	walk = func(e ast.Expr, depth int) ast.Expr {
		if depth > 16 {
			return e
		}
		switch t := e.(type) {
		case *ast.Ident:
			if to, ok := aliases[t.Name]; ok {
				return walk(to, depth+1)
			}
		case *ast.StarExpr:
			return &ast.StarExpr{X: walk(t.X, depth)}
		case *ast.ArrayType:
			return &ast.ArrayType{Len: t.Len, Elt: walk(t.Elt, depth)}
		case *ast.IndexExpr:
			return &ast.IndexExpr{X: t.X, Index: walk(t.Index, depth)}
		}
		return e
	}
	for _, list := range []*ast.FieldList{ft.Params, ft.Results} {
		if list == nil {
			continue
		}
		for _, f := range list.List {
			f.Type = walk(f.Type, 0)
		}
	}
}

// boundOnly is m with the dropped exports kept in the original, for generating the bindings of
// what the port defines.
func boundOnly(m *core.Manifest, dropped []core.Kept) *core.Manifest {
	gen := *m
	gen.Exports = nil
	for _, e := range m.Exports {
		if !slices.ContainsFunc(dropped, func(k core.Kept) bool { return k.Name == e.Name }) {
			gen.Exports = append(gen.Exports, e)
		}
	}
	gen.Kept = append(append([]core.Kept(nil), m.Kept...), dropped...)
	var batches []core.Batch
	for _, b := range m.Batches {
		if !slices.ContainsFunc(dropped, func(k core.Kept) bool { return k.Name == b.Function }) {
			batches = append(batches, b)
		}
	}
	gen.Batches = batches
	return &gen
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
			e.Returns = codegen.NothingType(lang)
		}
	case len(results) == 2 && results[1] == "error":
		if codegen.GoType(codegen.ParseType(e.Returns)) == results[0] {
			break
		}
		ts, err := dialectOf(lang, e.Returns, results[0])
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
		case got == "*"+plain && (changeable(planned) || wasMutated[p.Name]):
			// A value the original changes in place (a Ruby string's `<<`) is taken by pointer:
			// that is the change, not an optional value.
			mutated = true
		default:
			inner, isPtr := strings.CutPrefix(got, "*")
			target := got
			if isPtr && (strings.HasPrefix(inner, "[]") || inner == "goany.Value") {
				target, mutated = inner, true
			}
			ts, err := dialectOf(lang, p.TSType, target)
			if err != nil {
				return nil, fmt.Errorf("%s: parameter %s of %s: %w", core.PortFile, params[i].name, where, err)
			}
			before, typedBefore := p.TSType, p.Typed
			p.TSType = ts
			// A *goany.Map the port declares is its own choice: the wire then decodes the
			// argument into it (rust-anything's refresh keeps the port's `HashMap` parameter).
			p.Typed = strings.Contains(target, "goany.Map[")
			check := codegen.Param{Param: *p, Type: codegen.ParamType(*p), Mutated: mutated}
			if check.GoParamType() != got {
				p.TSType, p.Typed = before, typedBefore
				return nil, fmt.Errorf("%s: parameter %s of %s is %s, which the wire cannot carry (it would be %s)", core.PortFile, params[i].name, where, got, check.GoParamType())
			}
			if ts == before {
				changes = append(changes, fmt.Sprintf("`%s` takes `%s` as %s", e.Name, p.Name, got))
			} else {
				changes = append(changes, fmt.Sprintf("`%s` takes `%s` as %s (was %s)", e.Name, p.Name, ts, before))
			}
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

// dialectOf is dialect for a type that was `was` before: a port that writes *big.Int where the stub
// had int64 keeps the rest of the type, an optional int stays optional.
func dialectOf(lang core.Lang, was, goType string) (string, error) {
	if wide := codegen.WidenInts(lang, was); wide != was && codegen.GoType(codegen.ParseType(wide)) == goType {
		return wide, nil
	}
	return dialect(lang, goType)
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
	case "uint64":
		return "uint", nil
	case "bool":
		return "boolean", nil
	case "goany.Value":
		return "unknown", nil
	case "[]byte":
		if t := codegen.BytesType(lang); t != "" {
			return t, nil
		}
	case "*big.Int":
		if t := codegen.BigIntType(lang); t != "" {
			return t, nil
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
	return "", fmt.Errorf("%s does not cross the wire: use string, float64, int64, uint64, *big.Int (Python), bool, []byte (Python), []T, *T for an optional value, *goany.Map[T] or goany.Value", goType)
}
