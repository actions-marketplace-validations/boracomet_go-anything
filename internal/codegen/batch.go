package codegen

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
)

// Batches (rust-anything's `codegen_batch`): `bridge --batch fuzzyScore:text` gives the port
// module a FuzzyScoreBatch class. Its constructor takes the `text` values once and keeps them in
// Go; `run(query)` applies the port to every item on all cores and returns the results in one
// answer; `rank(query, min)` returns the indexes of the items whose result is at least `min`,
// best first. One call does what a loop of per-item calls did, so the crossing is paid once
// instead of per item.
//
// The default index calls the port per item. A port can do better by defining FuzzyScoreIndex
// in port/port.go, with NewFuzzyScoreIndex(items []string) *FuzzyScoreIndex and
// (*FuzzyScoreIndex).Run(<the other parameters>) ([]R, error), and optionally Rank(<the other
// parameters>, min float64) ([]uint32, error): it prepares the items once, and the class uses it
// once `refresh` has recorded it in the manifest.

// BatchPlan is one batch the port's signature allows.
type BatchPlan struct {
	Batch core.Batch
	Func  Func
	Item  int    // the batched parameter, an index into Func.Params
	Class string // FuzzyScoreBatch: the class callers construct
	Base  string // FuzzyScore
	// Index is the port's own index type (FuzzyScoreIndex) when the manifest records one, else "".
	Index string
	// IndexRanks says the port's index has its own Rank.
	IndexRanks bool
}

// ItemType is the type of one item.
func (p BatchPlan) ItemType() Type { return p.Func.Params[p.Item].Type }

// Fixed are the parameters other than the items, in order.
func (p BatchPlan) Fixed() []Param {
	var out []Param
	for i, q := range p.Func.Params {
		if i != p.Item {
			out = append(out, q)
		}
	}
	return out
}

// Ranks says the batch has rank: its results are numbers.
func (p BatchPlan) Ranks() bool { return p.Func.Ret.Kind == Float || p.Func.Ret.Kind == Int }

// IndexName is the type a port defines to prepare the items once: FuzzyScoreIndex.
func (p BatchPlan) IndexName() string { return p.Base + "Index" }

// ParseBatch reads a `--batch function:param` spec.
func ParseBatch(spec string) (core.Batch, error) {
	function, param, ok := strings.Cut(spec, ":")
	function, param = strings.TrimSpace(function), strings.TrimSpace(param)
	if !ok || function == "" || param == "" {
		return core.Batch{}, fmt.Errorf("`--batch %s`: write it as function:param", spec)
	}
	return core.Batch{Function: function, Param: param}, nil
}

func listed(names []string) string {
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ", ")
}

// batchItem reports the item types a batch keeps: strings, numbers and booleans.
func batchItem(t Type) bool {
	switch t.Kind {
	case Str, Float, Int, Bool:
		return true
	}
	return false
}

