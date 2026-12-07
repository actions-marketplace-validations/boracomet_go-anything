package analyze

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/laravel"
	"github.com/boracomet/go-anything/internal/modules"
	"github.com/boracomet/go-anything/internal/spring"
	"github.com/boracomet/go-anything/internal/walk"
)

// WholeApp is what a whole-app port needs on top of the unit plan (`analyze --whole-app`): the
// app's entry points and shape, every external dependency (imported or declared) with its Go
// fit, the port order as pieces (units that import each other move together), and the
// decisions to put to the user in the grilling round. It is the counterpart of rust-anything's
// `whole_app.rs`.
type WholeApp struct {
	// Shape is `cli`, `server` or `library`: what the front door has to be.
	Shape       string       `json:"shape"`
	EntryPoints []EntryPoint `json:"entry_points"`
	// Dependencies are every external dependency, imported by a unit or only declared in a
	// manifest.
	Dependencies []Dependency `json:"dependencies"`
	// Pieces are the port order: one piece per unit, or one for units that import each other.
	Pieces []Piece `json:"pieces"`
	// Decisions are questions for the user, numbered, each with a recommended answer.
	Decisions []Decision `json:"decisions"`
	// Framework is the web framework the app is built on, when one has a Go target of its own
	// (a Laravel app goes to Laravel Go, a Spring Boot app to the standard library's net/http);
	// nil otherwise.
	Framework *Framework `json:"framework,omitempty"`
}

// Framework is a framework app and where each of its parts goes in the framework's Go target.
type Framework struct {
	// Name is `laravel` or `spring`.
	Name    string `json:"name"`
	Version string `json:"version"`
	// Target is the Go framework the port goes to (`Laravel Go v0.2.0 (beta)`, the Go standard
	// library), Module its module path (`net/http` for the standard library).
	Target   string   `json:"target"`
	Module   string   `json:"module"`
	Evidence []string `json:"evidence"`
	// Parts are the app's parts, the ones the target has no counterpart for first.
	Parts []laravel.Part `json:"parts"`
}

// EntryPoint is a way into the app.
type EntryPoint struct {
	// Kind is `cli`, `server` or `library`.
	Kind string  `json:"kind"`
	Path string  `json:"path"`
	Name *string `json:"name,omitempty"`
	// Evidence is what gave it away: a manifest field, or the code at `path:line`.
	Evidence string `json:"evidence"`
}

// Dependency is one library of the original with its Go counterpart.
type Dependency struct {
	// Name is the manifest's spelling when the library is declared, else the one the code imports.
	Name string `json:"name"`
	// Names are every spelling of the library, sorted: the names the code imports and the
	// manifest declares that the module table resolves to the same row (`yaml`, `pyyaml`).
	Names []string `json:"names"`
	// Declared is set when a manifest (package.json, pyproject.toml, requirements.txt) lists
	// it under any of Names.
	Declared bool `json:"declared"`
	// UsedBy counts the units that import it.
	UsedBy int `json:"used_by"`
	// Go is the standard library package or module that replaces it, nil when none is known.
	Go *string `json:"go"`
	// Fit is `good`, `partial`, `none`, or `unknown` when no table knows it.
	Fit  string `json:"fit"`
	Note string `json:"note"`
	// tooling is test, build or lint tooling: with no unit importing it, the port asks nothing
	// about it.
	tooling bool
}

// Piece is a step of the port order.
type Piece struct {
	Wave  int      `json:"wave"`
	Units []string `json:"units"`
	LOC   int      `json:"loc"`
	// Tangled is set when the units import each other: port them together.
	Tangled bool `json:"tangled"`
}

// Decision is a question for the user with the answer the tool recommends.
type Decision struct {
	ID             string `json:"id"`
	Topic          string `json:"topic"`
	Question       string `json:"question"`
	Recommendation string `json:"recommendation"`
}

const serverPattern = `WebApplication\.Create(?:Slim)?Builder|\bHttpListener\(|\.UseKestrel\(|\$_SERVER\[\s*['"]REQUEST_(?:METHOD|URI)|\$_(?:GET|POST)\[|\.listen\(|createServer\(|ListenAndServe|HTTPServer\(|HttpServer\.create|uvicorn\.run|\bapp\.run\(|SpringApplication\.run|TCPServer\.new|WEBrick::HTTPServer|Sinatra::Base|FastAPI\(|Flask\(|\bexpress\(\)|\blisten\(\s*\w+\s*,\s*\w+\s*\)|\bserve\(\s*listener`

