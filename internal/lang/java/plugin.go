// Package java is Java as a source language: Maven and Gradle modules, imports, risks, the
// artifact-to-module table, and `public static` methods of public classes with Java types mapped
// into the TS-like type dialect. A unit is a package (a folder). It is rust-anything's
// `lang/java.rs`.
package java

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/modules"
	"github.com/boracomet/go-anything/internal/walk"
)

func init() { core.RegisterPlugin(Plugin{}) }

// Plugin is Java as a source language: it implements core.Plugin and lang.Analyzer.
type Plugin struct{}

var _ lang.Analyzer = Plugin{}

func (Plugin) Lang() core.Lang      { return core.LangJava }
func (Plugin) Name() string         { return "Java" }
func (Plugin) Registry() string     { return "Maven Central" }
func (Plugin) Extensions() []string { return []string{"java"} }
func (Plugin) SkipsDir(root, dir string) bool {
	return skipsName(dir[strings.LastIndex(dir, "/")+1:])
}

// SkipDirs are folders discovery never enters: build output and IDE folders.
var SkipDirs = []string{"target", "build", "out", ".gradle", ".idea", "node_modules", "bin"}

func skipsName(name string) bool {
	for _, d := range SkipDirs {
		if d == name {
			return true
		}
	}
	return false
}

// Detect scores a repository: a pom.xml or Gradle build beats everything, with or without `.java`
// sources, except a Gradle module whose sources are all Kotlin, which is Kotlin's; otherwise the
// number of `.java` files a standard walk finds (rust-anything's `Lang::detect`).
func (Plugin) Detect(root string) int {
	files, err := javaFiles(root)
	if err != nil {
		return 0
	}
	has := func(name string) bool {
		_, err := os.Stat(filepath.Join(root, name))
		return err == nil
	}
	if has("pom.xml") {
		return 1_000_000
	}
	if has("build.gradle") || has("build.gradle.kts") {
		if len(files) == 0 && hasKotlin(root) {
			return 0
		}
		return 1_000_000
	}
	return len(files)
}

// hasKotlin reports whether a standard walk finds a `.kt` file.
func hasKotlin(root string) bool {
	rels, err := walk.Files(root, func(rel string, isDir bool) bool {
		return !(isDir && skipsName(rel[strings.LastIndex(rel, "/")+1:]))
	})
	if err != nil {
		return false
	}
	for _, r := range rels {
		if strings.HasSuffix(r, ".kt") {
			return true
		}
	}
	return false
}

func javaFiles(root string) ([]string, error) {
	rels, err := walk.Files(root, func(rel string, isDir bool) bool {
		return !(isDir && skipsName(rel[strings.LastIndex(rel, "/")+1:]))
	})
	if err != nil {
		return nil, err
	}
	var out []string
	for _, r := range rels {
		if strings.HasSuffix(r, ".java") {
			out = append(out, r)
		}
	}
	return out, nil
}

func (Plugin) Discover(root string) (*lang.Workspace, error)             { return Discover(root) }
func (Plugin) Scan(path, text string) *lang.FileFacts                    { return scan(text) }
func (Plugin) Resolve(from, spec string, ix *lang.Index) lang.Resolution { return resolve(spec, ix) }

// Lookup is the Go counterpart of a Java library, by import prefix or Maven coordinates.
func (Plugin) Lookup(dep string) (modules.Match, bool) {
	key, _, _ := strings.Cut(dep, ":")
	return modules.Find("java", key)
}

func (Plugin) UnitBridge(portable bool) core.BridgeKind { return core.BridgeCShared }
func (Plugin) NeedsHost(platforms []lang.Platform) bool { return false }

var gradleDep = regexp.MustCompile(`\b(implementation|api|compile|compileOnly|compileOnlyApi|runtimeOnly|testImplementation|testCompile|testCompileOnly|testRuntimeOnly|androidTestImplementation)\s*(?:\(?\s*['"]([^:'"\s]+:[^:'"\s]+)|\(([^()]*)\))`)