// PlanBatches checks every batch of the manifest against the functions, with
// rust-anything's reasons for what cannot be batched.
func PlanBatches(m *core.Manifest) ([]BatchPlan, error) {
	if len(m.Batches) == 0 {
		return nil, nil
	}
	// rust-anything's ensure_batch_support: these wrappers have no batch classes yet, so every
	// `--batch` is refused the same way, by `bridge` and by `refresh --batch`.
	switch m.Language {
	// Java, Kotlin, C# and Rust wrappers have no batch class either: a batch there would be Go
	// code no caller can reach (rust-anything refuses C#, and has Java and Kotlin batch classes
	// go-anything's FFM wrappers do not have yet; DECISIONS.md).
	case core.LangC, core.LangPHP, core.LangSwift, core.LangJava, core.LangKotlin, core.LangCSharp, core.LangRust:
		return nil, fmt.Errorf("`--batch` is not available for %s units yet", m.Language.DisplayName())
	}
	funcs, err := Plan(m)
	if err != nil {
		return nil, err
	}
	classes, err := PlanClasses(m)
	if err != nil {
		return nil, err
	}
	taken := map[string]string{}
	for _, f := range funcs {
		taken[f.GoName] = "the function `" + f.Export.Name + "`"
		taken[f.Export.Name] = "the function `" + f.Export.Name + "`"
	}
	for _, c := range classes {
		taken[c.GoName] = "class `" + c.Class.Name + "`"
		taken[c.Class.Name] = "class `" + c.Class.Name + "`"
	}
	for _, k := range m.Kept {
		taken[k.Name] = "`" + k.Name + "`, which stays in the original"
	}
	var out []BatchPlan
	for _, b := range m.Batches {
		var f *Func
		var names []string
		for i := range funcs {
			names = append(names, funcs[i].Export.Name)
			if funcs[i].Export.Name == b.Function {
				f = &funcs[i]
			}
		}
		if f == nil {
			return nil, fmt.Errorf("`%s` is not a function of %s (functions: %s)", b.Function, core.PortFile, listed(names))
		}
		if len(f.Export.Mutates) > 0 || f.Prints {
			return nil, fmt.Errorf("`%s` changes an argument in place or prints: a batch returns only results", b.Function)
		}
		item := -1
		var params []string
		for i, p := range f.Params {
			params = append(params, p.Name)
			if p.Name == b.Param || p.GoName == b.Param || GoLocal(b.Param) == p.GoName {
				item = i
			}
		}
		if item < 0 {
			return nil, fmt.Errorf("`%s` has no parameter `%s` (parameters: %s)", b.Function, b.Param, listed(params))
		}
		if t := f.Params[item].Type; !batchItem(t) || f.Params[item].Rest {
			return nil, fmt.Errorf("batch items must be strings, numbers or booleans; `%s` is `%s`", b.Param, goTypeOrRest(f.Params[item]))
		}
		if f.Export.IsAsync {
			return nil, fmt.Errorf("`%s` is async", b.Function)
		}
		if !batchItem(f.Ret) {
			ret := GoType(f.Ret)
			if ret == "" {
				ret = "nothing"
			}
			return nil, fmt.Errorf("batch results must be numbers, booleans or strings; `%s` returns `%s`", b.Function, ret)
		}
		for _, q := range f.Params {
			if t := q.Type; t.Kind == Big || t.Kind == Opt && t.Elem.Kind == Big {
				return nil, fmt.Errorf("`%s`: parameter `%s` is `*big.Int`, which a batch's run cannot take: keep `int64` in %s and accept the integers outside it with one `int-beyond-int64` line in %s, or bridge without this batch",
					b.Function, q.Name, core.PortFile, core.KnownDiffsFile)
			}
			if q.Rest || !wireable(m.Language, q.Type, false) {
				return nil, fmt.Errorf("`%s`: parameter `%s` cannot be passed to a batch's run", b.Function, q.Name)
			}
		}
		base := f.GoName
		p := BatchPlan{Batch: b, Func: *f, Item: item, Class: base + "Batch", Base: base, Index: b.Index, IndexRanks: b.IndexRanks}
		if p.Index != "" && p.Index != p.IndexName() {
			return nil, fmt.Errorf("the batch of `%s` names the index %s; the port's index for it is %s", b.Function, p.Index, p.IndexName())
		}
		if other, dup := taken[p.Class]; dup {
			return nil, fmt.Errorf("the batch of `%s` needs the name %s, which %s has", b.Function, p.Class, other)
		}
		taken[p.Class] = "the batch of `" + b.Function + "`"
		out = append(out, p)
	}
	return out, nil
}

func goTypeOrRest(p Param) string {
	if p.Rest {
		return "..." + GoType(*p.Type.Elem)
	}
	return GoType(p.Type)
}