var serverRe = regexp.MustCompile(serverPattern)

// mainPatterns find the line that makes a file a program, per language (rust-anything's
// `main_pattern`; Rust, a source language here, takes the place of the reference's Go).
var mainPatterns = map[core.Lang]*regexp.Regexp{
	core.LangTS:         regexp.MustCompile(`(?m)^#!.*\bnode\b`),
	core.LangPython:     regexp.MustCompile(`(?m)if\s+__name__\s*==\s*['"]__main__['"]`),
	core.LangRust:       regexp.MustCompile(`(?m)^\s*(?:pub\s+)?fn\s+main\s*\(\s*\)`),
	core.LangC:          regexp.MustCompile(`(?m)\bint\s+main\s*\(`),
	core.LangRuby:       regexp.MustCompile(`(?m)^#!.*\bruby\b|\bARGV\b|__FILE__\s*==\s*\$0`),
	core.LangJava:       regexp.MustCompile(`(?m)public\s+static\s+void\s+main\s*\(`),
	core.LangKotlin:     regexp.MustCompile(`(?m)\bfun\s+main\s*\(`),
	core.LangPHP:        regexp.MustCompile(`(?m)^#!.*\bphp\b|\$argv\b|PHP_SAPI\s*===?\s*['"]cli['"]`),
	core.LangCSharp:     regexp.MustCompile(`(?m)\bstatic\s+(?:async\s+)?(?:void|int|Task(?:<int>)?)\s+Main\s*\(`),
	core.LangPowerShell: regexp.MustCompile(`(?mi)^#!.*\bpwsh\b|\$args\b|^\s*param\s*\(`),
	core.LangSwift:      regexp.MustCompile(`(?m)^\s*@main\b|\bCommandLine\.arguments\b`),
}

// mainPattern finds the line that makes a file a program in language l (nil when none is known).
func mainPattern(l core.Lang) *regexp.Regexp { return mainPatterns[l] }

func fitLabel(m modules.Match, ok bool) string {
	if !ok {
		return "unknown"
	}
	return string(m.Fit)
}

// readText reads a file under root without its byte-order mark ("" when unreadable).
func readText(root, file string) string {
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file)))
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(string(data), string(rune(0xFEFF)))
}

func strPtr(s string) *string { return &s }

// manifestEntries are the entry points the manifests name: package.json `bin` and the scripts
// of pyproject.toml in every language, and per language composer.json `bin` and a front
// controller (PHP), a gemspec's `executables` (Ruby) and a project's output type (C#).
func manifestEntries(root string, l core.Lang) []EntryPoint {
	var out []EntryPoint
	if pkg, err := jsonv.Parse([]byte(readText(root, "package.json"))); err == nil {
		name := "app"
		if v, ok := pkg.Get("name"); ok && v.Kind() == jsonv.String {
			name = v.Str()
		}
		if bin, ok := pkg.Get("bin"); ok {
			switch bin.Kind() {
			case jsonv.String:
				base := name
				if i := strings.LastIndex(name, "/"); i >= 0 {
					base = name[i+1:]
				}
				out = append(out, EntryPoint{Kind: "cli", Path: strings.TrimPrefix(bin.Str(), "./"), Name: strPtr(base), Evidence: "package.json `bin`"})
			case jsonv.Object:
				for _, m := range bin.Members() {
					out = append(out, EntryPoint{Kind: "cli", Path: strings.TrimPrefix(m.Value.Str(), "./"), Name: strPtr(m.Key), Evidence: "package.json `bin`"})
				}
			}
		}
	}
	out = append(out, pyprojectScripts(readText(root, "pyproject.toml"))...)
	switch l {
	case core.LangPHP:
		out = append(out, composerEntries(root)...)
	case core.LangRuby:
		out = append(out, gemspecEntries(root)...)
	case core.LangCSharp:
		out = append(out, csprojEntries(root)...)
	}
	return out
}