var (
	gradleConstraints = regexp.MustCompile(`\bconstraints\s*\{`)
	gradleNamedArg    = regexp.MustCompile(`(?:^|,)\s*(group|name)\s*=\s*"([^"$\s]+)"`)
)

var (
	xmlComment = regexp.MustCompile(`(?s)<!--.*?-->`)
)

// pomOwnless are the parts of a pom that name other projects: the parent (Spring Boot's
// spring-boot-starter-parent), comments, and the dependency and plugin sections.
var pomOwnless = regexp.MustCompile(`(?s)<!--.*?-->|<parent>.*?</parent>|<dependencyManagement>.*?</dependencyManagement>|<dependencies>.*?</dependencies>|<build>.*?</build>|<profiles>.*?</profiles>`)

// pomNonProjectDeps are sections whose `<dependency>` elements belong to parent, dependency
// management or build plugins rather than the project's own dependencies (#1959).
var pomNonProjectDeps = regexp.MustCompile(`(?s)<!--.*?-->|<parent>.*?</parent>|<dependencyManagement>.*?</dependencyManagement>|<build>.*?</build>`)

// PomArtifact is the project's own artifactId in a pom: the first one outside its parent, its
// comments and its dependency, plugin and profile sections.
func PomArtifact(pom string) (string, bool) {
	pom = strings.TrimPrefix(pom, "\ufeff")
	_, rest, ok := strings.Cut(pomOwnless.ReplaceAllString(pom, ""), "<artifactId>")
	if !ok {
		return "", false
	}
	name, _, _ := strings.Cut(rest, "</artifactId>")
	return strings.TrimSpace(name), true
}

// Dependencies are `groupId:artifactId` of each `<dependency>` in a pom, or `group:name` of
// Gradle coordinates, split into the build's and the tests'. Comments do not count: a
// commented-out `<dependency>` is not one the project declares.
func Dependencies(text string) (deps, dev []string) {
	text = strings.TrimPrefix(text, "\ufeff")
	pom := pomNonProjectDeps.ReplaceAllString(text, "")
	blocks := strings.Split(pom, "<dependency>")
	for _, block := range blocks[1:] {
		block, _, _ = strings.Cut(block, "</dependency>")
		tag := func(t string) string {
			_, rest, ok := strings.Cut(block, "<"+t+">")
			if !ok {
				return ""
			}
			v, _, _ := strings.Cut(rest, "</"+t+">")
			return strings.TrimSpace(v)
		}
		group, artifact := tag("groupId"), tag("artifactId")
		if group == "" || artifact == "" {
			continue
		}
		if tag("scope") == "test" {
			dev = append(dev, group+":"+artifact)
		} else {
			deps = append(deps, group+":"+artifact)
		}
	}
	clean := lang.WithoutSlashComments(text)
	code := Blank(clean)
	// A constraint pins a version only if some other declaration brings in the module.
	type span struct{ from, to int }
	var excluded []span
	end := 0
	for _, blk := range gradleConstraints.FindAllStringIndex(code, -1) {
		if blk[0] < end {
			continue
		}
		depth, close := 1, len(code)
		for i := blk[1]; i < len(code); i++ {
			if code[i] == '{' {
				depth++
			} else if code[i] == '}' {
				depth--
			}
			if depth == 0 {
				close = i + 1
				break
			}
		}
		end = close
		excluded = append(excluded, span{blk[0], close})
	}
	for _, m := range gradleDep.FindAllStringSubmatchIndex(clean, -1) {
		at := m[0]
		if code[at] == ' ' {
			continue
		}
		inConstraint := false
		for _, r := range excluded {
			if at >= r.from && at < r.to {
				inConstraint = true
				break
			}
		}
		if inConstraint {
			continue
		}
		kind := clean[m[2]:m[3]]
		var name string
		if m[4] >= 0 {
			name = clean[m[4]:m[5]]
		} else {
			var group, artifact string
			for _, a := range gradleNamedArg.FindAllStringSubmatch(clean[m[6]:m[7]], -1) {
				if a[1] == "group" {
					group = a[2]
				} else {
					artifact = a[2]
				}
			}
			if group == "" || artifact == "" {
				continue
			}
			name = group + ":" + artifact
		}
		if strings.HasPrefix(kind, "test") || strings.HasPrefix(kind, "androidTest") {
			dev = append(dev, name)
		} else {
			deps = append(deps, name)
		}
	}
	return deps, dev
}