// BatchGo is batch/batch.go, the generated package that runs each batch: a typed class over
// the default index or over the port's own. The library's wire calls it, and so does gate's
// batch check, so what is checked is what callers run.
func BatchGo(m *core.Manifest) ([]byte, error) {
	plans, err := PlanBatches(m)
	if err != nil {
		return nil, err
	}
	lib := LibName(m)
	var b strings.Builder
	b.WriteString(generated)
	b.WriteString("// Package batch runs functions of the port over many values kept in Go, on all cores\n// (bridge --batch): the classes the wrapper's batch classes call.\npackage batch\n\nimport (\n")
	needGoany := false
	for _, p := range plans {
		needGoany = needGoany || p.Index == "" || p.Ranks() && !p.IndexRanks
		for _, q := range p.Fixed() {
			needGoany = needGoany || usesGoany(q.Type)
		}
	}
	if needGoany {
		fmt.Fprintf(&b, "\t%q\n", lib+"/goany")
	}
	fmt.Fprintf(&b, "\t%q\n)\n", lib+"/port")
	for _, p := range plans {
		item := GoType(p.ItemType())
		ret := GoType(p.Func.Ret)
		var params, args []string
		for i, q := range p.Fixed() {
			params = append(params, fmt.Sprintf("p%d %s", i, GoType(q.Type)))
			args = append(args, fmt.Sprintf("p%d", i))
		}
		index := "*" + p.Base + "DefaultIndex"
		newIndex := "New" + p.Base + "DefaultIndex"
		if p.Index != "" {
			index = "*port." + p.Index
			newIndex = "port.New" + p.Index
		}
		fmt.Fprintf(&b, "\n// %s runs `%s` over many `%s` values kept in Go: Run maps them all in one call,\n// on all cores", p.Class, p.Func.Export.Name, p.Batch.Param)
		if p.Ranks() {
			b.WriteString("; Rank returns the indexes of the results at least min, best first")
		}
		fmt.Fprintf(&b, ".\ntype %s struct{ index %s }\n", p.Class, index)
		fmt.Fprintf(&b, "\n// New%s keeps the items.\nfunc New%s(items []%s) *%s {\n\treturn &%s{index: %s(items)}\n}\n", p.Class, p.Class, item, p.Class, p.Class, newIndex)
		fmt.Fprintf(&b, "\n// Run returns the result for every item, in order: what calling port.%s once per item\n// returns, or the error of the first item that fails.\nfunc (b *%s) Run(%s) ([]%s, error) {\n\treturn b.index.Run(%s)\n}\n",
			p.Func.GoName, p.Class, strings.Join(params, ", "), ret, strings.Join(args, ", "))
		if p.Ranks() {
			rankParams := append(append([]string{}, params...), "atLeast float64")
			fmt.Fprintf(&b, "\n// Rank returns the indexes of the items whose result is at least atLeast, highest result\n// first, equal results in the items' order.\nfunc (b *%s) Rank(%s) ([]uint32, error) {\n", p.Class, strings.Join(rankParams, ", "))
			if p.IndexRanks {
				fmt.Fprintf(&b, "\treturn b.index.Rank(%s)\n}\n", strings.Join(append(append([]string{}, args...), "atLeast"), ", "))
			} else {
				fmt.Fprintf(&b, "\tout, err := b.index.Run(%s)\n\tif err != nil {\n\t\treturn nil, err\n\t}\n\treturn goany.Rank(out, atLeast), nil\n}\n", strings.Join(args, ", "))
			}
		}
		if p.Index != "" {
			continue
		}
		var call []string
		k := 0
		for i := range p.Func.Params {
			if i == p.Item {
				call = append(call, "x.items[i]")
				continue
			}
			call = append(call, fmt.Sprintf("p%d", k))
			k++
		}
		var fixedTypes []string
		for _, q := range p.Fixed() {
			fixedTypes = append(fixedTypes, GoType(q.Type))
		}
		fmt.Fprintf(&b, "\n// %sDefaultIndex is the items as the port takes them; the port runs per item, on all\n// cores. Define %s in %s to prepare the items once, then run refresh:\n//\n//\tfunc New%s(items []%s) *%s\n//\tfunc (x *%s) Run(%s) ([]%s, error)\n",
			p.Base, p.IndexName(), core.PortFile, p.IndexName(), item, p.IndexName(), p.IndexName(), strings.Join(fixedTypes, ", "), ret)
		if p.Ranks() {
			fmt.Fprintf(&b, "//\tfunc (x *%s) Rank(%s) ([]uint32, error) // optional\n", p.IndexName(), strings.Join(append(fixedTypes, "min float64"), ", "))
		}
		fmt.Fprintf(&b, "type %sDefaultIndex struct{ items []%s }\n", p.Base, item)
		fmt.Fprintf(&b, "\n// New%sDefaultIndex keeps the items.\nfunc New%sDefaultIndex(items []%s) *%sDefaultIndex {\n\treturn &%sDefaultIndex{items: items}\n}\n", p.Base, p.Base, item, p.Base, p.Base)
		fmt.Fprintf(&b, "\n// Run calls port.%s for every item.\nfunc (x *%sDefaultIndex) Run(%s) ([]%s, error) {\n\treturn goany.Parallel(len(x.items), func(i int) (%s, error) { return port.%s(%s) })\n}\n",
			p.Func.GoName, p.Base, strings.Join(params, ", "), ret, ret, p.Func.GoName, strings.Join(call, ", "))
	}
	return gofmt("batch/batch.go", b.String())
}

