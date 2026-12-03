package recording

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang/rust"
	"github.com/boracomet/go-anything/internal/syntax"
)

func init() { Sources.Register(core.LangRust, rustSource{}) }

// rustSource is Rust's Source: `mod` declarations and `use crate::`/`super::` paths, the regex
// crate, no ints passed for floats (a Rust caller cannot), no arguments by name.
type rustSource struct{}

var (
	rustMod = regexp.MustCompile(`(?m)^\s*(?:pub(?:\([^)]*\))?\s+)?mod\s+([A-Za-z_][A-Za-z0-9_]*)\s*;`)
	rustUse = regexp.MustCompile(`\buse\s+(crate|super|self)((?:::[A-Za-z_][A-Za-z0-9_]*)+)`)
)

// Imports are the files of the crate a file declares with `mod x;` or names with a
// `use crate::`, `use super::` or `use self::` path: the modules it reads.
func (rustSource) Imports(root, file, text string) []string {
	var out []string
	modDir := rustModuleDir(file)
	add := func(dir string, segments []string) {
		for n := len(segments); n >= 1; n-- {
			p := filepath.Join(append([]string{dir}, segments[:n]...)...)
			for _, c := range []string{p + ".rs", filepath.Join(p, "mod.rs")} {
				if isFile(c) {
					out = append(out, c)
					return
				}
			}
		}
	}
	for _, m := range rustMod.FindAllStringSubmatch(text, -1) {
		add(modDir, []string{m[1]})
	}
	var src string
	if c, err := rust.CrateOf(root, relTo(root, file)); err == nil {
		src = filepath.Join(c.Dir, filepath.Dir(filepath.FromSlash(c.LibFile)))
	}
	for _, m := range rustUse.FindAllStringSubmatch(text, -1) {
		segments := strings.Split(strings.TrimPrefix(m[2], "::"), "::")
		switch m[1] {
		case "crate":
			if src != "" {
				add(src, segments)
			}
		case "self":
			add(modDir, segments)
		case "super":
			add(filepath.Dir(modDir), segments)
		}
	}
	return out
}

// rustModuleDir is the folder a file's child modules live in: its own folder for lib.rs,
// main.rs and mod.rs, else the folder named after it.
func rustModuleDir(file string) string {
	switch filepath.Base(file) {
	case "lib.rs", "main.rs", "mod.rs":
		return filepath.Dir(file)
	}
	return strings.TrimSuffix(file, ".rs")
}

func relTo(root, file string) string {
	if !filepath.IsAbs(file) {
		return file
	}
	if rel, err := filepath.Rel(root, file); err == nil {
		return rel
	}
	return file
}

func (rustSource) UsesRegex(source string) bool {
	return strings.Contains(source, "Regex::new") || strings.Contains(source, "use regex")
}

func (rustSource) Extensions() []string { return []string{".rs"} }

func (rustSource) Grammar(path string) (syntax.Grammar, bool) {
	return syntax.Rust, strings.ToLower(filepath.Ext(path)) == ".rs"
}

func (rustSource) IntsForFloats() bool    { return false }
func (rustSource) KeywordArguments() bool { return false }

