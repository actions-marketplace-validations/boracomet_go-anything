package php

// Laravel's artisan commands: a class that extends Command with a literal `$signature` (or
// `$name`), the `#[AsCommand(name: ...)]` attribute, and `Artisan::command('sig', ...)` in
// routes/console.php. A command's arguments and options are its flags. A command class whose
// signature cannot be read is an unenumerated command site.

import (
	"path"
	"regexp"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/syntax"
)

type artisan struct{}

func (artisan) Name() string    { return "php-laravel-artisan" }
func (artisan) Lang() core.Lang { return core.LangPHP }
func (artisan) Families() []obligations.Family {
	return []obligations.Family{obligations.Command, obligations.Flag}
}

func init() { obligations.RegisterDetector(artisan{}) }

var commandBase = regexp.MustCompile(`^\\?(?:Illuminate\\Console\\)?Command$`)

// laravelEntry is Laravel's own `artisan` script: its commands come from the console kernel and
// the Command classes this detector reads, so it is the framework's entry, not a CLI to read.
var laravelEntry = regexp.MustCompile(`handleCommand\s*\(|Console\\Kernel|Artisan::|bootstrap/app\.php`)

func (artisan) Detect(f *obligations.File) obligations.Surface {
	var s obligations.Surface
	text := string(f.Source)
	if path.Base(f.Path) == "artisan" && laravelEntry.MatchString(text) {
		s.Recognised = append(s.Recognised, obligations.Recognised{Family: obligations.Command, Name: "laravel-artisan"}, obligations.Recognised{Family: obligations.Flag, Name: "laravel-artisan"})
		return s
	}
	if !strings.Contains(text, "Command") && !strings.Contains(text, "Artisan::") {
		return s
	}
	tree, why := parsed(f)
	if tree == nil {
		s.Unresolved = append(s.Unresolved, obligations.UnresolvedInFile{Family: obligations.Command, Line: 1, Reason: why})
		return s
	}
	src := f.Source
	seen := false
	recognise := func() {
		if !seen {
			seen = true
			s.Recognised = append(s.Recognised, obligations.Recognised{Family: obligations.Command, Name: "laravel-artisan"}, obligations.Recognised{Family: obligations.Flag, Name: "laravel-artisan"})
		}
	}
	site := func(n *sitter.Node, fam obligations.Family, reason string) {
		s.Unresolved = append(s.Unresolved, obligations.UnresolvedInFile{Family: fam, Line: syntax.Line(n), Reason: reason})
	}
	syntax.Walk(tree.Root(), func(n *sitter.Node) bool {
		switch n.Kind() {
		case "class_declaration":
			base := ""
			for _, k := range syntax.NamedChildren(n) {
				if k.Kind() == "base_clause" {
					if names := syntax.NamedChildren(k); len(names) > 0 {
						base = syntax.Text(names[0], src)
					}
				}
			}
			if !commandBase.MatchString(base) {
				return true
			}
			recognise()
			sig, line, ok := commandSignature(n, src)
			if !ok {
				site(n, obligations.Command, "a Command class whose signature is not a string literal")
				site(n, obligations.Flag, "a Command class whose signature is not a string literal")
				return true
			}
			signature(&s, sig, line, n, site)
			return true
		case "scoped_call_expression":
			class, method, ok := staticCall(n, src)
			if !ok || class != "Artisan" || method != "command" {
				return true
			}
			recognise()
			a := args(n)
			sig := ""
			if len(a) > 0 {
				sig, ok = literal(a[0], src)
			}
			if !ok || len(a) == 0 {
				site(n, obligations.Command, "the signature of `Artisan::command` is not a string literal")
				site(n, obligations.Flag, "the signature of `Artisan::command` is not a string literal")
				return true
			}
			signature(&s, sig, syntax.Line(n), n, site)
		}
		return true
	})
	return s
}

