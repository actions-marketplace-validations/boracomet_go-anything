// Package kotlin is the Kotlin source-language plugin: Gradle (Kotlin DSL or Groovy) and Maven
// modules, imports, the facts `analyze` scores, and the JVM-visible functions a Kotlin file
// exposes (top-level functions, and `@JvmStatic` functions of an `object` or a `companion
// object`), with Kotlin types mapped into the type dialect. It is the counterpart of
// rust-anything's `lang/kotlin.rs`.
package kotlin

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/modules"
	"github.com/boracomet/go-anything/internal/risks"
	"github.com/boracomet/go-anything/internal/syntax"
	"github.com/boracomet/go-anything/internal/walk"
)

func init() { core.RegisterPlugin(Plugin{}) }

// Plugin is Kotlin as a source language. It implements core.Plugin and lang.Analyzer.
type Plugin struct{}

var _ lang.Analyzer = Plugin{}

func (Plugin) Lang() core.Lang                { return core.LangKotlin }
func (Plugin) Name() string                   { return "Kotlin" }
func (Plugin) Registry() string               { return "Maven" }
func (Plugin) Extensions() []string           { return []string{"kt"} }
func (Plugin) NeedsHost([]lang.Platform) bool { return false }

// UnitBridge: a Kotlin unit reaches Go through the C shared library, loaded on the JVM with the
// Foreign Function & Memory API (java.lang.foreign).
func (Plugin) UnitBridge(bool) core.BridgeKind { return core.BridgeCShared }

// skipDirs are folders discovery never enters (rust-anything's SKIP_DIRS).
var skipDirs = []string{"build", ".gradle", ".idea", "out", "target", "node_modules", "bin", ".kotlin"}

// SkipsDir: `src/main/kotlin/build/` can be a real package; other `build/` folders are output.
func (Plugin) SkipsDir(_, dir string) bool {
	name := dir[strings.LastIndex(dir, "/")+1:]
	for _, s := range skipDirs {
		if s != name {
			continue
		}
		if name == "build" {
			for _, part := range strings.Split(dir, "/") {
				if part == "src" {
					return false
				}
			}
		}
		return true
	}
	return false
}

// Detect scores a repository: a Gradle build with Kotlin sources and no Java sources, else the
// number of `.kt` files. A module with both, and a Maven module, stay Java's unless `--lang
// kotlin` says otherwise (rust-anything's `Lang::detect`).
func (Plugin) Detect(root string) int {
	files, err := walk.Files(root, func(rel string, isDir bool) bool {
		return !(isDir && (Plugin{}).SkipsDir(root, rel))
	})
	if err != nil {
		return 0
	}
	kt, java := 0, 0
	for _, f := range files {
		switch {
		case strings.HasSuffix(f, ".kt"):
			kt++
		case strings.HasSuffix(f, ".java"):
			java++
		}
	}
	if kt == 0 {
		return 0
	}
	if _, err := os.Stat(filepath.Join(root, "pom.xml")); err == nil {
		return kt
	}
	if java == 0 {
		for _, b := range []string{"build.gradle.kts", "build.gradle", "settings.gradle.kts"} {
			if _, err := os.Stat(filepath.Join(root, b)); err == nil {
				return 1_000_000
			}
		}
	}
	return kt
}

func (Plugin) Discover(root string) (*lang.Workspace, error) { return Discover(root) }