// IsTest reports whether a Java file is a test: under src/test/, or named *Test, *Tests, *IT.
func IsTest(rel string) bool {
	name := rel[strings.LastIndex(rel, "/")+1:]
	return strings.Contains(rel, "src/test/") || strings.HasPrefix(rel, "test/") ||
		strings.HasSuffix(name, "Test.java") || strings.HasSuffix(name, "Tests.java") || strings.HasSuffix(name, "IT.java")
}

// Discover finds the Maven and Gradle modules and the `.java` files under root.
func Discover(root string) (*lang.Workspace, error) {
	rels, err := walk.Files(root, func(rel string, isDir bool) bool {
		return !(isDir && skipsName(rel[strings.LastIndex(rel, "/")+1:]))
	})
	if err != nil {
		return nil, err
	}
	rootName := filepath.Base(root)
	if rootName == "" || rootName == "." || rootName == string(filepath.Separator) {
		rootName = "root"
	}
	isDir := func(rel string) bool {
		st, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel)))
		return err == nil && st.IsDir()
	}
	var packages []lang.Package
	type file struct {
		path string
		kind lang.FileKind
	}
	var files []file
	for _, rel := range rels {
		name := rel[strings.LastIndex(rel, "/")+1:]
		dir := ""
		if i := strings.LastIndex(rel, "/"); i >= 0 {
			dir = rel[:i]
		}
		switch {
		case name == "pom.xml" || name == "build.gradle" || name == "build.gradle.kts":
			data, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
			text := strings.TrimPrefix(string(data), "\ufeff")
			deps, dev := Dependencies(text)
			pkg := lang.Package{Dir: dir, SrcRoot: dir, Deps: deps, DevDeps: dev}
			if name, ok := PomArtifact(text); ok {
				pkg.Name = name
			} else if dir == "" {
				pkg.Name = rootName
			} else {
				pkg.Name = dir
			}
			if isDir(lang.Join(dir, "src/main/java")) {
				pkg.SrcRoot = lang.Join(dir, "src/main/java")
			}
			packages = append(packages, pkg)
		case strings.HasSuffix(name, ".java"):
			kind := lang.Source
			if IsTest(rel) {
				kind = lang.Test
			}
			files = append(files, file{rel, kind})
		}
	}
	if len(packages) == 0 {
		pkg := lang.Package{Name: rootName}
		switch {
		case isDir("src/main/java"):
			pkg.SrcRoot = "src/main/java"
		case isDir("src"):
			pkg.SrcRoot = "src"
		}
		packages = append(packages, pkg)
	}
	sort.SliceStable(packages, func(i, j int) bool { return packages[i].Dir < packages[j].Dir })
	// A folder with both a pom.xml and a build.gradle is one module.
	var merged []lang.Package
	for _, p := range packages {
		if n := len(merged); n > 0 && merged[n-1].Dir == p.Dir {
			merged[n-1].Deps = append(merged[n-1].Deps, p.Deps...)
			merged[n-1].DevDeps = append(merged[n-1].DevDeps, p.DevDeps...)
			continue
		}
		merged = append(merged, p)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].path < files[j].path })
	ws := &lang.Workspace{Packages: merged}
	for _, f := range files {
		best, bestLen := 0, -1
		for i, p := range merged {
			if (p.Dir == "" || strings.HasPrefix(f.path, p.Dir+"/")) && len(p.Dir) > bestLen {
				best, bestLen = i, len(p.Dir)
			}
		}
		ws.Files = append(ws.Files, lang.SourceFile{Path: f.path, Package: best, Kind: f.kind})
	}
	return ws, nil
}

