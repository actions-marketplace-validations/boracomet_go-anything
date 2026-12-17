// Package powershell is the PowerShell source-language plugin: script modules (`.psm1`) and
// scripts (`.ps1`), their `Import-Module`, `using module` and dot-sourced imports, risks, and the
// functions a module exports with their `param()` types mapped into the type dialect. It is the
// counterpart of rust-anything's `lang/powershell.rs` and the PowerShell parts of
// `lang/effects.rs`.
package powershell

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

// Plugin is PowerShell as a source language. It implements core.Plugin and lang.Analyzer.
type Plugin struct{}

var _ lang.Analyzer = Plugin{}

func (Plugin) Lang() core.Lang                { return core.LangPowerShell }
func (Plugin) Name() string                   { return "PowerShell" }
func (Plugin) Registry() string               { return "the PowerShell Gallery" }
func (Plugin) Extensions() []string           { return []string{"ps1", "psm1"} }
func (Plugin) NeedsHost([]lang.Platform) bool { return false }

// UnitBridge: a PowerShell unit reaches Go through the C shared library, called by P/Invoke.
func (Plugin) UnitBridge(bool) core.BridgeKind { return core.BridgeCShared }

// skipDirs are folders discovery never enters.
var skipDirs = []string{"node_modules", "target", "bin", "obj", "out", "Output"}

func (Plugin) SkipsDir(_, dir string) bool {
	name := dir[strings.LastIndex(dir, "/")+1:]
	for _, s := range skipDirs {
		if s == name {
			return true
		}
	}
	return false
}

// CommentPrefixes start a line that is a comment, for counting lines of code.
var CommentPrefixes = []string{"#", "<#"}

// Detect scores a repository by its `.ps1` and `.psm1` files: rust-anything picks PowerShell by
// its most common source files, as it has no project file of its own.
func (Plugin) Detect(root string) int {
	files, err := walk.Files(root, nil)
	if err != nil {
		return 0
	}
	n := 0
	for _, f := range files {
		l := strings.ToLower(f)
		if strings.HasSuffix(l, ".ps1") || strings.HasSuffix(l, ".psm1") || lang.Shebang(root, f) == core.LangPowerShell {
			n++
		}
	}
	return n
}

var requiredEntry = regexp.MustCompile(`(?i)ModuleName\s*=\s*['"]([^'"]+)['"]|['"]([^'"]+)['"]`)

// requiredModules are the module names a `.psd1` manifest lists under `RequiredModules`, as plain
// names or `@{ ModuleName = 'x'; ... }` entries.
func requiredModules(text string) []string {
	start := strings.Index(strings.ToLower(text), "requiredmodules")
	if start < 0 {
		return nil
	}
	rest := text[start:]
	open := strings.IndexAny(rest, `('"@`)
	if open < 0 {
		return nil
	}
	depth, end := 0, len(rest)
scan:
	for i, c := range rest[open:] {
		switch c {
		case '(', '{':
			depth++
		case ')', '}':
			depth--
		case '\n':
			if depth <= 0 {
				end = open + i
				break scan
			}
		}
		if depth < 0 {
			end = open + i
			break
		}
	}
	var lines []string
	for _, l := range strings.Split(rest[open:end], "\n") {
		l, _, _ = strings.Cut(l, "#")
		lines = append(lines, l)
	}
	body := strings.Join(lines, "\n")
	var names []string
	for _, m := range requiredEntry.FindAllStringSubmatchIndex(body, -1) {
		switch {
		case m[2] >= 0:
			names = append(names, body[m[2]:m[3]])
		case m[4] >= 0 && !strings.HasSuffix(strings.TrimRight(body[:m[0]], " \t\r\n"), "="):
			names = append(names, body[m[4]:m[5]])
		}
	}
	// Consecutive duplicates go, as Rust's dedup.
	var out []string
	for i, n := range names {
		if i == 0 || names[i-1] != n {
			out = append(out, n)
		}
	}
	return out
}

func isTest(rel, name string) bool {
	lower := strings.ToLower(name)
	if strings.HasSuffix(lower, ".tests.ps1") || strings.HasSuffix(lower, ".test.ps1") {
		return true
	}
	for _, p := range strings.Split(rel, "/") {
		if p = strings.ToLower(p); p == "test" || p == "tests" {
			return true
		}
	}
	return false
}

func (Plugin) Discover(root string) (*lang.Workspace, error) { return discover(root) }