// Discover finds the build files (`build.gradle.kts`, `build.gradle`, `pom.xml`) and the `.kt`
// files under root. A file under `src/test/` or `src/androidTest/`, or named `*Test.kt`, is a
// test.
func Discover(root string) (*lang.Workspace, error) {
	rels, err := walk.Files(root, func(rel string, isDir bool) bool {
		return !(isDir && (Plugin{}).SkipsDir(root, rel))
	})
	if err != nil {
		return nil, err
	}
	var packages []lang.Package
	type file struct {
		path string
		kind lang.FileKind
	}
	var files []file
	isDir := func(rel string) bool {
		st, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel)))
		return err == nil && st.IsDir()
	}
	for _, rel := range rels {
		name := rel[strings.LastIndex(rel, "/")+1:]
		dir := ""
		if i := strings.LastIndex(rel, "/"); i >= 0 {
			dir = rel[:i]
		}
		switch {
		case name == "pom.xml" || name == "build.gradle" || name == "build.gradle.kts":
			data, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
			deps, dev := dependencies(string(data))
			pkgName := dir
			if dir == "" {
				pkgName = filepath.Base(root)
			}
			src := dir
			switch {
			case isDir(lang.Join(dir, "src/main/kotlin")):
				src = lang.Join(dir, "src/main/kotlin")
			case isDir(lang.Join(dir, "src/main/java")):
				src = lang.Join(dir, "src/main/java")
			}
			packages = append(packages, lang.Package{Name: pkgName, Dir: dir, SrcRoot: src, Deps: deps, DevDeps: dev})
		case strings.HasSuffix(name, ".kt"):
			kind := lang.Source
			if strings.Contains(rel, "src/test/") || strings.Contains(rel, "src/androidTest/") || strings.HasSuffix(name, "Test.kt") {
				kind = lang.Test
			}
			files = append(files, file{rel, kind})
		}
	}
	if len(packages) == 0 {
		src := ""
		switch {
		case isDir("src/main/kotlin"):
			src = "src/main/kotlin"
		case isDir("src"):
			src = "src"
		}
		packages = append(packages, lang.Package{Name: filepath.Base(root), SrcRoot: src})
	}
	sort.SliceStable(packages, func(i, j int) bool { return packages[i].Dir < packages[j].Dir })
	// One package per folder: a folder with both a pom.xml and a build.gradle.kts keeps both
	// files' dependencies.
	var merged []lang.Package
	for _, p := range packages {
		if n := len(merged); n > 0 && merged[n-1].Dir == p.Dir {
			merged[n-1].Deps = append(merged[n-1].Deps, p.Deps...)
			merged[n-1].DevDeps = append(merged[n-1].DevDeps, p.DevDeps...)
			continue
		}
		merged = append(merged, p)
	}
	packages = merged
	sort.Slice(files, func(i, j int) bool { return files[i].path < files[j].path })
	ws := &lang.Workspace{Packages: packages}
	for _, f := range files {
		best, bestLen := 0, -1
		for i, p := range packages {
			if (p.Dir == "" || strings.HasPrefix(f.path, p.Dir+"/")) && len(p.Dir) > bestLen {
				best, bestLen = i, len(p.Dir)
			}
		}
		ws.Files = append(ws.Files, lang.SourceFile{Path: f.path, Package: best, Kind: f.kind})
	}
	return ws, nil
}

var (
	gradleDep = regexp.MustCompile(`\b(implementation|api|compileOnly|runtimeOnly|kapt|ksp|testImplementation|testRuntimeOnly|testCompileOnly|androidTestImplementation|debugImplementation)\s*\(?\s*["']([^"':]+):([^"':]+)(?::[^"']*)?["']`)
	mavenDep  = regexp.MustCompile(`(?s)<dependency>(.*?)</dependency>`)
	mavenTag  = func(tag string) *regexp.Regexp {
		return regexp.MustCompile(`<` + tag + `>\s*([^<\s]+)\s*</` + tag + `>`)
	}
	mavenGroup = mavenTag("groupId")
	mavenArtID = mavenTag("artifactId")
	mavenScope = mavenTag("scope")
	xmlComment = regexp.MustCompile(`(?s)<!--.*?-->`)
)

// dependencies reads `group:artifact` coordinates from a Gradle build script or a pom.xml: the
// runtime ones, and the test ones (rust-anything's `java::dependencies`). A commented-out line
// is not a dependency.
func dependencies(text string) (deps, dev []string) {
	add := func(list *[]string, name string) {
		for _, x := range *list {
			if x == name {
				return
			}
		}
		*list = append(*list, name)
	}
	if strings.Contains(text, "<project") {
		text = xmlComment.ReplaceAllString(text, "")
		for _, m := range mavenDep.FindAllStringSubmatch(text, -1) {
			g, a := mavenGroup.FindStringSubmatch(m[1]), mavenArtID.FindStringSubmatch(m[1])
			if g == nil || a == nil {
				continue
			}
			name := g[1] + ":" + a[1]
			if s := mavenScope.FindStringSubmatch(m[1]); s != nil && s[1] == "test" {
				add(&dev, name)
			} else {
				add(&deps, name)
			}
		}
		return deps, dev
	}
	text = lang.WithoutSlashComments(text)
	for _, m := range gradleDep.FindAllStringSubmatch(text, -1) {
		name := m[2] + ":" + m[3]
		if strings.HasPrefix(m[1], "test") || strings.HasPrefix(m[1], "androidTest") {
			add(&dev, name)
		} else {
			add(&deps, name)
		}
	}
	return deps, dev
}