// resolve: `java.*`, `javax.*`, `jdk.*`, `sun.*` and `com.sun.*` are the platform; `a.b.C` is a
// file of a module's source root, `a.b.*` a folder; anything else is a library, named by the
// longest prefix the module table knows, else by its first two segments.
func resolve(spec string, ix *lang.Index) lang.Resolution {
	first, _, _ := strings.Cut(spec, ".")
	if first == "java" || first == "javax" || first == "jdk" || first == "sun" || strings.HasPrefix(spec, "com.sun.") {
		return lang.Resolution{Kind: lang.ToPlatform}
	}
	path := strings.ReplaceAll(strings.TrimSuffix(spec, ".*"), ".", "/")
	for _, p := range ix.Workspace.Packages {
		if i, ok := ix.Files[lang.Join(p.SrcRoot, path+".java")]; ok {
			return lang.Resolution{Kind: lang.ToFile, File: i}
		}
		dir := lang.Join(p.SrcRoot, path)
		best, bestPath := -1, ""
		for f, i := range ix.Files {
			if lang.Dir(f) == dir && (best < 0 || f < bestPath) {
				best, bestPath = i, f
			}
		}
		if best >= 0 {
			return lang.Resolution{Kind: lang.ToFile, File: best}
		}
	}
	if prefix, ok := modules.LongestPrefix("java", spec); ok {
		return lang.Resolution{Kind: lang.ToExternal, Name: prefix}
	}
	parts := strings.Split(spec, ".")
	if len(parts) > 2 {
		parts = parts[:2]
	}
	return lang.Resolution{Kind: lang.ToExternal, Name: strings.Join(parts, ".")}
}

// Exports reads one unit (a unit id from `analyze`, or a source file, relative to root) and
// sorts its `public static` methods into what can cross the bridge and what stays in Java.
func (Plugin) Exports(root, unit string) (*core.UnitExports, error) {
	ws, err := Discover(root)
	if err != nil {
		return nil, err
	}
	files := lang.UnitFiles(ws, unit)
	if len(files) == 0 {
		rel := strings.TrimPrefix(unit, "./")
		if st, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err == nil && !st.IsDir() && strings.HasSuffix(rel, ".java") {
			files = []string{rel}
		}
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no unit or source file `%s`", unit)
	}
	var all [][]lang.Fn
	counts := map[string]int{}
	for _, f := range files {
		data, err := lang.ReadSource(filepath.Join(root, filepath.FromSlash(f)))
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", f, err)
		}
		fns := FileExports(f, data)
		for _, fn := range fns {
			counts[fn.Name]++
		}
		all = append(all, fns)
	}
	// The bridge names an export by its method name alone: two classes of the package with a
	// method of one name would answer for each other, so both stay, as overloads do.
	plan := lang.NewPlanner(files)
	for _, fns := range all {
		for i := range fns {
			if counts[fns[i].Name] > 1 {
				fns[i].Blocker = lang.Overloaded
			}
		}
		plan.AddFile(fns, nil, nil, false)
	}
	var unitFns []lang.Fn
	for _, fns := range all {
		unitFns = append(unitFns, fns...)
	}
	return plan.Finish(true, lang.OutsideState(unitFns, repoFiles(root, ws), func(f string) []lang.Fn {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f)))
		if err != nil {
			return nil
		}
		return FileExports(f, data)
	})), nil
}

// repoFiles are the Java files of the workspace, for the state of the helpers a unit calls.
func repoFiles(root string, ws *lang.Workspace) []string {
	var out []string
	for _, f := range ws.Files {
		if strings.HasSuffix(f.Path, ".java") {
			out = append(out, f.Path)
		}
	}
	return out
}
