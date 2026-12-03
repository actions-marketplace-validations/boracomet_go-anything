package recording

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/syntax"
)

func init() { Sources.Register(core.LangJava, javaSource{}) }

// javaSource is Java's Source: a file sees the other classes of its package without an import,
// and the classes its `import` declarations name in the same source tree; `java.util.regex`,
// `Pattern.compile` and String's regex methods are its regular expressions.
type javaSource struct{}

func (javaSource) Imports(root, file, text string) []string { return javaImports(file, text) }

// UsesRegex is rust-anything's `uses_regex` for Java.
func (javaSource) UsesRegex(source string) bool {
	for _, n := range []string{"java.util.regex", "Pattern.compile", ".replaceAll(", ".matches(", ".split("} {
		if strings.Contains(source, n) {
			return true
		}
	}
	return false
}

func (javaSource) Extensions() []string   { return []string{".java"} }
func (javaSource) IntsForFloats() bool    { return false }
func (javaSource) KeywordArguments() bool { return false }

func (javaSource) Grammar(path string) (syntax.Grammar, bool) {
	return syntax.Java, strings.ToLower(filepath.Ext(path)) == ".java"
}

var (
	javaPackage = regexp.MustCompile(`(?m)^\s*package\s+([\w.]+)\s*;`)
	javaImport  = regexp.MustCompile(`(?m)^\s*import\s+(static\s+)?([\w.]+(?:\.\*)?)\s*;`)
)

// javaImports are the files a Java file depends on in its source tree: the other files of its
// package's folder, and each imported class (`a.b.C`, or `a.b.C.member` for a static import) or
// package (`a.b.*`) found under the tree's root, which the file's package names.
func javaImports(file, text string) []string {
	dir := filepath.Dir(file)
	srcRoot := dir
	if m := javaPackage.FindStringSubmatch(text); m != nil {
		parts := strings.Split(m[1], ".")
		for range parts {
			srcRoot = filepath.Dir(srcRoot)
		}
		if filepath.Join(srcRoot, filepath.Join(parts...)) != dir {
			srcRoot = dir
		}
	}
	var out []string
	add := func(p string) {
		for _, o := range out {
			if o == p {
				return
			}
		}
		out = append(out, p)
	}
	folder := func(d string) {
		entries, err := os.ReadDir(d)
		if err != nil {
			return
		}
		for _, e := range entries {
			p := filepath.Join(d, e.Name())
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".java") && p != file {
				add(p)
			}
		}
	}
	folder(dir)
	for _, m := range javaImport.FindAllStringSubmatch(text, -1) {
		spec := m[2]
		if rest, ok := strings.CutSuffix(spec, ".*"); ok {
			if m[1] == "" {
				folder(filepath.Join(srcRoot, filepath.FromSlash(strings.ReplaceAll(rest, ".", "/"))))
				continue
			}
			spec = rest
		}
		parts := strings.Split(spec, ".")
		// `a.b.C` is a class; a static import `a.b.C.member` names a member of one.
		for n := len(parts); n > 0 && n >= len(parts)-1; n-- {
			p := filepath.Join(srcRoot, filepath.Join(parts[:n]...)+".java")
			if isFile(p) {
				add(p)
				break
			}
		}
	}
	return out
}