func (Plugin) Scan(path, text string) *lang.FileFacts { return Scan(text) }

// Scan reads one Kotlin file: imports, risks and loops (rust-anything's `kotlin::scan`), and the
// environment, clock and randomness reads every non-Python, non-TS language adds.
func Scan(source string) *lang.FileFacts {
	facts := &lang.FileFacts{LOC: syntax.CodeLines(source, []string{"//", "/*", "*", "*/"})}
	b := []byte(source)
	tree, err := syntax.Parse(syntax.Kotlin, b)
	if err != nil {
		return facts
	}
	defer tree.Close()
	root := tree.Root()
	if root.HasError() {
		facts.ParseErrors = 1
	}
	add := func(r risks.Risk, n *sitter.Node) { facts.AddRisk(r, syntax.Line(n)) }
	syntax.Walk(root, func(node *sitter.Node) bool {
		switch node.Kind() {
		case "import":
			spec := strings.TrimSpace(strings.TrimPrefix(syntax.Text(node, b), "import"))
			switch {
			case strings.HasPrefix(spec, "kotlinx.coroutines"):
				add(risks.Concurrency, node)
			case strings.HasPrefix(spec, "kotlin.reflect"):
				add(risks.Reflection, node)
			case strings.HasPrefix(spec, "java.util.regex") || strings.HasPrefix(spec, "kotlin.text.Regex"):
				add(risks.RegexSyntax, node)
			case spec == "java.util.HashMap" || spec == "java.util.HashSet" ||
				spec == "kotlin.collections.HashMap" || spec == "kotlin.collections.HashSet":
				add(risks.UnorderedIteration, node)
			}
			facts.Imports = append(facts.Imports, lang.Import{Specifier: spec})
			return false
		case "nullable_type":
			add(risks.NullReferences, node)
		case "throw_expression", "try_expression":
			add(risks.Exceptions, node)
		case "is_expression", "type_test", "as_expression":
			add(risks.DynamicTyping, node)
		case "lambda_parameters":
			add(risks.Callbacks, node)
		case "lambda_literal":
			if implicitArgument(node, b) {
				add(risks.Callbacks, node)
			}
		case "delegation_specifiers":
			add(risks.ClassInheritance, node)
		case "annotation":
			if a := syntax.Text(node, b); strings.Contains(a, "Synchronized") || strings.Contains(a, "Volatile") {
				add(risks.Concurrency, node)
			}
		case "binary_expression":
			op := ""
			if o := syntax.Field(node, "operator"); o != nil {
				op = syntax.Text(o, b)
			}
			switch op {
			case "/", "%":
				add(risks.DivisionSemantics, node)
			case "<<", ">>", ">>>", "*":
				add(risks.IntegerSemantics, node)
			}
		case "for_statement", "while_statement", "do_while_statement":
			facts.Loops++
		case "call_expression":
			callee := syntax.Text(node, b)
			for _, nr := range []struct {
				needle string
				risk   risks.Risk
			}{
				{"substring", risks.StringOffsets}, {"charAt", risks.StringOffsets}, {"indexOf", risks.StringOffsets},
				{"toInt(", risks.IntegerSemantics}, {"toLong(", risks.IntegerSemantics},
				{"getClass", risks.Reflection}, {"javaClass", risks.Reflection}, {"forName", risks.Reflection},
				{"getDeclaredMethod", risks.Reflection}, {"newInstance", risks.Reflection}, {"::class", risks.Reflection},
				{"synchronized(", risks.Concurrency},
			} {
				if strings.Contains(callee, nr.needle) {
					add(nr.risk, node)
				}
			}
			for _, h := range []string{"HashMap(", "HashMap<", "HashSet(", "HashSet<", "hashMapOf(", "hashMapOf<", "hashSetOf(", "hashSetOf<"} {
				if hasAny(callee, h) {
					add(risks.UnorderedIteration, node)
					break
				}
			}
			if kids := syntax.NamedChildren(node); len(kids) > 0 {
				if IsSingletonCall(strings.Join(strings.Fields(syntax.Text(kids[0], b)), "")) {
					add(risks.AppState, node)
				}
			}
			if i := strings.Index(callee, "Regex("); i >= 0 && risks.RegexNeedsFancy(callee[i+len("Regex("):], "") {
				add(risks.RegexSyntax, node)
			}
		}
		return true
	})
	scanStateRisks(source, facts)
	return facts
}

