package swift

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/walk"
)

// skipDirs are folders discovery never enters: SwiftPM and Xcode build output, dependency
// checkouts.
var skipDirs = []string{".build", ".swiftpm", "DerivedData", "Pods", "Carthage", "node_modules", "target", "build"}

func skipsName(name string) bool {
	for _, d := range skipDirs {
		if d == name {
			return true
		}
	}
	return false
}

// SystemModules come with the toolchain or the OS, not from a package.
var systemModules = map[string]bool{
	"Swift": true, "Foundation": true, "FoundationEssentials": true, "FoundationNetworking": true,
	"Dispatch": true, "Darwin": true, "Glibc": true, "Musl": true, "WinSDK": true, "CoreFoundation": true,
	"os": true, "Combine": true, "Observation": true, "RegexBuilder": true, "Synchronization": true,
	"XCTest": true, "Testing": true, "SwiftUI": true, "UIKit": true, "AppKit": true, "CoreGraphics": true,
	"CoreData": true, "CryptoKit": true, "_Concurrency": true,
}

// uiModules are UI frameworks: a file that imports one is UI, flagged and not ported.
var uiModules = map[string]bool{"SwiftUI": true, "UIKit": true, "AppKit": true, "WatchKit": true}

// PackageDependencies are the package names from `.package(url: ...)` and `.package(name: ...)`
// in a Package.swift.
func PackageDependencies(manifest string) []string {
	var out []string
	rest := withoutSwiftComments(manifest)
	for {
		i := strings.Index(rest, ".package(")
		if i < 0 {
			return out
		}
		rest = rest[i+len(".package("):]
		call := rest
		if j := strings.Index(rest, ")"); j >= 0 {
			call = rest[:j]
		}
		quoted := func(key string) string {
			at := strings.Index(call, key)
			if at < 0 {
				return ""
			}
			after := strings.TrimLeft(call[at+len(key):], " \t\n")
			after, ok := strings.CutPrefix(after, ":")
			if !ok {
				return ""
			}
			// A string may be a raw one: `#"..."#`, closed by a quote and the same `#`s.
			after = strings.TrimLeft(after, " \t\n")
			hashes := len(after) - len(strings.TrimLeft(after, "#"))
			after, ok = strings.CutPrefix(after[hashes:], `"`)
			if !ok {
				return ""
			}
			value, tail, ok := strings.Cut(after, `"`+strings.Repeat("#", hashes))
			if !ok || strings.HasPrefix(tail, "#") {
				return ""
			}
			return value
		}
		name := quoted("name")
		if name == "" {
			if url := quoted("url"); url != "" {
				last := url[strings.LastIndex(strings.TrimRight(url, "/"), "/")+1:]
				name = strings.TrimSuffix(strings.TrimRight(last, "/"), ".git")
			}
		}
		dup := false
		for _, o := range out {
			dup = dup || o == name
		}
		if name != "" && !dup {
			out = append(out, name)
		}
	}
}

func isTest(rel, name string) bool {
	for _, c := range strings.Split(rel, "/") {
		if c == "Tests" {
			return true
		}
	}
	return strings.HasSuffix(name, "Tests.swift") || strings.HasSuffix(name, "Test.swift")
}

func importsUI(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	for _, l := range strings.Split(strings.TrimPrefix(string(data), "\ufeff"), "\n") {
		l = strings.TrimSpace(l)
		m, ok := strings.CutPrefix(l, "import ")
		if !ok {
			m, ok = strings.CutPrefix(l, "@testable import ")
		}
		if ok && uiModules[strings.TrimSpace(m)] {
			return true
		}
	}
	return false
}

