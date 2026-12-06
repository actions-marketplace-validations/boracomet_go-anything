package java

// The environment variables Java code reads: `System.getenv("NAME")`, and the Spring properties
// it reads, by the environment variable that sets each one under Spring's relaxed binding
// (`app.db-url` is set by APP_DBURL): `@Value("${app.db-url}")` and
// `environment.getProperty("app.db-url")`. A name that is not a string literal, getenv() read
// whole, SpEL (`#{...}`) and @ConfigurationProperties (a whole tree of properties bound at once)
// are unenumerated sites. The application's own properties files are not code: internal/spring
// lists the variables they reference (`${DATABASE_URL}`).

import (
	"regexp"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/syntax"
)

type env struct{}

func (env) Name() string                   { return "java-spring-env" }
func (env) Lang() core.Lang                { return core.LangJava }
func (env) Families() []obligations.Family { return []obligations.Family{obligations.Env} }

func init() { obligations.RegisterDetector(env{}) }

// environmentObject is a receiver that is Spring's Environment by its name: `env`,
// `environment`, `this.environment`.
var environmentObject = regexp.MustCompile(`(?i)(^|\.)(env|environment|springenv|springenvironment)$`)

func (env) Detect(f *obligations.File) obligations.Surface {
	var s obligations.Surface
	text := string(f.Source)
	if !strings.Contains(text, "getenv") && !strings.Contains(text, "${") && !strings.Contains(text, "getProperty") &&
		!strings.Contains(text, "getRequiredProperty") && !strings.Contains(text, "ConfigurationProperties") && !strings.Contains(text, "#{") {
		return s
	}
	tree, why := parsed(f)
	if tree == nil {
		s.Unresolved = append(s.Unresolved, obligations.UnresolvedInFile{Family: obligations.Env, Line: 1, Reason: why})
		return s
	}
	src := f.Source
	site := func(n *sitter.Node, reason string) {
		s.Unresolved = append(s.Unresolved, obligations.UnresolvedInFile{Family: obligations.Env, Line: syntax.Line(n), Reason: reason})
	}
	found := func(n *sitter.Node, name, detail string) {
		s.Found = append(s.Found, obligations.Found{Family: obligations.Env, Name: name, Line: syntax.Line(n), Detail: detail})
	}
	property := func(n *sitter.Node, key, how string) {
		v := RelaxedEnv(key)
		if v == "" {
			site(n, how+" reads a property whose environment variable cannot be named: "+key)
			return
		}
		found(n, v, how+" "+key)
	}
	syntax.Walk(tree.Root(), func(n *sitter.Node) bool {
		switch n.Kind() {
		case "method_invocation":
			name := syntax.Text(n.ChildByFieldName("name"), src)
			obj := n.ChildByFieldName("object")
			var args []*sitter.Node
			if a := n.ChildByFieldName("arguments"); a != nil {
				args = syntax.NamedChildren(a)
			}
			switch {
			case name == "getenv" && obj != nil && simpleName(obj, src) == "System":
				if len(args) == 0 {
					site(n, "System.getenv() reads the whole environment, not named variables")
					return true
				}
				v, ok := literal(args[0], src)
				if !ok {
					site(n, "environment variable name is not a string literal")
					return true
				}
				found(n, v, "System.getenv")
			case (name == "getProperty" || name == "getRequiredProperty") && obj != nil && environmentObject.MatchString(syntax.Text(obj, src)):
				if len(args) == 0 {
					return true
				}
				key, ok := literal(args[0], src)
				if !ok {
					site(n, "Spring property name is not a string literal")
					return true
				}
				property(n, key, "Environment."+name)
			}
		case "marker_annotation", "annotation":
			an := simpleName(n.ChildByFieldName("name"), src)
			switch an {
			case "Value":
				var value *sitter.Node
				if args := n.ChildByFieldName("arguments"); args != nil {
					for _, a := range syntax.NamedChildren(args) {
						if a.Kind() == "element_value_pair" {
							if k := a.ChildByFieldName("key"); k != nil && syntax.Text(k, src) == "value" {
								value = a.ChildByFieldName("value")
							}
						} else {
							value = a
						}
					}
				}
				v, ok := literal(value, src)
				if !ok {
					site(n, "@Value is not a string literal")
					return false
				}
				if strings.Contains(v, "#{") {
					site(n, "@Value uses SpEL ("+v+"): the properties it reads are not named")
					return false
				}
				keys, ok := Placeholders(v)
				if !ok {
					site(n, "@Value has a placeholder that cannot be read: "+v)
				}
				for _, k := range keys {
					property(n, k, "@Value")
				}
				return false
			case "ConfigurationProperties":
				prefix := ""
				if args := n.ChildByFieldName("arguments"); args != nil {
					for _, a := range syntax.NamedChildren(args) {
						if a.Kind() == "element_value_pair" {
							if k := a.ChildByFieldName("key"); k != nil && (syntax.Text(k, src) == "prefix" || syntax.Text(k, src) == "value") {
								prefix, _ = literal(a.ChildByFieldName("value"), src)
							}
						} else {
							prefix, _ = literal(a, src)
						}
					}
				}
				what := "every property"
				if prefix != "" {
					what = "every property under " + prefix + ".* (" + RelaxedEnv(prefix) + "_* variables)"
				}
				site(n, "@ConfigurationProperties binds "+what+": the fields it reads are not enumerated")
				return false
			}
		}
		return true
	})
	return s
}

// Placeholders are the property keys of the `${...}` placeholders in a Spring value, defaults
// dropped: `${app.url:http://localhost}/x` is app.url; a default that is itself a placeholder
// (`${A:${B}}`) gives both. ok is false when a placeholder is not closed.
func Placeholders(v string) ([]string, bool) {
	var keys []string
	for {
		i := strings.Index(v, "${")
		if i < 0 {
			return keys, true
		}
		v = v[i+2:]
		depth, end := 1, -1
		for j := 0; j < len(v); j++ {
			if strings.HasPrefix(v[j:], "${") {
				depth++
				j++
				continue
			}
			if v[j] == '}' {
				depth--
				if depth == 0 {
					end = j
					break
				}
			}
		}
		if end < 0 {
			return keys, false
		}
		inner := v[:end]
		key, def, _ := strings.Cut(inner, ":")
		if key = strings.TrimSpace(key); key != "" {
			keys = append(keys, key)
		}
		if strings.Contains(def, "${") {
			more, ok := Placeholders(def)
			keys = append(keys, more...)
			if !ok {
				return keys, false
			}
		}
		v = v[end+1:]
	}
}

// RelaxedEnv is the environment variable that sets a Spring property under relaxed binding:
// dots and list indexes become `_`, dashes go, the rest is upper case (`app.db-url` → APP_DBURL,
// `my.list[0].name` → MY_LIST_0_NAME). "" when the key has other punctuation.
func RelaxedEnv(key string) string {
	var parts []string
	var b strings.Builder
	flush := func() {
		if b.Len() > 0 {
			parts = append(parts, b.String())
			b.Reset()
		}
	}
	for _, r := range key {
		switch {
		case r >= 'a' && r <= 'z':
			b.WriteRune(r - 'a' + 'A')
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_':
			b.WriteRune(r)
		case r == '.' || r == '[' || r == ']':
			flush()
		case r == '-':
		default:
			return ""
		}
	}
	flush()
	return strings.Join(parts, "_")
}