// wireGoBatch writes the wire side of one batch into wire.go: building it from the items the
// wrapper sends, and its run and rank.
func wireGoBatch(b *strings.Builder, lang core.Lang, p BatchPlan) {
	utf16 := traits(lang).FloatNumbers()
	var items string
	switch p.ItemType().Kind {
	case Str:
		items = fmt.Sprintf("r.ReadJoined(%v)", utf16)
	default:
		items = goRead(lang, Type{Kind: Slice, Elem: &Type{Kind: p.ItemType().Kind}})
	}
	lower := strings.ToLower(p.Class[:1]) + p.Class[1:]
	fmt.Fprintf(b, "\n// new%s builds a %s from the items the wrapper sends.\nfunc new%s(r *goany.Reader) (goany.BatchRunner, error) {\n\titems := %s\n\tif err := r.Finish(); err != nil {\n\t\tpanic(\"go-anything: the items of %s did not decode: \" + err.Error())\n\t}\n\treturn %s{batch.New%s(items)}, nil\n}\n",
		p.Class, p.Class, p.Class, items, p.Class, lower, p.Class)
	fmt.Fprintf(b, "\ntype %s struct{ b *batch.%s }\n", lower, p.Class)
	fixed := p.Fixed()
	var names, decls []string
	for i, q := range fixed {
		names = append(names, fmt.Sprintf("p%d", i))
		decls = append(decls, fmt.Sprintf("p%d %s", i, GoType(q.Type)))
	}
	// The arguments: binary, or a JSON array (mode 1) that decodes as the JSON wire decodes a
	// call's, with its messages.
	fmt.Fprintf(b, "\n// %sArgs reads the arguments of a run or rank: the other parameters, then min for rank.\nfunc %sArgs(r *goany.Reader, rank bool) (%s, err error) {\n", lower, lower, strings.Join(append(append([]string{}, decls...), "min float64"), ", "))
	b.WriteString("\tif a, ok := r.ArgsMode(); ok {\n")
	for i, q := range fixed {
		fmt.Fprintf(b, "\t\tif p%d, err = goany.Arg(a, %d, %q, %s); err != nil {\n\t\t\treturn\n\t\t}\n", i, i, q.Name, decoder(q.Type))
	}
	fmt.Fprintf(b, "\t\tif rank {\n\t\t\tmin, err = goany.Arg(a, %d, \"min\", goany.Float64)\n\t\t}\n\t\treturn\n\t}\n", len(fixed))
	for i, q := range fixed {
		fmt.Fprintf(b, "\tp%d = %s\n", i, goRead(lang, q.Type))
	}
	b.WriteString("\tif rank {\n\t\tmin = r.Float()\n\t}\n\tif r.Finish() != nil {\n\t\terr = goany.ErrFallback\n\t}\n\treturn\n}\n")
	ret := p.Func.Ret
	var write string
	switch ret.Kind {
	case Str:
		write = fmt.Sprintf("w.WriteJoined(out, %v)", utf16)
	default:
		write = goWrite(lang, Type{Kind: Slice, Elem: &Type{Kind: ret.Kind}}, "out")
	}
	all := strings.Join(append(append([]string{}, names...), "_"), ", ")
	fmt.Fprintf(b, "\nfunc (x %s) Run(r *goany.Reader, w *goany.Writer) error {\n\t%s, err := %sArgs(r, false)\n\tif err != nil {\n\t\treturn err\n\t}\n\tout, err := x.b.Run(%s)\n\tif err != nil {\n\t\treturn err\n\t}\n\t%s\n\treturn nil\n}\n",
		lower, all, lower, strings.Join(names, ", "), write)
	if !p.Ranks() {
		fmt.Fprintf(b, "\nfunc (x %s) Rank(*goany.Reader, *goany.Writer) error {\n\tpanic(\"go-anything: %s has no rank: its results are not numbers\")\n}\n", lower, p.Class)
		return
	}
	all = strings.Join(append(append([]string{}, names...), "min"), ", ")
	fmt.Fprintf(b, "\nfunc (x %s) Rank(r *goany.Reader, w *goany.Writer) error {\n\t%s, err := %sArgs(r, true)\n\tif err != nil {\n\t\treturn err\n\t}\n\torder, err := x.b.Rank(%s)\n\tif err != nil {\n\t\treturn err\n\t}\n\tgoany.WriteSlice(w, order, (*goany.Writer).U32)\n\treturn nil\n}\n",
		lower, all, lower, all)
}