// discover finds the SwiftPM packages (a folder with `Package.swift`) and source files under
// root.
func discover(root string) (*lang.Workspace, error) {
	rels, err := walk.Files(root, func(rel string, isDir bool) bool {
		return !(isDir && skipsName(rel[strings.LastIndex(rel, "/")+1:]))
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
	rootName := filepath.Base(root)
	if rootName == "" || rootName == "." || rootName == string(filepath.Separator) {
		rootName = "root"
	}
	for _, rel := range rels {
		name := rel[strings.LastIndex(rel, "/")+1:]
		dir := ""
		if i := strings.LastIndex(rel, "/"); i >= 0 {
			dir = rel[:i]
		}
		switch {
		case name == "Package.swift":
			data, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
			pkg := lang.Package{Name: dir, Dir: dir, SrcRoot: dir, Deps: PackageDependencies(strings.TrimPrefix(string(data), "\ufeff"))}
			if dir == "" {
				pkg.Name = rootName
			}
			if st, err := os.Stat(filepath.Join(root, filepath.FromSlash(lang.Join(dir, "Sources")))); err == nil && st.IsDir() {
				pkg.SrcRoot = lang.Join(dir, "Sources")
			}
			packages = append(packages, pkg)
		case strings.HasSuffix(name, ".swift"):
			kind := lang.Source
			switch {
			case isTest(rel, name):
				kind = lang.Test
			case importsUI(filepath.Join(root, filepath.FromSlash(rel))):
				kind = lang.UI
			}
			files = append(files, file{rel, kind})
		}
	}
	if len(packages) == 0 {
		pkg := lang.Package{Name: rootName}
		if st, err := os.Stat(filepath.Join(root, "Sources")); err == nil && st.IsDir() {
			pkg.SrcRoot = "Sources"
		}
		packages = append(packages, pkg)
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

// resolve: a module of the toolchain is ToPlatform; a module named like a folder of a package's
// sources is that package's files; anything else is a third-party package.
func resolve(spec string, ix *lang.Index) lang.Resolution {
	module := strings.TrimSpace(strings.SplitN(spec, ".", 2)[0])
	if systemModules[module] {
		return lang.Resolution{Kind: lang.ToPlatform}
	}
	for _, pkg := range ix.Workspace.Packages {
		dir := lang.Join(pkg.SrcRoot, module) + "/"
		best, bestPath := -1, ""
		for path, i := range ix.Files {
			if strings.HasPrefix(path, dir) && (best < 0 || path < bestPath) {
				best, bestPath = i, path
			}
		}
		if best >= 0 {
			return lang.Resolution{Kind: lang.ToFile, File: best}
		}
	}
	return lang.Resolution{Kind: lang.ToExternal, Name: module}
}

// withoutSwiftComments is text with its `//` and (nesting) `/* */` comments removed. A comment
// marker inside a string (`"https://..."`, `#"..."#`) is text, so strings are skipped whole.
func withoutSwiftComments(text string) string {
	var out strings.Builder
	for i := 0; i < len(text); {
		switch {
		case strings.HasPrefix(text[i:], "//"):
			for i < len(text) && text[i] != '\n' {
				i++
			}
		case strings.HasPrefix(text[i:], "/*"):
			depth := 1
			i += 2
			for i < len(text) && depth > 0 {
				switch {
				case strings.HasPrefix(text[i:], "/*"):
					depth++
					i += 2
				case strings.HasPrefix(text[i:], "*/"):
					depth--
					i += 2
				default:
					i++
				}
			}
			out.WriteByte(' ')
		case text[i] == '"' || text[i] == '#':
			hashes := 0
			for hashes < len(text)-i && text[i+hashes] == '#' {
				hashes++
			}
			if i+hashes >= len(text) || text[i+hashes] != '"' {
				out.WriteByte(text[i])
				i++
				continue
			}
			q := `"`
			if strings.HasPrefix(text[i+hashes:], `"""`) {
				q = `"""`
			}
			closer := q + strings.Repeat("#", hashes)
			start := i
			i += hashes + len(q)
			for i < len(text) && !strings.HasPrefix(text[i:], closer) {
				if text[i] == '\\' && hashes == 0 {
					i++
				}
				if i >= len(text) || q == `"` && text[i] == '\n' {
					break
				}
				i++
			}
			i = min(len(text), i+len(closer))
			out.WriteString(text[start:i])
		default:
			out.WriteByte(text[i])
			i++
		}
	}
	return out.String()
}