// composerEntries are composer.json's `bin` (one as a string or several as an array) and the
// first front controller found, which `php -S` serves.
func composerEntries(root string) []EntryPoint {
	var out []EntryPoint
	if doc, err := jsonv.Parse([]byte(readText(root, "composer.json"))); err == nil {
		var bins []string
		if bin, ok := doc.Get("bin"); ok {
			switch bin.Kind() {
			case jsonv.String:
				bins = append(bins, bin.Str())
			case jsonv.Array:
				for _, v := range bin.Items() {
					if v.Kind() == jsonv.String {
						bins = append(bins, v.Str())
					}
				}
			}
		}
		for _, bin := range bins {
			out = append(out, EntryPoint{Kind: "cli", Path: strings.TrimPrefix(bin, "./"),
				Name: strPtr(bin[strings.LastIndex(bin, "/")+1:]), Evidence: "composer.json `bin`"})
		}
	}
	for _, front := range []string{"public/index.php", "web/index.php", "index.php"} {
		if info, err := os.Stat(filepath.Join(root, filepath.FromSlash(front))); err == nil && info.Mode().IsRegular() {
			out = append(out, EntryPoint{Kind: "server", Path: front,
				Evidence: fmt.Sprintf("`%s`, a front controller: serve it with `php -S`", front)})
			break
		}
	}
	return out
}

var gemspecExecutables = regexp.MustCompile(`executables\s*=\s*(?:\[([^\]]*)\]|%w[\[(]([^\])]*)[\])])`)

// gemspecEntries are the `executables` of the gemspec at the root, each in `exe/`.
func gemspecEntries(root string) []EntryPoint {
	specs, _ := filepath.Glob(filepath.Join(root, "*.gemspec"))
	if len(specs) == 0 {
		return nil
	}
	sort.Strings(specs)
	m := gemspecExecutables.FindStringSubmatch(readText(root, filepath.Base(specs[0])))
	if m == nil {
		return nil
	}
	list := m[1]
	if list == "" {
		list = m[2]
	}
	var out []EntryPoint
	for _, n := range strings.FieldsFunc(list, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' }) {
		n = strings.Trim(strings.TrimSpace(n), `"'`)
		if n != "" {
			out = append(out, EntryPoint{Kind: "cli", Path: "exe/" + n, Name: strPtr(n), Evidence: "gemspec `executables`"})
		}
	}
	return out
}

var (
	xmlComment = regexp.MustCompile(`(?s)<!--.*?-->`)
	outputExe  = regexp.MustCompile(`(?i)<OutputType>\s*Exe\s*</OutputType>`)
)

// csprojEntries are the projects that build a server (the web SDK) or an executable
// (`<OutputType>Exe</OutputType>`, read without case), outside comments.
func csprojEntries(root string) []EntryPoint {
	projects, _ := walk.Files(root, func(rel string, isDir bool) bool {
		if isDir {
			base := rel[strings.LastIndex(rel, "/")+1:]
			return base != "bin" && base != "obj" && base != "node_modules"
		}
		return strings.HasSuffix(rel, ".csproj")
	})
	var out []EntryPoint
	for _, project := range projects {
		text := xmlComment.ReplaceAllString(readText(root, project), "")
		dir := "."
		if i := strings.LastIndex(project, "/"); i >= 0 {
			dir = project[:i]
		}
		name := strings.TrimSuffix(project[strings.LastIndex(project, "/")+1:], ".csproj")
		if strings.Contains(text, "Microsoft.NET.Sdk.Web") {
			out = append(out, EntryPoint{Kind: "server", Path: dir, Name: strPtr(name), Evidence: fmt.Sprintf("`%s` uses the web SDK", project)})
		} else if outputExe.MatchString(text) {
			out = append(out, EntryPoint{Kind: "cli", Path: dir, Name: strPtr(name), Evidence: fmt.Sprintf("`%s` builds an executable", project)})
		}
	}
	return out
}

var tomlAssign = regexp.MustCompile(`^\s*("[^"]+"|'[^']+'|[A-Za-z0-9_.-]+)\s*=\s*("([^"\\]*)"|'([^']*)')`)

// pyprojectScripts reads `[project.scripts]` and `[tool.poetry.scripts]`: name = "pkg.mod:func".
func pyprojectScripts(text string) []EntryPoint {
	var out []EntryPoint
	in := false
	for _, line := range strings.Split(text, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "[") {
			header := strings.Trim(strings.Trim(t, "[]"), " ")
			in = header == "project.scripts" || header == "tool.poetry.scripts"
			continue
		}
		if !in || t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if m := tomlAssign.FindStringSubmatch(line); m != nil {
			target := m[3]
			if m[4] != "" {
				target = m[4]
			}
			out = append(out, EntryPoint{Kind: "cli", Path: target, Name: strPtr(strings.Trim(m[1], `"'`)), Evidence: "pyproject.toml scripts"})
		}
	}
	return out
}