func discover(root string) (*lang.Workspace, error) {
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
	for _, rel := range rels {
		name := rel[strings.LastIndex(rel, "/")+1:]
		dir := lang.Dir(rel)
		lower := strings.ToLower(name)
		switch {
		case strings.HasSuffix(lower, ".psd1"):
			data, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
			text := strings.TrimPrefix(string(data), "\ufeff")
			if !strings.Contains(strings.ToLower(text), "moduleversion") {
				continue
			}
			deps := requiredModules(text)
			module := name[:len(name)-len(".psd1")]
			found := false
			for i := range packages {
				if packages[i].Dir == dir {
					packages[i].Deps = append(packages[i].Deps, deps...)
					packages[i].Name = module
					found = true
				}
			}
			if !found {
				packages = append(packages, lang.Package{Name: module, Dir: dir, SrcRoot: dir, Deps: deps})
			}
		case strings.HasSuffix(lower, ".ps1") || strings.HasSuffix(lower, ".psm1") || lang.Shebang(root, rel) == core.LangPowerShell:
			kind := lang.Source
			if isTest(rel, name) {
				kind = lang.Test
			}
			files = append(files, file{rel, kind})
		}
	}
	hasRoot := false
	for _, p := range packages {
		hasRoot = hasRoot || p.Dir == ""
	}
	if !hasRoot {
		packages = append(packages, lang.Package{Name: filepath.Base(root)})
	}
	sort.SliceStable(packages, func(i, j int) bool { return packages[i].Dir < packages[j].Dir })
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

// ---- risks and imports --------------------------------------------------------------------

// commandName is the command a `command` node runs, lower-cased (`import-module`), or "" for
// `& $x` and `. path`.
func commandName(node *sitter.Node, s []byte) string {
	name := syntax.Field(node, "command_name")
	if name == nil || name.Kind() != "command_name" {
		return ""
	}
	return strings.ToLower(syntax.Text(name, s))
}

// commandWords are the arguments of a command that are not `-Parameter` names, in order.
func commandWords(node *sitter.Node, s []byte) []string {
	elements := syntax.Field(node, "command_elements")
	if elements == nil {
		return nil
	}
	var words []string
	named := false
	for _, child := range syntax.NamedChildren(elements) {
		switch child.Kind() {
		case "command_parameter":
			named = strings.EqualFold(syntax.Text(child, s), "-Name")
		case "generic_token", "string_literal", "array_literal_expression":
			// `Import-Module -RequiredVersion 5.0.0 -Name Pester`: the module is what -Name gives.
			if named {
				words = words[:0]
			}
			words = append(words, strings.Trim(strings.TrimSpace(syntax.Text(child, s)), `'"`))
			if named {
				return words
			}
		}
	}
	return words
}

// LocalPath is a path as written after `.` or `Import-Module`, relative to the file:
// `$PSScriptRoot/x.ps1` and `.\x.ps1` become `./x.ps1`. ok is false for a module name, an
// absolute path, or a path built at run time.
func LocalPath(spec string) (string, bool) {
	spec = strings.ReplaceAll(strings.Trim(strings.TrimSpace(spec), `'"`), `\`, "/")
	rest, found := "", false
	for _, p := range []string{"$PSScriptRoot/", "${PSScriptRoot}/", "./"} {
		if len(spec) >= len(p) && strings.EqualFold(spec[:len(p)], p) {
			rest, found = spec[len(p):], true
			break
		}
	}
	if !found {
		if !strings.HasPrefix(spec, "../") {
			return "", false
		}
		rest = spec
	}
	if strings.ContainsAny(rest, "$(") {
		return "", false
	}
	if strings.HasPrefix(rest, "../") {
		return rest, true
	}
	return "./" + rest, true
}

var comparisons = map[string]bool{
	"-eq": true, "-ne": true, "-gt": true, "-ge": true, "-lt": true, "-le": true, "-like": true,
	"-notlike": true, "-match": true, "-notmatch": true, "-contains": true, "-notcontains": true,
	"-in": true, "-notin": true, "-replace": true, "-split": true,
}

// implicitOutput is whether a statement of a function body sends a value to the pipeline
// without `return`, `Write-Output` or an assignment: PowerShell's implicit output.
func implicitOutput(node *sitter.Node, s []byte) bool {
	if node.Kind() != "pipeline" {
		return false
	}
	assigns, silent := false, false
	syntax.Walk(node, func(n *sitter.Node) bool {
		switch n.Kind() {
		case "assignment_expression":
			assigns = true
		case "command":
			name := commandName(n, s)
			if strings.HasPrefix(name, "write-host") || strings.HasPrefix(name, "out-null") ||
				strings.HasPrefix(name, "set-") || strings.HasPrefix(name, "remove-") ||
				strings.HasPrefix(name, "add-") || name == "throw" {
				silent = true
			}
		}
		return true
	})
	return !assigns && !silent && !strings.HasPrefix(strings.TrimLeft(syntax.Text(node, s), " \t\r\n"), "[void]")
}

func (Plugin) Scan(_, text string) *lang.FileFacts { return Scan(text) }

// Scan reads one file's imports, risks and loops.
func Scan(source string) *lang.FileFacts {
	facts := &lang.FileFacts{LOC: syntax.CodeLines(source, CommentPrefixes)}
	b := []byte(source)
	tree, err := syntax.Parse(syntax.PowerShell, b)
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
		case "command":
			invoked := ""
			if c := node.Child(0); c != nil && c.Kind() == "command_invokation_operator" {
				invoked = strings.TrimSpace(syntax.Text(c, b))
			}
			if invoked == "." {
				target := ""
				if n := syntax.Field(node, "command_name"); n != nil {
					target = syntax.Text(n, b)
				}
				if spec, ok := LocalPath(target); ok {
					facts.Imports = append(facts.Imports, lang.Import{Specifier: spec})
				} else {
					add(risks.DynamicCode, node)
				}
				return true
			}
			if invoked == "&" {
				add(risks.Callbacks, node)
				return true
			}
			name := commandName(node, b)
			switch name {
			case "":
			case "import-module", "ipmo", "using":
				words := commandWords(node, b)
				spec, ok := "", false
				if name == "using" {
					if len(words) >= 2 && strings.EqualFold(words[0], "module") {
						spec, ok = words[1], true
					}
				} else if len(words) > 0 {
					spec, ok = words[0], true
				}
				if ok {
					local, isLocal := LocalPath(spec)
					switch {
					case strings.Contains(spec, "$") && !isLocal:
						add(risks.DynamicCode, node)
					case isLocal:
						facts.Imports = append(facts.Imports, lang.Import{Specifier: local})
					default:
						facts.Imports = append(facts.Imports, lang.Import{Specifier: spec})
					}
				}
			case "invoke-expression", "iex", "invoke-command", "start-job", "add-type":
				add(risks.DynamicCode, node)
			case "foreach-object", "%", "where-object", "?":
				facts.Loops++
				add(risks.Callbacks, node)
			case "sort-object", "sort", "group-object", "group":
				add(risks.OrderedCollections, node)
			case "write-output", "echo":
				add(risks.PipelineOutput, node)
			case "get-date", "get-random", "new-guid":
				add(risks.ClockAndRandom, node)
			case "convertto-json", "convertfrom-json":
				add(risks.JSON, node)
			case "write-error":
				add(risks.Exceptions, node)
			case "start-threadjob", "start-process":
				add(risks.Concurrency, node)
			}
		case "comparison_operator":
			op := strings.ToLower(syntax.Text(node, b))
			if comparisons[op] {
				add(risks.CaseInsensitive, node)
			}
			if op == "-match" || op == "-notmatch" || op == "-replace" || op == "-split" {
				pattern := node.NextNamedSibling()
				if pattern == nil {
					break
				}
				literal, found := "", false
				syntax.Walk(pattern, func(n *sitter.Node) bool {
					if !found && n.Kind() == "string_literal" {
						literal, found = syntax.Text(n, b), true
					}
					return !found
				})
				switch {
				case !found:
					add(risks.DynamicRegex, node)
				case risks.RegexNeedsFancy(strings.Trim(literal, `'"`), "") || strings.Contains(literal, "(?<"):
					add(risks.RegexSyntax, node)
				}
			}
		case "switch_statement":
			add(risks.CaseInsensitive, node)
		case "variable":
			v := strings.ToLower(syntax.Text(node, b))
			if v == "$null" {
				add(risks.NullReferences, node)
			} else if strings.HasPrefix(v, "$script:") || strings.HasPrefix(v, "$global:") {
				add(risks.DynamicTyping, node)
			}
		case "hash_literal_expression":
			ordered := false
			if p := node.Parent(); p != nil {
				if pp := p.Parent(); pp != nil && pp.Kind() == "cast_expression" {
					ordered = strings.HasPrefix(strings.ToLower(syntax.Text(pp, b)), "[ordered]")
				}
			}
			if ordered {
				add(risks.OrderedCollections, node)
			} else {
				add(risks.UnorderedIteration, node)
			}
		case "cast_expression":
			add(risks.LooseConversion, node)
		case "multiplicative_expression", "multiplicative_argument_expression":
			if len(syntax.NamedChildren(node)) > 1 && strings.Contains(syntax.Text(node, b), "/") {
				add(risks.LooseConversion, node)
			}
		case "try_statement", "trap_statement":
			add(risks.Exceptions, node)
		case "flow_control_statement":
			if strings.HasPrefix(strings.ToLower(syntax.Text(node, b)), "throw") {
				add(risks.Exceptions, node)
			}
		case "script_block_expression":
			add(risks.Callbacks, node)
		case "class_statement":
			add(risks.ClassInheritance, node)
		case "foreach_statement", "for_statement", "while_statement", "do_statement":
			facts.Loops++
		case "function_statement":
			for _, block := range syntax.NamedChildren(node) {
				if block.Kind() != "script_block" {
					continue
				}
				body := syntax.Field(block, "script_block_body")
				if body == nil {
					break
				}
				for _, c := range syntax.NamedChildren(body) {
					if c.Kind() != "statement_list" {
						continue
					}
					for _, st := range syntax.NamedChildren(c) {
						if implicitOutput(st, b) {
							add(risks.PipelineOutput, node)
							return true
						}
					}
					break
				}
				break
			}
		}
		return true
	})
	scanEffectRisks(source, facts)
	return facts
}