// scanStateRisks adds the environment, clock and randomness risks by the names Kotlin reads them
// with, once per line (rust-anything's `effects::scan_risks`).
func scanStateRisks(source string, facts *lang.FileFacts) {
	for n, line := range strings.Split(lang.JoinCallParens(blank(source)), "\n") {
		for _, list := range []struct {
			needles []string
			risk    risks.Risk
		}{{environmentReads, risks.SharedState}, {clockAndRandom, risks.ClockAndRandom}} {
			for _, needle := range list.needles {
				if hasAny(line, needle) {
					facts.AddRisk(list.risk, n+1)
					break
				}
			}
		}
	}
}

// IsSingletonCall is a call of a singleton's static accessor: `Config.instance()`,
// `Registry.getInstance()`, or a bare `getInstance()` (rust-anything's `is_singleton_call`).
func IsSingletonCall(call string) bool {
	owner, name := "", call
	if i := strings.LastIndex(call, "."); i >= 0 {
		owner, name = call[:i], call[i+1:]
	}
	accessor := name == "instance" || name == "getInstance"
	last := owner[strings.LastIndex(owner, ".")+1:]
	class := last != "" && last[0] >= 'A' && last[0] <= 'Z'
	return accessor && (class || (owner == "" && name == "getInstance"))
}

// Resolve: `kotlin.*`, `java.*`, `javax.*`, `jdk.*`, `sun.*` are the platform; a package path
// is a file of the workspace (`a/b/C.kt`) or any file in its folder (`package a.b` maps to a
// folder); the rest is a Maven dependency named by its first two segments.
func (Plugin) Resolve(from, spec string, ix *lang.Index) lang.Resolution {
	spec = strings.TrimSpace(strings.Split(spec, " as ")[0])
	wildcard := strings.HasSuffix(spec, ".*")
	first, _, _ := strings.Cut(spec, ".")
	switch first {
	case "kotlin", "java", "javax", "jdk", "sun":
		return lang.Resolution{Kind: lang.ToPlatform}
	}
	if strings.HasPrefix(spec, "com.sun.") {
		return lang.Resolution{Kind: lang.ToPlatform}
	}
	path := strings.ReplaceAll(strings.TrimSuffix(spec, ".*"), ".", "/")
	find := func(p string) (int, bool) {
		for _, pkg := range ix.Workspace.Packages {
			if i, ok := ix.Files[lang.Join(pkg.SrcRoot, p+".kt")]; ok {
				return i, true
			}
			dir := lang.Join(pkg.SrcRoot, p)
			best := ""
			for f := range ix.Files {
				if lang.Dir(f) == dir && (best == "" || f < best) {
					best = f
				}
			}
			if best != "" {
				return ix.Files[best], true
			}
		}
		return 0, false
	}
	if i, ok := find(path); ok {
		return lang.Resolution{Kind: lang.ToFile, File: i}
	}
	if !wildcard {
		if j := strings.LastIndex(path, "/"); j > 0 {
			if i, ok := find(path[:j]); ok {
				return lang.Resolution{Kind: lang.ToFile, File: i}
			}
		}
	}
	if name, ok := modules.LongestPrefix("kotlin", spec); ok {
		return lang.Resolution{Kind: lang.ToExternal, Name: name}
	}
	parts := strings.SplitN(spec, ".", 3)
	if len(parts) > 2 {
		parts = parts[:2]
	}
	return lang.Resolution{Kind: lang.ToExternal, Name: strings.Join(parts, ".")}
}

// Lookup: the Kotlin table is keyed by `group`, the part of `group:artifact` before the colon.
func (Plugin) Lookup(dep string) (modules.Match, bool) {
	key, _, _ := strings.Cut(dep, ":")
	return modules.Find("kotlin", key)
}