// codeEntries are the entry points found in the code: a `main`, or a server starting.
func codeEntries(root string, r *Report) []EntryPoint {
	main := mainPattern(r.Language)
	seen := map[string]bool{}
	var files []string
	for _, u := range r.Units {
		for _, f := range u.Files {
			if !seen[f] {
				seen[f] = true
				files = append(files, f)
			}
		}
	}
	sort.Strings(files)
	var out []EntryPoint
	for _, file := range files {
		text := readText(root, file)
		lineOf := func(at int) int { return strings.Count(text[:at], "\n") + 1 }
		if loc := serverRe.FindStringIndex(text); loc != nil {
			out = append(out, EntryPoint{Kind: "server", Path: file,
				Evidence: fmt.Sprintf("`%s` at %s:%d", strings.TrimSpace(text[loc[0]:loc[1]]), file, lineOf(loc[0]))})
		} else if main != nil {
			if loc := main.FindStringIndex(text); loc != nil {
				out = append(out, EntryPoint{Kind: "cli", Path: file,
					Evidence: fmt.Sprintf("`%s` at %s:%d", strings.TrimSpace(text[loc[0]:loc[1]]), file, lineOf(loc[0]))})
			}
		}
	}
	return out
}

// declared are the dependencies the manifests declare (runtime ones, not dev or test), as each
// language's Discover reads them. A package's dependency on another package of the same
// workspace is not an external one.
func declared(ws *lang.Workspace) map[string]bool {
	out := map[string]bool{}
	if ws == nil {
		return out
	}
	for _, p := range ws.Packages {
		for _, d := range p.Deps {
			if d == "" {
				continue
			}
			internal := false
			for _, q := range ws.Packages {
				if q.Dir != p.Dir && q.Name == d {
					internal = true
					break
				}
			}
			if !internal {
				out[d] = true
			}
		}
	}
	return out
}

