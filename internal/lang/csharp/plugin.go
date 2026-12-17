// Package csharp is the C# source-language plugin: .csproj projects and their NuGet packages,
// `using` directives, risks, the package-to-module table, and the `public static` methods of
// public classes with C# types mapped into the type dialect. A unit is a folder. It is the
// counterpart of rust-anything's `lang/csharp.rs`.
package csharp

import (
	"fmt"
	"os"
	"path/filepath"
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

// Plugin is C# as a source language. It implements core.Plugin and lang.Analyzer.
type Plugin struct{}

var _ lang.Analyzer = Plugin{}

func (Plugin) Lang() core.Lang                { return core.LangCSharp }
func (Plugin) Name() string                   { return "C#" }
func (Plugin) Registry() string               { return "NuGet" }
func (Plugin) Extensions() []string           { return []string{"cs"} }
func (Plugin) NeedsHost([]lang.Platform) bool { return false }

// UnitBridge: a C# unit reaches Go through the C shared library, loaded with P/Invoke.
func (Plugin) UnitBridge(bool) core.BridgeKind { return core.BridgeCShared }

// SkipDirs are folders discovery never enters: build output, packages, test results.
var SkipDirs = []string{"bin", "obj", ".vs", "packages", "TestResults", "node_modules", "artifacts"}

func (Plugin) SkipsDir(_, dir string) bool {
	name := dir[strings.LastIndex(dir, "/")+1:]
	for _, s := range SkipDirs {
		if s == name {
			return true
		}
	}
	return false
}

// testPackages are packages a test project references.
var testPackages = []string{"xunit", "NUnit", "MSTest.TestFramework", "Microsoft.NET.Test.Sdk"}

// buildOnly are NuGet packages that only run at build or analysis time (Source Link, reference
// assemblies, analyzers, versioning, coverage): not runtime dependencies.
var buildOnly = []string{
	"Microsoft.SourceLink.", "Microsoft.NETFramework.ReferenceAssemblies",
	"Microsoft.CodeAnalysis.NetAnalyzers", "Microsoft.CodeAnalysis.PublicApiAnalyzers",
	"Microsoft.CodeAnalysis.BannedApiAnalyzers", "StyleCop.Analyzers", "Nerdbank.GitVersioning",
	"MinVer", "coverlet.", "Roslynator.", "SonarAnalyzer.",
}

// IsBuildOnly reports whether a NuGet package only runs at build or analysis time.
func IsBuildOnly(name string) bool {
	for _, p := range buildOnly {
		if len(name) >= len(p) && strings.EqualFold(name[:len(p)], p) {
			return true
		}
	}
	return false
}

// WithoutXMLComments is a project file with its `<!-- -->` comments removed.
func WithoutXMLComments(text string) string {
	text = strings.TrimPrefix(text, "\ufeff")
	var b strings.Builder
	rest := text
	for {
		start := strings.Index(rest, "<!--")
		if start < 0 {
			break
		}
		b.WriteString(rest[:start])
		end := strings.Index(rest[start:], "-->")
		if end < 0 {
			return b.String()
		}
		rest = rest[start+end+3:]
	}
	b.WriteString(rest)
	return b.String()
}

// attribute is the value of `name="..."` (or single quotes) in a tag.
func attribute(tag, name string) (string, bool) {
	rest := tag
	for {
		pos := strings.Index(rest, name)
		if pos < 0 {
			return "", false
		}
		beforeOK := pos == 0 || strings.ContainsAny(rest[pos-1:pos], " \t\r\n")
		after := rest[pos+len(name):]
		if beforeOK {
			a := strings.TrimLeft(after, " \t\r\n")
			if v, ok := strings.CutPrefix(a, "="); ok {
				v = strings.TrimLeft(v, " \t\r\n")
				if v != "" && (v[0] == '"' || v[0] == '\'') {
					if end := strings.IndexByte(v[1:], v[0]); end >= 0 {
						return v[1 : 1+end], true
					}
				}
			}
		}
		rest = after
	}
}

// openTagEnd is the index of the `>` that closes an opening tag, skipping any inside a quoted
// attribute value (`Condition="'$(A)' > 'b'"`).
func openTagEnd(text string) int {
	var quote rune
	for i, ch := range text {
		switch {
		case quote != 0:
			if ch == quote {
				quote = 0
			}
		case ch == '"' || ch == '\'':
			quote = ch
		case ch == '>':
			return i
		}
	}
	return -1
}

// elements is the trimmed body of every `<tag ...>...</tag>` outside comments, in order. The
// opening tag may carry attributes; a self-closing tag has no body and is skipped.
func elements(text, tag string) []string {
	text = WithoutXMLComments(text)
	var out []string
	closing := "</" + tag
	for _, chunk := range strings.Split(text, "<"+tag)[1:] {
		if chunk == "" || !(chunk[0] == '>' || strings.ContainsAny(chunk[:1], " \t\r\n")) {
			continue
		}
		end := openTagEnd(chunk)
		if end < 0 || strings.HasSuffix(strings.TrimRight(chunk[:end], " \t\r\n"), "/") {
			continue
		}
		rest := chunk[end+1:]
		for from := 0; ; {
			i := strings.Index(rest[from:], closing)
			if i < 0 {
				break
			}
			i += from
			if strings.HasPrefix(strings.TrimLeft(rest[i+len(closing):], " \t\r\n"), ">") {
				out = append(out, strings.TrimSpace(rest[:i]))
				break
			}
			from = i + len(closing)
		}
	}
	return out
}

// element is the text of the first `<tag>...</tag>`, trimmed; "" when it is missing or empty.
func element(text, tag string) string {
	if all := elements(text, tag); len(all) > 0 {
		return all[0]
	}
	return ""
}

type packageRef struct {
	name      string
	buildOnly bool
}

// allPackageReferences is every `<PackageReference Include="...">` outside comments, with whether
// it is build-only (the list above, or `PrivateAssets="all"` as an attribute or child element).
func allPackageReferences(text string) []packageRef {
	text = WithoutXMLComments(text)
	var out []packageRef
	parts := strings.Split(text, "<PackageReference")
	for _, tag := range parts[1:] {
		if tag == "" || !strings.ContainsAny(tag[:1], " \t\r\n>/") {
			continue
		}
		openEnd := strings.IndexByte(tag, '>')
		if openEnd < 0 {
			continue
		}
		open := tag[:openEnd]
		name, ok := attribute(open, "Include")
		if !ok {
			continue
		}
		private, _ := attribute(open, "PrivateAssets")
		build := IsBuildOnly(name) || strings.EqualFold(strings.TrimSpace(private), "all")
		if !build && !strings.HasSuffix(strings.TrimRight(open, " \t\r\n"), "/") {
			body, _, _ := strings.Cut(tag[openEnd+1:], "</PackageReference>")
			build = strings.EqualFold(element(body, "PrivateAssets"), "all")
		}
		out = append(out, packageRef{name, build})
	}
	return out
}

// PackageReferences are the `Include` of each runtime `<PackageReference>` of a project file.
func PackageReferences(text string) []string {
	var out []string
	for _, r := range allPackageReferences(text) {
		if !r.buildOnly {
			out = append(out, r.name)
		}
	}
	return out
}

// IsTestProject: the project references a test framework or says `IsTestProject` (case-insensitive).
func IsTestProject(text string) bool {
	text = WithoutXMLComments(text)
	for _, r := range allPackageReferences(text) {
		for _, t := range testPackages {
			if len(r.name) >= len(t) && strings.EqualFold(r.name[:len(t)], t) {
				return true
			}
		}
	}
	all := elements(text, "IsTestProject")
	return len(all) > 0 && strings.EqualFold(all[len(all)-1], "true")
}

// Detect scores a repository: a project or solution file (or Directory.Build.props) at the root,
// else the number of `.cs` files.
func (Plugin) Detect(root string) int {
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		n := e.Name()
		if strings.HasSuffix(n, ".csproj") || strings.HasSuffix(n, ".sln") || strings.HasSuffix(n, ".slnx") || n == "Directory.Build.props" {
			return 1_000_000
		}
	}
	files, err := walk.Files(root, func(rel string, isDir bool) bool { return !(isDir && (Plugin{}).SkipsDir(root, rel)) })
	if err != nil {
		return 0
	}
	n := 0
	for _, f := range files {
		if strings.HasSuffix(f, ".cs") {
			n++
		}
	}
	return n
}