// builtin is a module that ships with PowerShell: nothing to replace an import of it with.
func builtin(module string) bool {
	m := strings.ToLower(module)
	if strings.HasPrefix(m, "microsoft.powershell.") {
		return true
	}
	switch m {
	case "psreadline", "packagemanagement", "powershellget", "threadjob", "cimcmdlets":
		return true
	}
	return false
}

func (Plugin) Resolve(from, spec string, ix *lang.Index) lang.Resolution {
	if strings.HasPrefix(spec, "./") || strings.HasPrefix(spec, "../") {
		joined := lang.Join(lang.Dir(from), strings.TrimPrefix(spec, "./"))
		path, ok := lang.Normalize(joined)
		if !ok {
			return lang.Resolution{Kind: lang.Unresolved}
		}
		last := path[strings.LastIndex(path, "/")+1:]
		for _, c := range []string{path, path + ".psm1", path + ".ps1", path + "/" + last + ".psm1"} {
			if i, ok := ix.Files[c]; ok {
				return lang.Resolution{Kind: lang.ToFile, File: i}
			}
		}
		if manifest, ok := strings.CutSuffix(path, ".psd1"); ok {
			module := manifest[strings.LastIndex(manifest, "/")+1:]
			if i, ok := ix.Files[manifest+".psm1"]; ok {
				return lang.Resolution{Kind: lang.ToFile, File: i}
			}
			if i, ok := ix.Files[lang.Join(lang.Dir(manifest), module+".psm1")]; ok {
				return lang.Resolution{Kind: lang.ToFile, File: i}
			}
		}
		return lang.Resolution{Kind: lang.Unresolved}
	}
	if builtin(spec) {
		return lang.Resolution{Kind: lang.ToPlatform}
	}
	return lang.Resolution{Kind: lang.ToExternal, Name: spec}
}

// Lookup: Go counterparts of common PowerShell Gallery modules.
func (Plugin) Lookup(dep string) (modules.Match, bool) { return modules.Find("powershell", dep) }

// Exports reads one unit (a unit id from `analyze`, or a source file, relative to root) and
// sorts what it offers into what can cross the bridge and what stays in the original.
func (Plugin) Exports(root, unit string) (*core.UnitExports, error) {
	ws, err := discover(root)
	if err != nil {
		return nil, err
	}
	files := lang.UnitFiles(ws, unit)
	if len(files) == 0 {
		rel := strings.TrimPrefix(unit, "./")
		lower := strings.ToLower(rel)
		if st, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err == nil && !st.IsDir() &&
			(strings.HasSuffix(lower, ".ps1") || strings.HasSuffix(lower, ".psm1")) {
			files = []string{rel}
		}
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no unit or source file `%s`", unit)
	}
	plan := lang.NewPlanner(files)
	for _, f := range files {
		data, err := lang.ReadSource(filepath.Join(root, filepath.FromSlash(f)))
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", f, err)
		}
		fns, _ := Read(f, data)
		plan.AddFile(filterManifest(root, f, fns), nil, nil, false)
	}
	return plan.Finish(true, nil), nil
}