// wholeApp builds the whole-app plan of a report.
func wholeApp(root string, an lang.Analyzer, ws *lang.Workspace, r *Report) *WholeApp {
	entries := manifestEntries(root, r.Language)
	for _, found := range codeEntries(root, r) {
		covered := false
		for _, e := range entries {
			if e.Kind == found.Kind && (e.Path == found.Path || strings.HasPrefix(found.Path, e.Path+"/")) {
				covered = true
				break
			}
		}
		if !covered {
			entries = append(entries, found)
		}
	}
	shape := "library"
	for _, e := range entries {
		if e.Kind == "server" {
			shape = "server"
			break
		}
	}
	if shape == "library" {
		for _, e := range entries {
			if e.Kind == "cli" {
				shape = "cli"
				break
			}
		}
	}
	if shape == "library" {
		for _, p := range r.Packages {
			dir := p.Dir
			if dir == "" {
				dir = "."
			}
			entries = append(entries, EntryPoint{Kind: "library", Path: dir, Name: strPtr(p.Name),
				Evidence: "no main and no server: the package's public API"})
		}
	}

	decl := declared(ws)
	imported := map[string]bool{}
	for _, u := range r.Units {
		for _, d := range u.ExternalDeps {
			imported[d] = true
		}
	}
	// Two spellings of one library (`yaml`, `PyYAML`) share a table row and are one dependency;
	// tooling and unknown names are keyed by their own name.
	type key struct {
		row  int
		name string
	}
	keyOf := func(name string) key {
		if m, ok := an.Lookup(name); ok && !m.Tooling {
			return key{row: m.Row}
		}
		return key{row: -1, name: name}
	}
	joined := map[key]*Dependency{}
	var order []key
	names := make([]string, 0, len(imported)+len(decl))
	for n := range imported {
		names = append(names, n)
	}
	for n := range decl {
		if !imported[n] {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		m, ok := an.Lookup(name)
		k := keyOf(name)
		dep := joined[k]
		if dep == nil {
			dep = &Dependency{Fit: fitLabel(m, ok), tooling: ok && m.Tooling}
			if ok {
				dep.Go = strPtr(m.Go)
				if m.Go == "" {
					dep.Go = nil
				}
				dep.Note = m.Note
			}
			joined[k] = dep
			order = append(order, k)
		}
		if !contains(dep.Names, name) {
			dep.Names = append(dep.Names, name)
		}
		dep.Declared = dep.Declared || decl[name]
	}
	for _, u := range r.Units {
		seen := map[key]bool{}
		for _, n := range u.ExternalDeps {
			seen[keyOf(n)] = true
		}
		for k := range seen {
			if dep := joined[k]; dep != nil {
				dep.UsedBy++
			}
		}
	}
	deps := []Dependency{}
	for _, k := range order {
		dep := joined[k]
		sort.Strings(dep.Names)
		dep.Name = dep.Names[0]
		for _, n := range dep.Names {
			if decl[n] {
				dep.Name = n
				break
			}
		}
		deps = append(deps, *dep)
	}
	rank := func(fit string) int {
		switch fit {
		case "none":
			return 0
		case "unknown":
			return 1
		case "partial":
			return 2
		}
		return 3
	}
	sort.SliceStable(deps, func(i, j int) bool {
		a, b := deps[i], deps[j]
		if rank(a.Fit) != rank(b.Fit) {
			return rank(a.Fit) < rank(b.Fit)
		}
		if a.UsedBy != b.UsedBy {
			return a.UsedBy > b.UsedBy
		}
		return a.Name < b.Name
	})

	// Pieces: one per unit that moves, or one for units that import each other.
	var movable []*UnitReport
	for i := range r.Units {
		if r.Units[i].Status != Keep {
			movable = append(movable, &r.Units[i])
		}
	}
	index := map[string]int{}
	for i, u := range movable {
		index[u.ID] = i
	}
	edges := make([][]int, len(movable))
	for i, u := range movable {
		for _, d := range u.InternalDeps {
			if j, ok := index[d]; ok {
				edges[i] = append(edges[i], j)
			}
		}
	}
	_, members := Waves(edges)
	seenGroups := map[string]bool{}
	pieces := []Piece{}
	for i, u := range movable {
		group := append([]int(nil), members[i]...)
		if len(group) == 0 {
			group = []int{i}
		}
		sort.Ints(group)
		sig := fmt.Sprint(group)
		if seenGroups[sig] {
			continue
		}
		seenGroups[sig] = true
		p := Piece{Wave: u.Wave, Tangled: len(group) > 1}
		for _, j := range group {
			p.Units = append(p.Units, movable[j].ID)
			p.LOC += movable[j].LOC
		}
		pieces = append(pieces, p)
	}
	sort.SliceStable(pieces, func(i, j int) bool {
		if pieces[i].Wave != pieces[j].Wave {
			return pieces[i].Wave < pieces[j].Wave
		}
		return strings.Join(pieces[i].Units, "\x00") < strings.Join(pieces[j].Units, "\x00")
	})

	app := &WholeApp{Shape: shape, EntryPoints: entries, Dependencies: deps, Pieces: pieces}
	if l := laravel.Detect(root); l != nil {
		app.Framework = &Framework{Name: "laravel", Version: l.Version, Target: laravel.GoRelease, Module: laravel.GoModule, Evidence: l.Evidence, Parts: laravel.Parts(root, l)}
		if isFileAt(root, "artisan") && !hasEntry(app.EntryPoints, "artisan") {
			app.EntryPoints = append(app.EntryPoints, EntryPoint{Kind: "cli", Path: "artisan", Name: strPtr("artisan"),
				Evidence: "Laravel's console: `php artisan serve` serves routes/*.php, and its commands become laravel.Command"})
		}
		for i := range app.Dependencies {
			if contains(app.Dependencies[i].Names, "laravel/framework") {
				d := &app.Dependencies[i]
				d.Go, d.Fit = strPtr(laravel.GoModule), "partial"
				d.Note = "the official Laravel Go framework (" + laravel.GoRelease + "): part by part in the Framework table"
			}
		}
	}
	if sp := spring.Detect(root); sp != nil && app.Framework == nil {
		app.Framework = &Framework{Name: "spring", Version: sp.Version, Target: spring.GoTarget, Module: spring.GoModule, Evidence: sp.Evidence, Parts: spring.Parts(root, sp)}
		for i := range app.Dependencies {
			d := &app.Dependencies[i]
			for _, n := range d.Names {
				if strings.HasPrefix(n, "org.springframework") {
					d.Go, d.Fit = strPtr(spring.GoModule), "partial"
					d.Note = "Spring Boot goes to the Go standard library (net/http, encoding/json, database/sql): part by part in the Framework table"
					break
				}
				if spring.Covers(n) && d.Fit == "unknown" {
					// Jakarta EE, Jackson, Hibernate: the Framework table's parts say where they go.
					d.Fit = "partial"
					d.Note = "part of the Spring stack: see the Framework table"
					break
				}
			}
		}
	}
	app.Decisions = decisions(root, an, r, app)
	return app
}

// coveredByFramework says the app's framework table already says where a dependency goes.
func coveredByFramework(app *WholeApp, dep string) bool {
	if app.Framework == nil {
		return false
	}
	switch app.Framework.Name {
	case "laravel":
		return laravel.Covers(dep)
	case "spring":
		return spring.Covers(dep)
	}
	return false
}

// decisions are the questions the grilling round puts to the user, each with a recommended
// answer. The reference's are about a Rust port; these are the ones a Go port has.
func decisions(root string, an lang.Analyzer, r *Report, app *WholeApp) []Decision {
	var out []Decision
	ask := func(topic, question, recommendation string) {
		out = append(out, Decision{ID: fmt.Sprintf("D%d", len(out)+1), Topic: topic, Question: question, Recommendation: recommendation})
	}
	var entries []string
	for _, e := range app.EntryPoints {
		if e.Name != nil {
			entries = append(entries, fmt.Sprintf("%s (%s)", *e.Name, e.Path))
		} else {
			entries = append(entries, e.Path)
		}
	}
	var rec string
	switch {
	case app.Framework != nil && app.Framework.Name == "laravel":
		rec = "Yes: record the PHP app (`app record --http -- php artisan serve --port {port}`), then a Laravel Go front door (`app front-door --laravel-go`) answers the routes ported to Laravel Go and proxies every other request to the PHP app"
	case app.Framework != nil && app.Framework.Name == "spring":
		rec = "Yes: build the jar and record it (`app record --http -- java -jar target/<app>.jar --server.port={port}`), then a net/http front door (`app front-door --spring`) answers the routes ported to Go and proxies every other request to the jar"
	case app.Shape == "server":
		rec = "Yes: a `net/http` front door (`app front-door`) takes the server over first"
	case app.Shape == "cli":
		rec = "Yes: a cobra front door (`app front-door`) takes every command over first"
	default:
		rec = "Yes: the Go package's exported API becomes the library's front door"
	}
	ask("shape", fmt.Sprintf("The app is a %s, entered through %s. Port every entry point, in that shape?",
		app.Shape, strings.Join(entries, ", ")), rec)

	if f := app.Framework; f != nil && f.Name == "laravel" {
		var missing []string
		for _, p := range f.Parts {
			if p.Fit == "none" {
				missing = append(missing, p.Part)
			}
		}
		gap := "Every part found has a Laravel Go counterpart"
		if len(missing) > 0 {
			gap = "Laravel Go has no counterpart yet for: " + strings.Join(missing, ", ")
		}
		ask("framework",
			fmt.Sprintf("This is a Laravel %s app. Port it to the official Laravel Go framework (%s, %s), route by route, with the PHP app answering what is not ported? %s.", f.Version, f.Module, f.Target, gap),
			"Yes: port the routes to handlers in a Laravel Go app (routes/web.go, routes/api.go) one at a time, check each against the recorded PHP app with `app replay --build`, and keep what Laravel Go lacks in PHP behind the front door until it is rewritten")
		for _, p := range f.Parts {
			if p.Fit != "none" {
				continue
			}
			ask("laravel "+p.Part,
				fmt.Sprintf("%s (%s): %s. Rewrite it for Laravel Go, or keep it in PHP behind the front door?", p.Part, p.Found, strings.TrimRight(p.Note, ".")),
				"Keep it in PHP behind the front door while the routes move; rewrite it once nothing else falls back, proved by its recorded cases")
		}
	}
	if f := app.Framework; f != nil && f.Name == "spring" {
		var missing []string
		for _, p := range f.Parts {
			if p.Fit == "none" {
				missing = append(missing, p.Part)
			}
		}
		gap := "Every part found has a Go counterpart in the standard library or a well-known package"
		if len(missing) > 0 {
			gap = "Go has no counterpart for: " + strings.Join(missing, ", ")
		}
		version := f.Version
		if version != "" {
			version = " " + version
		}
		ask("framework",
			fmt.Sprintf("This is a Spring Boot%s app. Port it to idiomatic Go (%s), route by route, with the jar answering what is not ported? %s.", version, f.Target, gap),
			"Yes: port the routes to handlers on the front door's http.ServeMux (go/app/routes) one at a time, check each against the recorded jar with `app replay --build`, and keep what Go lacks in Java behind the front door until it is rewritten")
		for _, p := range f.Parts {
			if p.Fit != "none" {
				continue
			}
			ask("spring "+p.Part,
				fmt.Sprintf("%s (%s): %s. Rewrite it in Go, or keep it in Java behind the front door?", p.Part, p.Found, strings.TrimRight(p.Note, ".")),
				"Keep it in Java behind the front door while the routes move; rewrite it once nothing else falls back, proved by its recorded cases")
		}
	}
	if an.Lang() == core.LangTS && hasElectron(root) {
		ask("desktop shell",
			"This is an Electron app. Its main process is Node code that can move to Go; its windows are web pages. Port the main-process logic and keep the web UI?",
			"Yes: port the main process piece by piece and keep the renderer as it is. Whether the shell later moves to Wails (the same web UI on a Go backend) is a separate choice, made once the logic is Go")
	}
	for _, u := range r.Units {
		if u.Status != Keep {
			continue
		}
		why := "no Go equivalent"
		if len(u.Notes) > 0 {
			why = strings.TrimRight(u.Notes[0], ".")
		}
		ask("keep "+u.ID,
			fmt.Sprintf("%s stays in the source language (%s). What replaces it in the Go app, or does it stay outside?", u.ID, why),
			"Keep it outside the Go app, behind the front door, and decide its replacement once the rest is Go")
	}
	for _, u := range r.Units {
		if u.Status != Blocked {
			continue
		}
		if app.Framework != nil && app.Framework.Name == "laravel" && len(u.Notes) > 0 && strings.Contains(u.Notes[0], "`laravel/framework`") {
			// Laravel itself has a Go target: the framework decision covers it.
			continue
		}
		if app.Framework != nil && app.Framework.Name == "spring" && len(u.Notes) > 0 && strings.Contains(u.Notes[0], "`org.springframework`") {
			// Spring itself has a Go target: the framework decision covers it.
			continue
		}
		why := "see its risks"
		if len(u.Notes) > 0 {
			why = strings.TrimRight(u.Notes[0], ".")
		}
		ask("blocked "+u.ID,
			fmt.Sprintf("%s is blocked: %s. Rework that part in Go, or keep the unit outside?", u.ID, why),
			"Research the blocker first; then port it with the piece that uses it")
	}
	for _, dep := range app.Dependencies {
		if dep.tooling && dep.UsedBy == 0 {
			continue
		}
		if coveredByFramework(app, dep.Name) {
			// The framework table says where the framework's own packages go.
			continue
		}
		users := "declared, no unit imports it"
		switch {
		case dep.UsedBy == 1:
			users = "used by 1 unit"
		case dep.UsedBy > 1:
			users = fmt.Sprintf("used by %d units", dep.UsedBy)
		}
		note := strings.TrimRight(dep.Note, ".")
		suffix := ""
		if note != "" {
			suffix = "; " + note
		}
		goName := "it"
		if dep.Go != nil {
			goName = *dep.Go
		}
		switch dep.Fit {
		case "none":
			ask("dependency "+dep.Name,
				fmt.Sprintf("No known Go package does what %s does (%s%s). Write what the app uses, or keep the unit in the original?", dep.Name, users, suffix),
				"Write only the part the app uses, proved by its recorded cases; if that part is large, keep the unit in the original behind the bridge")
		case "unknown":
			ask("dependency "+dep.Name,
				fmt.Sprintf("Which Go package replaces %s (%s)?", dep.Name, users),
				fmt.Sprintf("Research it against primary sources into go/research/%s.md before porting what uses it",
					strings.NewReplacer("/", "-", ":", "-").Replace(dep.Name)))
		case "partial":
			q := "?"
			if dep.Go != nil {
				q = *dep.Go
			}
			ask("dependency "+dep.Name,
				fmt.Sprintf("%s maps to %s only in part (%s%s). Use it?", dep.Name, q, users, suffix),
				fmt.Sprintf("Use %s, and record cases for the behavior it does not cover", goName))
		}
	}
	for _, p := range app.Pieces {
		if !p.Tangled {
			continue
		}
		ask("tangled units",
			fmt.Sprintf("%s import each other (%d lines). Port them as one piece?", strings.Join(p.Units, ", "), p.LOC),
			fmt.Sprintf("Yes: one piece in wave %d, no glue between its parts", p.Wave))
	}
	out = append(out, goDecisions(r, len(out))...)
	return out
}

func isFileAt(root, rel string) bool {
	info, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel)))
	return err == nil && info.Mode().IsRegular()
}