// commandSignature is a command class's `$signature`, else its `$name`, else its AsCommand name.
func commandSignature(class *sitter.Node, src []byte) (string, int, bool) {
	var attr string
	attrFound := false
	if attrs := class.ChildByFieldName("attributes"); attrs != nil {
		syntax.Walk(attrs, func(a *sitter.Node) bool {
			if a.Kind() == "attribute" {
				kids := syntax.NamedChildren(a)
				if len(kids) > 0 && strings.HasSuffix(syntax.Text(kids[0], src), "AsCommand") {
					for _, arg := range args(a) {
						if n := argName(arg, src); n == "name" || n == "" {
							if v, ok := literal(value(arg), src); ok {
								attr, attrFound = v, true
							}
							break
						}
					}
				}
			}
			return true
		})
	}
	props := map[string]*sitter.Node{}
	if body := class.ChildByFieldName("body"); body != nil {
		for _, decl := range syntax.NamedChildren(body) {
			if decl.Kind() != "property_declaration" {
				continue
			}
			for _, el := range syntax.NamedChildren(decl) {
				if el.Kind() == "property_element" {
					if name := el.ChildByFieldName("name"); name != nil {
						props[syntax.Text(name, src)] = el
					}
				}
			}
		}
	}
	for _, p := range []string{"$signature", "$name"} {
		if el, ok := props[p]; ok {
			if v, ok := literal(el.ChildByFieldName("default_value"), src); ok {
				return v, syntax.Line(el), true
			}
			return "", 0, false
		}
	}
	if attrFound {
		return attr, syntax.Line(class), true
	}
	return "", 0, false
}

var signatureToken = regexp.MustCompile(`\{\s*([^}]*?)\s*\}`)

// signature writes the command and its arguments and options from a Laravel signature:
// `mail:send {user} {--queue=} {--Q|quiet}`.
func signature(s *obligations.Surface, sig string, line int, n *sitter.Node, site func(*sitter.Node, obligations.Family, string)) {
	sig = strings.TrimSpace(sig)
	name := sig
	if i := strings.IndexAny(sig, " \t\n{"); i >= 0 {
		name = sig[:i]
	}
	if name == "" {
		site(n, obligations.Command, "the command's signature has no name")
		return
	}
	s.Found = append(s.Found, obligations.Found{Family: obligations.Command, Name: name, Line: line})
	for _, m := range signatureToken.FindAllStringSubmatch(sig[len(name):], -1) {
		token := m[1]
		if i := strings.Index(token, " :"); i >= 0 {
			token = strings.TrimSpace(token[:i])
		}
		if opt, ok := strings.CutPrefix(token, "--"); ok {
			short := ""
			if a, b, ok := strings.Cut(opt, "|"); ok {
				short, opt = a, b
			}
			detail := []string{}
			if short != "" {
				detail = append(detail, "alias -"+short)
			}
			if strings.HasSuffix(opt, "=*") {
				detail = append(detail, "takes values")
			} else if base, def, ok := strings.Cut(opt, "="); ok {
				opt = base
				if def != "" {
					detail = append(detail, "default "+def)
				} else {
					detail = append(detail, "takes a value")
				}
			}
			opt = strings.TrimSuffix(strings.TrimSuffix(opt, "=*"), "=")
			s.Found = append(s.Found, obligations.Found{Family: obligations.Flag, Name: "--" + opt, Line: line, Scope: name, Detail: strings.Join(detail, "; ")})
			continue
		}
		arg := strings.TrimRight(strings.SplitN(token, "=", 2)[0], "?*")
		detail := obligations.Positional
		if strings.HasSuffix(strings.SplitN(token, "=", 2)[0], "*") {
			detail = obligations.PositionalRemainder
		}
		if arg == "" {
			site(n, obligations.Flag, "an argument of the signature has no name")
			continue
		}
		s.Found = append(s.Found, obligations.Found{Family: obligations.Flag, Name: arg, Line: line, Scope: name, Detail: detail})
	}
}