func (Plugin) Discover(root string) (*lang.Workspace, error) { return Discover(root) }

// Discover finds the projects (`.csproj`) and the `.cs` files under root. A file belongs to the
// deepest project above it; a file of a test project, or named `*Tests.cs` or `*Test.cs`, is a
// test.
func Discover(root string) (*lang.Workspace, error) {
	rels, err := walk.Files(root, func(rel string, isDir bool) bool {
		return !(isDir && (Plugin{}).SkipsDir(root, rel))
	})
	if err != nil {
		return nil, err
	}
	var packages []lang.Package
	tests := map[string]bool{}
	var files []string
	for _, rel := range rels {
		name := rel[strings.LastIndex(rel, "/")+1:]
		dir := ""
		if i := strings.LastIndex(rel, "/"); i >= 0 {
			dir = rel[:i]
		}
		switch {
		case strings.HasSuffix(name, ".csproj"):
			data, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
			text := strings.TrimPrefix(string(data), "\ufeff")
			deps := PackageReferences(text)
			isTest := IsTestProject(text)
			p := lang.Package{Name: element(text, "AssemblyName"), Dir: dir, SrcRoot: dir}
			if p.Name == "" {
				p.Name = strings.TrimSuffix(name, ".csproj")
			}
			if isTest {
				tests[dir] = true
				p.DevDeps = deps
			} else {
				p.Deps = deps
			}
			packages = append(packages, p)
		case strings.HasSuffix(name, ".cs"):
			files = append(files, rel)
		}
	}
	if len(packages) == 0 {
		packages = append(packages, lang.Package{Name: filepath.Base(root)})
	}
	sort.SliceStable(packages, func(i, j int) bool { return packages[i].Dir < packages[j].Dir })
	dedup := packages[:0]
	for i, p := range packages {
		if i > 0 && p.Dir == packages[i-1].Dir {
			continue
		}
		dedup = append(dedup, p)
	}
	packages = dedup
	sort.Strings(files)
	ws := &lang.Workspace{Packages: packages}
	for _, path := range files {
		best, bestLen := 0, -1
		for i, p := range packages {
			if (p.Dir == "" || strings.HasPrefix(path, p.Dir+"/")) && len(p.Dir) > bestLen {
				best, bestLen = i, len(p.Dir)
			}
		}
		base := path[strings.LastIndex(path, "/")+1:]
		kind := lang.Source
		if tests[packages[best].Dir] || strings.HasSuffix(base, "Tests.cs") || strings.HasSuffix(base, "Test.cs") {
			kind = lang.Test
		}
		ws.Files = append(ws.Files, lang.SourceFile{Path: path, Package: best, Kind: kind})
	}
	return ws, nil
}