func hasEntry(entries []EntryPoint, path string) bool {
	for _, e := range entries {
		if e.Path == path {
			return true
		}
	}
	return false
}

// hasElectron reports whether package.json depends on electron.
func hasElectron(root string) bool {
	var pkg struct {
		Dependencies    map[string]json.RawMessage `json:"dependencies"`
		DevDependencies map[string]json.RawMessage `json:"devDependencies"`
	}
	if json.Unmarshal([]byte(readText(root, "package.json")), &pkg) != nil {
		return false
	}
	_, a := pkg.Dependencies["electron"]
	_, b := pkg.DevDependencies["electron"]
	return a || b
}

// goDecisions are the decisions a Go port has that the original's language does not force on a
// Rust one, asked only when the plan shows the construct: where rust-anything's grilling round
// asks about an async runtime, error crates and `unsafe`, a Go port decides goroutines and
// contexts, error values and the ordered map.
func goDecisions(r *Report, n int) []Decision {
	hit := func(risks ...string) []string {
		var ids []string
		for _, u := range r.Units {
			if u.Status == Keep {
				continue
			}
			for _, rr := range u.Risks {
				for _, want := range risks {
					if rr.Risk.Name() == want {
						ids = append(ids, u.ID)
					}
				}
			}
		}
		return uniqueSorted(ids)
	}
	var out []Decision
	ask := func(topic, question, recommendation string) {
		out = append(out, Decision{ID: fmt.Sprintf("D%d", n+len(out)+1), Topic: topic, Question: question, Recommendation: recommendation})
	}
	if ids := hit("async", "concurrency"); len(ids) > 0 {
		ask("concurrency",
			fmt.Sprintf("Code in %s uses async/await, promises or threads. A Go port has goroutines and `context.Context`, and the bridge call is synchronous. Where does the port run things concurrently?", unitList(ids)),
			"Port the synchronous core as plain blocking functions and keep the async shell in the original; add goroutines and a `context.Context` only where the original really runs work concurrently or cancels it, and record those paths")
	}
	if ids := hit("exceptions"); len(ids) > 0 {
		ask("errors",
			fmt.Sprintf("Code in %s throws or raises. A Go port returns `(T, error)` and `diff` compares the error's class. How are the original's exception classes carried?", unitList(ids)),
			"One error type per original class, its text `Class: message` as the bridge expects, causes wrapped with `fmt.Errorf(\"...: %w\", err)` and tested with `errors.As`; never drop an `err` (`gate` refuses it)")
	}
	if ids := hit("ordered-collections", "unordered-iteration"); len(ids) > 0 {
		ask("ordered map",
			fmt.Sprintf("Code in %s relies on insertion order or on the order of a hash iteration. Go's `map` iterates in random order on purpose. What carries the order?", unitList(ids)),
			"An ordered type (a slice of keys beside the map, or `internal/jsonv`'s ordered object) wherever the order reaches output, and sort where the original's order was an accident of its hash")
	}
	if ids := hit("integer-semantics"); len(ids) > 0 {
		ask("integers",
			fmt.Sprintf("Code in %s depends on integer width or unbounded integers. Go wraps silently and never panics. Which integer types does the port use?", unitList(ids)),
			"`int64` where the recorded values fit, `math/big` where the original grows without bound, and an explicit range check that returns an error instead of a silent wrap")
	}
	return out
}

func uniqueSorted(in []string) []string {
	sort.Strings(in)
	out := in[:0]
	for i, s := range in {
		if i == 0 || s != in[i-1] {
			out = append(out, s)
		}
	}
	return out
}

func unitList(ids []string) string {
	q := make([]string, len(ids))
	for i, id := range ids {
		q[i] = "`" + id + "`"
	}
	return strings.Join(q, ", ")
}