// Exports reads one unit (a unit id from `analyze`, or a source file, relative to root) and
// sorts what it offers into what can cross the bridge and what stays in the original.
func (Plugin) Exports(root, unit string) (*core.UnitExports, error) {
	ws, err := Discover(root)
	if err != nil {
		return nil, err
	}
	files := lang.UnitFiles(ws, unit)
	if len(files) == 0 {
		rel := strings.TrimPrefix(unit, "./")
		if st, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err == nil && !st.IsDir() && strings.HasSuffix(rel, ".kt") {
			files = []string{rel}
		}
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no unit or source file `%s`", unit)
	}
	plan := lang.NewPlanner(files)
	var unitFns []lang.Fn
	for _, f := range files {
		data, err := lang.ReadSource(filepath.Join(root, filepath.FromSlash(f)))
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", f, err)
		}
		fns, _ := Read(f, data)
		unitFns = append(unitFns, fns...)
		plan.AddFile(fns, nil, nil, false)
	}
	// The objects and helpers of other files the unit calls carry the state they reach.
	var repo []string
	for _, f := range ws.Files {
		if strings.HasSuffix(f.Path, ".kt") {
			repo = append(repo, f.Path)
		}
	}
	return plan.Finish(true, lang.OutsideState(unitFns, repo, func(f string) []lang.Fn {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f)))
		if err != nil {
			return nil
		}
		fns, _ := Read(f, data)
		return fns
	})), nil
}

// implicitCollectionCalls are the collection methods whose lambda takes one implicit `it`.
var implicitCollectionCalls = setOf("map", "mapNotNull", "flatMap", "filter", "filterNot", "forEach", "onEach",
	"let", "also", "takeIf", "takeUnless", "first", "firstOrNull", "last", "lastOrNull", "find", "count",
	"any", "all", "none", "groupBy", "associateBy", "associateWith", "sortedBy", "sumOf")

var implicitCollectionFactories = setOf("listOf", "mutableListOf", "setOf", "mutableSetOf", "arrayListOf", "emptyList",
	"emptySet", "arrayOf", "intArrayOf", "longArrayOf", "sequenceOf")

var implicitCollectionTypes = setOf("List", "MutableList", "Set", "MutableSet", "Collection", "Iterable", "Array",
	"Sequence", "IntArray", "LongArray")

// implicitArgument reports whether the lambda binds one implicit argument (`xs.map { it + 1 }`),
// a callback like one with a written parameter. Only a known collection receiver counts: a bare
// `map` or a method on an unknown receiver may take `() -> T`, and `run`/`apply` take none.
func implicitArgument(lambda *sitter.Node, src []byte) bool {
	for _, c := range syntax.Children(lambda) {
		if c.Kind() == "lambda_parameters" || c.Kind() == "->" {
			return false
		}
	}
	var call *sitter.Node
	for n := lambda.Parent(); n != nil; n = n.Parent() {
		switch n.Kind() {
		case "annotated_lambda", "value_argument", "value_arguments":
			continue
		case "call_expression":
			call = n
		}
		break
	}
	if call == nil {
		return false
	}
	kids := syntax.NamedChildren(call)
	if len(kids) == 0 {
		return false
	}
	callee := kids[0]
	target := callee
	if callee.Kind() == "call_expression" {
		if inner := syntax.NamedChildren(callee); len(inner) > 0 {
			target = inner[0]
		}
	}
	switch syntax.Text(target, src) {
	case "kotlin.repeat":
		return true
	case "repeat":
		return true
	}
	if callee.Kind() != "navigation_expression" {
		return false
	}
	parts := syntax.NamedChildren(callee)
	if len(parts) != 2 || !implicitCollectionCalls[syntax.Text(parts[1], src)] {
		return false
	}
	receiver := parts[0]
	switch receiver.Kind() {
	case "call_expression":
		if f := syntax.NamedChildren(receiver); len(f) > 0 {
			return implicitCollectionFactories[strings.TrimPrefix(syntax.Text(f[0], src), "kotlin.collections.")]
		}
	case "identifier":
		name := syntax.Text(receiver, src)
		for fn := lambda.Parent(); fn != nil; fn = fn.Parent() {
			if fn.Kind() != "function_declaration" {
				continue
			}
			for _, params := range syntax.NamedChildren(fn) {
				if params.Kind() != "function_value_parameters" {
					continue
				}
				for _, p := range syntax.NamedChildren(params) {
					if p.Kind() != "parameter" {
						continue
					}
					kp := syntax.NamedChildren(p)
					if len(kp) < 2 || syntax.Text(kp[0], src) != name {
						continue
					}
					head, _, _ := strings.Cut(syntax.Text(kp[len(kp)-1], src), "<")
					return implicitCollectionTypes[strings.TrimSpace(head)]
				}
			}
			break
		}
	}
	return false
}
