package recording

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/syntax"
	sitter "github.com/tree-sitter/go-tree-sitter"
)

func init() { Sources.Register(core.LangRuby, rubySource{}) }

// rubySource is Ruby's Source: `require_relative` and `require` of the gem's own files, Onigmo
// regexes, ints passed for floats (Integer and Float are different classes in Ruby, as in
// Python), keyword arguments.
type rubySource struct{}

var rubyRequire = regexp.MustCompile(`(?m)^\s*(require_relative|require)\s*\(?\s*["']([^"']+)["']`)

func (rubySource) Imports(root, file, text string) []string {
	var out []string
	for _, m := range rubyRequire.FindAllStringSubmatch(text, -1) {
		spec := m[2]
		if !strings.HasSuffix(spec, ".rb") {
			spec += ".rb"
		}
		var bases []string
		if m[1] == "require_relative" {
			bases = []string{filepath.Dir(file)}
		} else {
			bases = []string{filepath.Join(root, "lib"), root}
		}
		for _, b := range bases {
			if p := filepath.Join(b, spec); isFile(p) {
				out = append(out, p)
				break
			}
		}
	}
	return out
}

func (rubySource) UsesRegex(source string) bool {
	for _, n := range []string{"=~", "Regexp", "%r{", ".match(", ".scan(/", ".gsub(/", ".sub(/", ".split(/", ".match?("} {
		if strings.Contains(source, n) {
			return true
		}
	}
	// A literal anywhere (`s.gsub( /re/, " ")`, `when /\w/`, `s[/re/]`) is found in the parse, not by
	// the shapes a file might use (upstream #1636).
	b := []byte(source)
	tree, err := syntax.Parse(syntax.Ruby, b)
	if err != nil {
		return false
	}
	defer tree.Close()
	found := false
	syntax.Walk(tree.Root(), func(n *sitter.Node) bool {
		found = found || n.Kind() == "regex"
		return !found
	})
	return found
}

func (rubySource) Extensions() []string { return []string{".rb"} }

func (rubySource) Grammar(path string) (syntax.Grammar, bool) {
	return syntax.Ruby, strings.ToLower(filepath.Ext(path)) == ".rb"
}

func (rubySource) IntsForFloats() bool    { return true }
func (rubySource) KeywordArguments() bool { return true }