// CommentPrefixes start the lines of C# that are comments.
var CommentPrefixes = []string{"//", "/*", "* ", "*/"}

func stripCSGlobal(s string) string {
	return strings.TrimPrefix(strings.TrimSpace(s), "global::")
}

func isRegexType(ty string) bool {
	ty = stripCSGlobal(ty)
	return ty == "Regex" || ty == "System.Text.RegularExpressions.Regex"
}

func isUnorderedCollectionType(ty string) bool {
	ty = stripCSGlobal(ty)
	ty = strings.TrimPrefix(ty, "System.Collections.Generic.")
	return ty == "HashSet" || ty == "Dictionary" ||
		strings.HasPrefix(ty, "HashSet<") || strings.HasPrefix(ty, "Dictionary<")
}

func regexCall(node *sitter.Node, s []byte) bool {
	callee := ""
	if f := syntax.Field(node, "function"); f != nil {
		callee = stripCSGlobal(syntax.Text(f, s))
	}
	if !strings.HasPrefix(callee, "Regex.") && !strings.HasPrefix(callee, "System.Text.RegularExpressions.Regex.") {
		return false
	}
	for _, m := range []string{"IsMatch", "Match", "Matches", "Replace", "Split"} {
		if strings.HasSuffix(callee, "."+m) {
			return true
		}
	}
	return false
}