// FindIndex reads port.go for the index a batch's port may define (FuzzyScoreIndex), and checks
// its signatures: New<Index>(items []T) *<Index>, (*<Index>).Run(<other parameters>) ([]R, error)
// and, optionally, (*<Index>).Rank(<other parameters>, min float64) ([]uint32, error). It returns
// "" when port.go defines none.
func FindIndex(portSrc []byte, p BatchPlan) (index string, ranks bool, err error) {
	file, err := parser.ParseFile(token.NewFileSet(), core.PortFile, portSrc, parser.SkipObjectResolution)
	if err != nil {
		return "", false, fmt.Errorf("%s does not parse: %w", core.PortFile, err)
	}
	return FindIndexIn([]*ast.File{file}, p)
}

// FindIndexIn is FindIndex over the parsed files of the port package, which may split the index
// type, its constructor and its methods over several files.
func FindIndexIn(files []*ast.File, p BatchPlan) (index string, ranks bool, err error) {
	name := p.IndexName()
	declared := false
	funcs := map[string]*ast.FuncType{}
	methods := map[string]*ast.FuncType{}
	var decls []ast.Decl
	for _, f := range files {
		decls = append(decls, f.Decls...)
	}
	for _, d := range decls {
		switch d := d.(type) {
		case *ast.GenDecl:
			for _, s := range d.Specs {
				if ts, ok := s.(*ast.TypeSpec); ok && ts.Name.Name == name {
					declared = true
				}
			}
		case *ast.FuncDecl:
			if d.Recv == nil {
				funcs[d.Name.Name] = d.Type
			} else if len(d.Recv.List) == 1 && types.ExprString(d.Recv.List[0].Type) == "*"+name {
				methods[d.Name.Name] = d.Type
			}
		}
	}
	if !declared {
		return "", false, nil
	}
	sig := func(ft *ast.FuncType) (params, results []string) {
		for _, f := range ft.Params.List {
			for range max(len(f.Names), 1) {
				params = append(params, types.ExprString(f.Type))
			}
		}
		if ft.Results != nil {
			for _, f := range ft.Results.List {
				for range max(len(f.Names), 1) {
					results = append(results, types.ExprString(f.Type))
				}
			}
		}
		return params, results
	}
	item, ret := GoType(p.ItemType()), GoType(p.Func.Ret)
	var fixed []string
	for _, q := range p.Fixed() {
		fixed = append(fixed, GoType(q.Type))
	}
	want := func(what, got, wanted string) error {
		return fmt.Errorf("%s defines %s for the batch of `%s`, but %s is %s: want %s", core.PortFile, name, p.Func.Export.Name, what, got, wanted)
	}
	show := func(params, results []string) string {
		out := "func(" + strings.Join(params, ", ") + ")"
		switch len(results) {
		case 0:
		case 1:
			out += " " + results[0]
		default:
			out += " (" + strings.Join(results, ", ") + ")"
		}
		return out
	}
	newSig := show([]string{"items []" + item}, []string{"*" + name})
	ft, ok := funcs["New"+name]
	if !ok {
		return "", false, want("New"+name, "missing", newSig)
	}
	if params, results := sig(ft); strings.Join(params, ",") != "[]"+item || strings.Join(results, ",") != "*"+name {
		return "", false, want("New"+name, show(params, results), newSig)
	}
	runSig := show(fixed, []string{"[]" + ret, "error"})
	ft, ok = methods["Run"]
	if !ok {
		return "", false, want("its Run", "missing", runSig)
	}
	if params, results := sig(ft); strings.Join(params, ",") != strings.Join(fixed, ",") || strings.Join(results, ",") != "[]"+ret+",error" {
		return "", false, want("its Run", show(params, results), runSig)
	}
	if ft, ok := methods["Rank"]; ok {
		rankSig := show(append(append([]string{}, fixed...), "float64"), []string{"[]uint32", "error"})
		if !p.Ranks() {
			return "", false, fmt.Errorf("%s: %s has Rank, but `%s` returns %s, which is not ranked", core.PortFile, name, p.Func.Export.Name, ret)
		}
		if params, results := sig(ft); strings.Join(params, ",") != strings.Join(append(append([]string{}, fixed...), "float64"), ",") || strings.Join(results, ",") != "[]uint32,error" {
			return "", false, want("its Rank", show(params, results), rankSig)
		}
		ranks = true
	}
	return name, ranks, nil
}