// patternRisk is the risk of a regex pattern argument: dynamic when it is not a literal, a syntax
// risk when the literal needs features Go's regexp lacks.
func patternRisk(pattern *sitter.Node, s []byte) (risks.Risk, bool) {
	if pattern == nil {
		return risks.DynamicRegex, true
	}
	var literal string
	switch pattern.Kind() {
	case "string_literal":
		literal = strings.ReplaceAll(strings.Trim(syntax.Text(pattern, s), `"`), `\\`, `\`)
	case "raw_string_literal":
		literal = strings.Trim(syntax.Text(pattern, s), `"`)
	case "verbatim_string_literal":
		literal = strings.Trim(strings.TrimPrefix(syntax.Text(pattern, s), "@"), `"`)
	default:
		return risks.DynamicRegex, true
	}
	return risks.RegexSyntax, risks.RegexNeedsFancy(literal, "")
}

// nthNamed is the n-th named child of n, or nil.
func nthNamed(n *sitter.Node, i int) *sitter.Node {
	if n == nil {
		return nil
	}
	kids := syntax.NamedChildren(n)
	if i < len(kids) {
		return kids[i]
	}
	return nil
}

func (Plugin) Scan(path, text string) *lang.FileFacts { return Scan(text) }

// Scan reads one C# file: its `using` directives and the risks the syntax tree shows, then the
// environment, clock and shared-state reads a text scan finds (rust-anything's `scan_risks`).
func Scan(source string) *lang.FileFacts {
	facts := &lang.FileFacts{LOC: syntax.CodeLines(source, CommentPrefixes)}
	b := []byte(source)
	tree, err := syntax.Parse(syntax.CSharp, b)
	if err != nil {
		return facts
	}
	defer tree.Close()
	root := tree.Root()
	if root.HasError() {
		facts.ParseErrors = 1
	}
	add := func(r risks.Risk, n *sitter.Node) { facts.AddRisk(r, syntax.Line(n)) }
	text := func(n *sitter.Node) string { return syntax.Text(n, b) }
	syntax.Walk(root, func(node *sitter.Node) bool {
		switch node.Kind() {
		case "using_directive":
			var name *sitter.Node
			for _, c := range syntax.NamedChildren(node) {
				if c.Kind() == "qualified_name" || c.Kind() == "identifier" {
					name = c
				}
			}
			if name == nil {
				return true
			}
			spec := text(name)
			isStatic := strings.Contains(text(node), "using static")
			switch {
			case strings.HasPrefix(spec, "System.Reflection"):
				add(risks.Reflection, node)
			case strings.HasPrefix(spec, "System.Threading"):
				add(risks.Concurrency, node)
			case strings.HasPrefix(spec, "System.Text.RegularExpressions"):
				add(risks.RegexSyntax, node)
			}
			if !isStatic || strings.Contains(spec, ".") {
				facts.Imports = append(facts.Imports, lang.Import{Specifier: spec})
			}
		case "lock_statement":
			add(risks.Concurrency, node)
		case "modifier":
			switch text(node) {
			case "volatile":
				add(risks.Concurrency, node)
			case "async":
				add(risks.Async, node)
			case "unsafe":
				add(risks.Pointers, node)
			}
		case "unsafe_statement", "pointer_type", "fixed_statement":
			add(risks.Pointers, node)
		case "await_expression":
			add(risks.Async, node)
		case "yield_statement", "query_expression":
			add(risks.Generators, node)
		case "null_literal":
			add(risks.NullReferences, node)
		case "is_pattern_expression", "is_expression", "as_expression", "cast_expression":
			add(risks.DynamicTyping, node)
		case "identifier":
			if text(node) == "dynamic" {
				add(risks.DynamicTyping, node)
			}
		case "predefined_type":
			if text(node) == "decimal" {
				add(risks.NumberSemantics, node)
			}
		case "lambda_expression", "anonymous_method_expression":
			add(risks.Callbacks, node)
		case "throw_statement", "throw_expression", "try_statement", "catch_clause":
			add(risks.Exceptions, node)
		case "base_list":
			add(risks.ClassInheritance, node)
		case "binary_expression":
			op := ""
			if o := syntax.Field(node, "operator"); o != nil {
				op = text(o)
			}
			switch op {
			case "/", "%":
				add(risks.DivisionSemantics, node)
			case "<<", ">>", ">>>", "*":
				add(risks.IntegerSemantics, node)
			}
		case "object_creation_expression":
			ty := ""
			if t := syntax.Field(node, "type"); t != nil {
				ty = text(t)
			}
			switch {
			case isRegexType(ty):
				pattern := nthNamed(nthNamed(syntax.Field(node, "arguments"), 0), 0)
				if r, ok := patternRisk(pattern, b); ok {
					add(r, node)
				}
			case isUnorderedCollectionType(ty):
				add(risks.UnorderedIteration, node)
			}
		case "implicit_object_creation_expression":
			// Target-typed `HashSet<string> seen = new();` or field `Dictionary<string, int> counts = new();` (#1562).
			for p := node.Parent(); p != nil; p = p.Parent() {
				if p.Kind() == "variable_declaration" {
					if t := syntax.Field(p, "type"); t != nil {
						ty := text(t)
						if isUnorderedCollectionType(ty) {
							add(risks.UnorderedIteration, node)
						} else if isRegexType(ty) {
							pattern := nthNamed(nthNamed(syntax.Field(node, "arguments"), 0), 0)
							if r, ok := patternRisk(pattern, b); ok {
								add(r, node)
							}
						}
					}
					break
				}
			}
		case "invocation_expression":
			if regexCall(node, b) {
				pattern := nthNamed(nthNamed(syntax.Field(node, "arguments"), 1), 0)
				if r, ok := patternRisk(pattern, b); ok {
					add(r, node)
				}
				return true
			}
			callee := ""
			if f := syntax.Field(node, "function"); f != nil {
				callee = text(f)
			}
			method := callee[strings.LastIndex(callee, ".")+1:]
			switch method {
			case "Substring", "IndexOf", "LastIndexOf", "Remove", "Insert", "PadLeft", "PadRight":
				add(risks.StringOffsets, node)
			case "GetType", "GetMethod", "GetProperty", "Invoke", "CreateInstance":
				add(risks.Reflection, node)
			case "GetHashCode":
				add(risks.IntegerSemantics, node)
			}
		case "for_statement", "foreach_statement", "while_statement", "do_statement":
			facts.Loops++
		}
		return true
	})
	scanEffects(source, facts)
	return facts
}

// UsingDirectives are the file's `using` directives as written (`using static`, aliases and
// `global using` too).
func UsingDirectives(source []byte) []string {
	tree, err := syntax.Parse(syntax.CSharp, source)
	if err != nil {
		return nil
	}
	defer tree.Close()
	var out []string
	syntax.Walk(tree.Root(), func(n *sitter.Node) bool {
		if n.Kind() == "using_directive" {
			out = append(out, strings.TrimSpace(syntax.Text(n, source)))
		}
		return true
	})
	return out
}

// namespaceDir is the folder a namespace names, relative to a project: `Acme.Textkit.Text` in
// the project `Acme.Textkit` is its `Text/` folder. Matches whole segments so `Acme` does not
// claim `AcmeTools` (#1982).
func namespaceDir(namespace, project string) (string, bool) {
	if namespace == project {
		return "", true
	}
	if r, ok := strings.CutPrefix(namespace, project+"."); ok {
		return strings.ReplaceAll(r, ".", "/"), true
	}
	return "", false
}

// Resolve: `System.*` and most of `Microsoft.*` are the platform; a namespace whose folder holds
// files of a project is that file (the first by path); the name of a project of the workspace is
// the platform too; anything else is a NuGet package named by its first two segments.
func (Plugin) Resolve(from, spec string, ix *lang.Index) lang.Resolution {
	first, _, _ := strings.Cut(spec, ".")
	if first == "System" || (first == "Microsoft" &&
		!strings.HasPrefix(spec, "Microsoft.Extensions") &&
		!strings.HasPrefix(spec, "Microsoft.AspNetCore") &&
		!strings.HasPrefix(spec, "Microsoft.EntityFrameworkCore")) {
		return lang.Resolution{Kind: lang.ToPlatform}
	}
	paths := make([]string, 0, len(ix.Files))
	for p := range ix.Files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range ix.Workspace.Packages {
		if relDir, ok := namespaceDir(spec, p.Name); ok {
			target := lang.Join(p.Dir, relDir)
			for _, f := range paths {
				folder := ""
				if i := strings.LastIndex(f, "/"); i >= 0 {
					folder = f[:i]
				}
				if relDir == "" {
					if folder == target {
						return lang.Resolution{Kind: lang.ToFile, File: ix.Files[f]}
					}
				} else if (p.Dir == "" || strings.HasPrefix(folder, p.Dir+"/")) && (folder == target || strings.HasSuffix(folder, "/"+relDir)) {
					return lang.Resolution{Kind: lang.ToFile, File: ix.Files[f]}
				}
			}
		}
		fullDir := strings.ReplaceAll(spec, ".", "/")
		for _, f := range paths {
			folder := ""
			if i := strings.LastIndex(f, "/"); i >= 0 {
				folder = f[:i]
			}
			if (p.Dir == "" || folder == p.Dir || strings.HasPrefix(folder, p.Dir+"/")) && (folder == fullDir || strings.HasSuffix(folder, "/"+fullDir)) {
				return lang.Resolution{Kind: lang.ToFile, File: ix.Files[f]}
			}
		}
	}
	for _, p := range ix.Workspace.Packages {
		if spec == p.Name {
			return lang.Resolution{Kind: lang.ToPlatform}
		}
	}
	parts := strings.Split(spec, ".")
	if len(parts) > 2 {
		parts = parts[:2]
	}
	return lang.Resolution{Kind: lang.ToExternal, Name: strings.Join(parts, ".")}
}

// Lookup is the Go counterpart of a NuGet package, by package id or namespace.
func (Plugin) Lookup(dep string) (modules.Match, bool) { return modules.Find("csharp", dep) }

// Exports reads one unit (a folder from `analyze`, or a source file, relative to root) and sorts
// what it offers into what can cross the bridge and what stays in the original.
func (Plugin) Exports(root, unit string) (*core.UnitExports, error) {
	ws, err := Discover(root)
	if err != nil {
		return nil, err
	}
	files := lang.UnitFiles(ws, unit)
	if len(files) == 0 {
		rel := strings.TrimPrefix(unit, "./")
		if st, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err == nil && !st.IsDir() && strings.HasSuffix(rel, ".cs") {
			files = []string{rel}
		}
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no unit or source file `%s`", unit)
	}
	shapes := ProjectShapes(root, ws)
	plan := lang.NewPlanner(files)
	for _, f := range files {
		data, err := lang.ReadSource(filepath.Join(root, filepath.FromSlash(f)))
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", f, err)
		}
		fns, _ := Read(f, data, shapes)
		plan.AddFile(fns, nil, nil, false)
	}
	return plan.Finish(true, nil), nil
}
