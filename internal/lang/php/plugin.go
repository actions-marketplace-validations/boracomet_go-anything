// Package php is the PHP source-language plugin: composer.json packages and PSR-4 roots,
// `require` and `use` imports, the facts `analyze` scores, and the functions and public static
// methods of a unit with native and phpdoc types mapped into the type dialect. It is the
// counterpart of rust-anything's `lang/php.rs`.
package php

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/modules"
	"github.com/boracomet/go-anything/internal/risks"
	"github.com/boracomet/go-anything/internal/syntax"
	"github.com/boracomet/go-anything/internal/walk"
)

func init() { core.RegisterPlugin(Plugin{}) }

// Plugin is PHP as a source language. It implements core.Plugin and lang.Analyzer.
type Plugin struct{}

var _ lang.Analyzer = Plugin{}

func (Plugin) Lang() core.Lang                { return core.LangPHP }
func (Plugin) Name() string                   { return "PHP" }
func (Plugin) Registry() string               { return "Packagist" }
func (Plugin) Extensions() []string           { return []string{"php"} }
func (Plugin) NeedsHost([]lang.Platform) bool { return false }

// UnitBridge: a PHP unit reaches Go through the C shared library, loaded with ext-ffi.
func (Plugin) UnitBridge(bool) core.BridgeKind { return core.BridgeCShared }

// skipDirs are folders discovery never enters.
var skipDirs = []string{"vendor", "node_modules", "var", "storage", "cache", "target", ".phpunit.cache"}

func (Plugin) SkipsDir(_, dir string) bool {
	name := dir[strings.LastIndex(dir, "/")+1:]
	for _, s := range skipDirs {
		if s == name {
			return true
		}
	}
	return false
}

// Detect scores a repository: a composer.json at the root, else the number of `.php` files.
func (Plugin) Detect(root string) int {
	if _, err := os.Stat(filepath.Join(root, "composer.json")); err == nil {
		return 1_000_000
	}
	files, err := walk.Files(root, nil)
	if err != nil {
		return 0
	}
	n := 0
	for _, f := range files {
		if strings.HasSuffix(f, ".php") || lang.Shebang(root, f) == core.LangPHP {
			n++
		}
	}
	return n
}

// isPlatform is a Composer package that is PHP itself or an extension, not a dependency.
func isPlatform(name string) bool {
	return name == "php" || strings.HasPrefix(name, "ext-") || strings.HasPrefix(name, "lib-") || !strings.Contains(name, "/")
}

type composerDoc struct {
	Name       string                     `json:"name"`
	Require    map[string]json.RawMessage `json:"require"`
	RequireDev map[string]json.RawMessage `json:"require-dev"`
	Autoload   struct {
		PSR4 map[string]json.RawMessage `json:"psr-4"`
		PSR0 map[string]json.RawMessage `json:"psr-0"`
	} `json:"autoload"`
	AutoloadDev struct {
		PSR4 map[string]json.RawMessage `json:"psr-4"`
		PSR0 map[string]json.RawMessage `json:"psr-0"`
	} `json:"autoload-dev"`
}

// ownNamespaces are the PSR-4 namespaces of `autoload` and `autoload-dev` of each package, keyed by
// the package's name and folder: lang.Package has no field for them, and an import of the
// project's own namespace that no file answers is unresolved, not a dependency to port.
var ownNamespaces sync.Map

func namespaceKey(p lang.Package) string { return p.Name + "|" + p.Dir }

func psr4Namespaces(doc composerDoc) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range []map[string]json.RawMessage{doc.Autoload.PSR4, doc.Autoload.PSR0, doc.AutoloadDev.PSR4, doc.AutoloadDev.PSR0} {
		for ns := range m {
			if ns = strings.Trim(ns, "\\"); ns != "" && !seen[ns] {
				seen[ns] = true
				out = append(out, ns)
			}
		}
	}
	sort.Strings(out)
	return out
}

func names(m map[string]json.RawMessage) []string {
	var out []string
	for k := range m {
		if !isPlatform(k) {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// srcRoot is the first non-empty source folder of one autoload standard (PSR-4, else PSR-0).
func srcRoot(psr4 map[string]json.RawMessage) string {
	keys := make([]string, 0, len(psr4))
	for k := range psr4 {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		var one string
		var many []string
		if json.Unmarshal(psr4[k], &one) == nil {
			if d := strings.TrimRight(one, "/"); d != "" {
				return d
			}
		}
		if json.Unmarshal(psr4[k], &many) == nil {
			for _, m := range many {
				if d := strings.TrimRight(m, "/"); d != "" {
					return d
				}
			}
		}
	}
	return ""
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
		dir := ""
		if i := strings.LastIndex(rel, "/"); i >= 0 {
			dir = rel[:i]
		}
		switch {
		case name == "composer.json":
			data, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
			var doc composerDoc
			_ = json.Unmarshal([]byte(strings.TrimPrefix(string(data), "\uFEFF")), &doc)
			pkgName := doc.Name
			if pkgName == "" {
				pkgName = dir
				if dir == "" {
					pkgName = filepath.Base(root)
				}
			}
			src := dir
			s := srcRoot(doc.Autoload.PSR4)
			if s == "" {
				s = srcRoot(doc.Autoload.PSR0)
			}
			if s != "" {
				src = lang.Join(dir, s)
			}
			pkg := lang.Package{Name: pkgName, Dir: dir, SrcRoot: src, Deps: names(doc.Require), DevDeps: names(doc.RequireDev)}
			ownNamespaces.Store(namespaceKey(pkg), psr4Namespaces(doc))
			packages = append(packages, pkg)
		case strings.HasSuffix(name, ".php") || lang.Shebang(root, rel) == core.LangPHP:
			kind := lang.Source
			isTest := strings.HasSuffix(name, "Test.php") || strings.HasSuffix(name, "_test.php")
			for _, p := range strings.Split(rel, "/") {
				if p == "tests" || p == "test" || p == "Tests" || p == "spec" {
					isTest = true
				}
			}
			if isTest {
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
		src := ""
		if st, err := os.Stat(filepath.Join(root, "src")); err == nil && st.IsDir() {
			src = "src"
		}
		packages = append(packages, lang.Package{Name: filepath.Base(root), SrcRoot: src})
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

// includeTarget is the path a `require`/`include` names: `'x.php'` or `__DIR__ . '/x.php'`.
func includeTarget(arg *sitter.Node, s []byte) (string, bool) {
	literal := func(n *sitter.Node) (string, bool) {
		if n.Kind() != "string" && n.Kind() != "encapsed_string" {
			return "", false
		}
		t := strings.Trim(syntax.Text(n, s), `'"`)
		return t, !strings.Contains(t, "$")
	}
	if t, ok := literal(arg); ok {
		if strings.HasPrefix(t, "/") || strings.HasPrefix(t, ".") {
			return t, true
		}
		return "./" + t, true
	}
	if arg.Kind() == "binary_expression" {
		left, right := syntax.Field(arg, "left"), syntax.Field(arg, "right")
		if left != nil && right != nil && syntax.Text(left, s) == "__DIR__" {
			if t, ok := literal(right); ok {
				return "." + t, true
			}
		}
	}
	return "", false
}

var reflection = map[string]bool{
	"method_exists": true, "property_exists": true, "function_exists": true, "class_exists": true,
	"get_class": true, "get_object_vars": true, "call_user_func": true, "call_user_func_array": true,
	"is_callable": true, "func_get_args": true, "compact": true, "extract": true,
}

func (Plugin) Scan(path, text string) *lang.FileFacts { return scan(text) }

func scan(source string) *lang.FileFacts {
	facts := &lang.FileFacts{LOC: syntax.CodeLines(source, []string{"//", "#", "/*", "*", "*/"})}
	b := []byte(source)
	tree, err := syntax.Parse(syntax.PHP, b)
	if err != nil {
		return facts
	}
	defer tree.Close()
	root := tree.Root()
	if root.HasError() {
		facts.ParseErrors = 1
	}
	// The environment and the clock, by the names PHP reads them with (rust-anything's
	// `effects::scan_risks`).
	for i, l := range strings.Split(source, "\n") {
		code := lang.JoinCallParens(stripStrings(l))
		for _, list := range []struct {
			needles []string
			risk    risks.Risk
		}{
			{environmentReads, risks.SharedState},
			{clockAndRandom, risks.ClockAndRandom},
		} {
			for _, n := range list.needles {
				hay := code
				if strings.HasPrefix(n, "$") {
					hay = l
				}
				if callsName(hay, n) {
					facts.AddRisk(list.risk, i+1)
					break
				}
			}
		}
	}
	add := func(r risks.Risk, n *sitter.Node) { facts.AddRisk(r, syntax.Line(n)) }
	syntax.Walk(root, func(node *sitter.Node) bool {
		switch node.Kind() {
		case "require_expression", "require_once_expression", "include_expression", "include_once_expression":
			kids := syntax.NamedChildren(node)
			if len(kids) > 0 {
				if spec, ok := includeTarget(kids[0], b); ok {
					facts.Imports = append(facts.Imports, lang.Import{Specifier: spec})
					return true
				}
			}
			add(risks.DynamicCode, node)
		case "namespace_use_clause":
			name := syntax.Text(node, b)
			if n := node.NamedChild(0); n != nil {
				name = syntax.Text(n, b)
			}
			prefix := ""
			if p := node.Parent(); p != nil && p.Kind() == "namespace_use_group" {
				if d := p.Parent(); d != nil {
					for _, c := range syntax.NamedChildren(d) {
						if c.Kind() == "namespace_name" {
							prefix = syntax.Text(c, b) + "\\"
						}
					}
				}
			}
			facts.Imports = append(facts.Imports, lang.Import{Specifier: prefix + strings.TrimPrefix(name, "\\")})
		case "function_call_expression":
			callee := ""
			if f := syntax.Field(node, "function"); f != nil {
				callee = strings.TrimPrefix(syntax.Text(f, b), "\\")
			}
			switch {
			case callee == "eval" || callee == "create_function" || callee == "assert":
				add(risks.DynamicCode, node)
			case reflection[callee]:
				add(risks.Reflection, node)
			case strings.HasPrefix(callee, "preg_"):
				if callee == "preg_quote" || callee == "preg_last_error" || callee == "preg_last_error_msg" {
					break
				}
				var pattern *sitter.Node
				if args := syntax.Field(node, "arguments"); args != nil {
					kids := syntax.NamedChildren(args)
					// Check named argument `pattern: ...` in any position before falling back to positional 0 (#1973).
					for _, arg := range kids {
						if nm := syntax.Field(arg, "name"); nm != nil && syntax.Text(nm, b) == "pattern" {
							for _, c := range syntax.NamedChildren(arg) {
								if c.Id() != nm.Id() {
									pattern = c
									break
								}
							}
							break
						}
					}
					if pattern == nil && len(kids) > 0 {
						first := kids[0]
						if nm := syntax.Field(first, "name"); nm == nil {
							pattern = first.NamedChild(0)
						}
					}
				}
				switch {
				case pattern == nil || (pattern.Kind() != "string" && pattern.Kind() != "encapsed_string"):
					add(risks.DynamicRegex, node)
				case pattern.Kind() == "encapsed_string" && strings.Contains(syntax.Text(pattern, b), "$"):
					// Only double-quoted/encapsed strings interpolate `$`; single-quoted `'/^[a-z]+$/'` does not (#1973).
					add(risks.DynamicRegex, node)
				default:
					if body, ok := pcreBody(syntax.Text(pattern, b)); ok &&
						(risks.RegexNeedsFancy(body, "") || strings.Contains(body, "(?>") || strings.Contains(body, `\K`)) {
						add(risks.RegexSyntax, node)
					}
				}
			case oneOf(callee, "substr", "strpos", "strrpos", "strlen", "str_pad", "substr_replace", "mb_substr", "mb_strpos", "mb_strlen", "ucfirst", "strtoupper", "strtolower", "str_split", "wordwrap"):
				add(risks.StringOffsets, node)
			case oneOf(callee, "intdiv", "fmod"):
				add(risks.DivisionSemantics, node)
			case oneOf(callee, "json_encode", "json_decode", "serialize", "unserialize"):
				add(risks.JSON, node)
			case oneOf(callee, "pcntl_fork", "proc_open", "curl_multi_exec"):
				add(risks.Concurrency, node)
			case oneOf(callee, "class_alias", "runkit_function_redefine", "uopz_set_return"):
				add(risks.Monkeypatching, node)
			case oneOf(callee, "array_map", "array_filter", "array_walk", "array_reduce", "usort", "uasort", "uksort"):
				facts.Loops++
				add(risks.Callbacks, node)
			case oneOf(callee, "sort", "asort", "ksort", "array_unique", "array_keys", "array_values"):
				add(risks.OrderedCollections, node)
			}
		case "object_creation_expression":
			class := syntax.Text(node, b)
			switch {
			case strings.Contains(class, "Reflection"):
				add(risks.Reflection, node)
			case strings.Contains(class, "Fiber") || strings.Contains(class, "parallel\\"):
				add(risks.Concurrency, node)
			}
		case "dynamic_variable_name":
			add(risks.Reflection, node)
		case "method_declaration":
			if n := syntax.Field(node, "name"); n != nil && oneOf(syntax.Text(n, b), "__call", "__callStatic", "__get", "__set", "__isset", "__unset") {
				add(risks.Reflection, node)
			}
		case "class_declaration", "interface_declaration", "trait_declaration":
			for _, c := range syntax.NamedChildren(node) {
				if c.Kind() == "base_clause" {
					add(risks.ClassInheritance, node)
					break
				}
			}
		case "use_declaration":
			add(risks.ClassInheritance, node)
		case "binary_expression":
			switch operator(node, b) {
			case "/":
				add(risks.NumberSemantics, node)
			case "%":
				add(risks.DivisionSemantics, node)
			case "**", "<<", "*":
				add(risks.IntegerSemantics, node)
			case "==", "!=", "<>", "<=>":
				add(risks.DynamicTyping, node)
			}
		case "array_creation_expression":
			add(risks.OrderedCollections, node)
		case "throw_expression", "try_statement":
			add(risks.Exceptions, node)
		case "yield_expression":
			add(risks.Generators, node)
		case "anonymous_function", "anonymous_function_creation_expression", "arrow_function":
			add(risks.Callbacks, node)
		case "null":
			add(risks.NullReferences, node)
		case "foreach_statement", "for_statement", "while_statement", "do_statement":
			facts.Loops++
		}
		return true
	})
	return facts
}

func isPHPIdentByte(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c >= 0x80
}

// callsName is whether code holds needle where an identifier starts (`date(`, not `update(`) and,
// for superglobal variable names (`$_ENV`, `$_SERVER`, `$GLOBALS`), ends as a whole name (#1969, #1954).
func callsName(code, needle string) bool {
	for from := 0; ; {
		i := strings.Index(code[from:], needle)
		if i < 0 {
			return false
		}
		at := from + i
		from = at + 1
		if strings.HasPrefix(needle, "$") {
			if end := at + len(needle); end < len(code) && isPHPIdentByte(code[end]) {
				continue
			}
			return true
		}
		if at == 0 {
			return true
		}
		c := code[at-1]
		// A method reached through `->` or `::`, with or without blanks after it
		// (`$request-> date(`, `Calendar ::time(`), is not the global function (rust-anything #1397).
		before := strings.TrimRight(code[:at], " \t\r\n")
		member := strings.HasSuffix(before, "->") || strings.HasSuffix(before, "::")
		if !member && !(c == '_' || c == '$' || c == '>' || c == ':' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			return true
		}
	}
}

// environmentReads would hold this machine's value in a recording (rust-anything's
// `effects::environment` for PHP).
var environmentReads = []string{
	"getenv(", "$_ENV", "$_SERVER", "$GLOBALS",
	"getcwd(", "realpath(", "gethostname(", "sys_get_temp_dir(",
	"getmypid(", "getmyuid(", "getmygid(", "get_current_user(", "php_uname(",
	"posix_getpid(", "posix_getppid(", "posix_getuid(", "posix_geteuid(",
	"posix_getgid(", "posix_getgroups(", "posix_getlogin(", "posix_uname(",
	"date_default_timezone_get(",
	"memory_get_usage(", "memory_get_peak_usage(", "sys_getloadavg(",
}

// clockAndRandom give a different answer each call. A match starts at a name, so `date(` and
// `time(` miss `gmdate(` and `strtotime(`, which read now when given no timestamp or a relative
// string.
var clockAndRandom = []string{
	"time(", "date(", "rand(", "mt_rand(", "microtime(", "random_int(", "uniqid(",
	"shuffle(", "str_shuffle(", "array_rand(", "random_bytes(", "lcg_value(",
	"gmdate(", "idate(", "getdate(", "localtime(", "mktime(", "gmmktime(", "strtotime(",
	"gettimeofday(", "strftime(", "gmstrftime(", "openssl_random_pseudo_bytes(",
	"new DateTime(", "new \\DateTime(", "new DateTimeImmutable(", "new \\DateTimeImmutable(",
	"date_create(", "date_create_immutable(", "hrtime(",
	"new \\Random\\Randomizer(", "new Random\\Randomizer(", "new Randomizer(",
	"password_hash(",
}

func oneOf(s string, list ...string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func operator(node *sitter.Node, b []byte) string {
	if o := syntax.Field(node, "operator"); o != nil {
		return syntax.Text(o, b)
	}
	for _, c := range syntax.Children(node) {
		if !c.IsNamed() {
			return syntax.Text(c, b)
		}
	}
	return ""
}

// pcreBody is the pattern inside a PCRE string (`'/\w+/u'`, `"#a#i"`), without delimiters and flags.
func pcreBody(literal string) (string, bool) {
	s := strings.Trim(literal, `'"`)
	if s == "" {
		return "", false
	}
	open := []rune(s)[0]
	closing := open
	switch open {
	case '(':
		closing = ')'
	case '{':
		closing = '}'
	case '[':
		closing = ']'
	case '<':
		closing = '>'
	default:
		if open == '\\' || open == ' ' || (open >= '0' && open <= '9') || (open >= 'a' && open <= 'z') || (open >= 'A' && open <= 'Z') {
			return "", false
		}
	}
	end := strings.LastIndex(s, string(closing))
	if end <= 0 {
		return "", false
	}
	return s[len(string(open)):end], true
}

// namespacePackages are namespace roots of common Composer packages.
var namespacePackages = [][2]string{
	{"GuzzleHttp", "guzzlehttp/guzzle"}, {"Monolog", "monolog/monolog"}, {"Carbon", "nesbot/carbon"},
	{"Ramsey\\Uuid", "ramsey/uuid"}, {"Illuminate", "laravel/framework"}, {"Doctrine\\ORM", "doctrine/orm"},
	{"Doctrine\\DBAL", "doctrine/dbal"}, {"Twig", "twig/twig"}, {"League\\CommonMark", "league/commonmark"},
	{"League\\Csv", "league/csv"}, {"League\\Flysystem", "league/flysystem"}, {"Dotenv", "vlucas/phpdotenv"},
	{"Firebase\\JWT", "firebase/php-jwt"}, {"Predis", "predis/predis"}, {"Slim", "slim/slim"},
	{"PHPUnit", "phpunit/phpunit"}, {"Psr\\Log", "psr/log"}, {"Psr\\Http\\Message", "psr/http-message"},
	{"Respect\\Validation", "respect/validation"}, {"Brick\\Math", "brick/math"},
}

// packageOf is the Composer package a namespace belongs to.
func packageOf(spec string) string {
	if rest, ok := strings.CutPrefix(spec, "Symfony\\Component\\"); ok {
		component, _, _ := strings.Cut(rest, "\\")
		var kebab strings.Builder
		for i, c := range component {
			if c >= 'A' && c <= 'Z' {
				if i > 0 {
					kebab.WriteByte('-')
				}
				kebab.WriteRune(c + ('a' - 'A'))
			} else {
				kebab.WriteRune(c)
			}
		}
		return "symfony/" + kebab.String()
	}
	for _, np := range namespacePackages {
		if spec == np[0] || strings.HasPrefix(spec, np[0]+"\\") {
			return np[1]
		}
	}
	first, _, _ := strings.Cut(spec, "\\")
	return first
}

func (Plugin) Resolve(from, spec string, ix *lang.Index) lang.Resolution {
	if strings.HasPrefix(spec, "./") || strings.HasPrefix(spec, "../") || strings.HasSuffix(spec, ".php") {
		dir := lang.Dir(from)
		if p, ok := lang.Normalize(lang.Join(dir, strings.TrimPrefix(spec, "./"))); ok {
			if i, ok := ix.Files[p]; ok {
				return lang.Resolution{Kind: lang.ToFile, File: i}
			}
		}
		return lang.Resolution{Kind: lang.Unresolved}
	}
	// PSR-4: `App\Text\Slug` is `<src>/Text/Slug.php` for the `App\` prefix; the prefix is not
	// known here, so each tail of the namespace is tried under each package's source root.
	var parts []string
	for _, p := range strings.Split(spec, "\\") {
		if p != "" {
			parts = append(parts, p)
		}
	}
	for _, p := range ix.Workspace.Packages {
		// A namespace that no autoload prefix of the package covers cannot be one of its files:
		// `GuzzleHttp\Client` is not `src/Client.php` of a package that autoloads only `App\`.
		if own, _ := ownNamespaces.Load(namespaceKey(p)); len(parts) > 1 && own != nil && len(own.([]string)) > 0 && !coveredBy(own.([]string), spec) {
			continue
		}
		for skip := range parts {
			candidate := lang.Join(p.SrcRoot, strings.Join(parts[skip:], "/")+".php")
			if i, ok := ix.Files[candidate]; ok {
				return lang.Resolution{Kind: lang.ToFile, File: i}
			}
		}
	}
	bare := strings.TrimPrefix(spec, "\\")
	for _, p := range ix.Workspace.Packages {
		if v, ok := ownNamespaces.Load(namespaceKey(p)); ok {
			for _, ns := range v.([]string) {
				if bare == ns || strings.HasPrefix(bare, ns+"\\") {
					return lang.Resolution{Kind: lang.Unresolved}
				}
			}
		}
	}
	if len(parts) <= 1 {
		return lang.Resolution{Kind: lang.ToPlatform}
	}
	return lang.Resolution{Kind: lang.ToExternal, Name: packageOf(spec)}
}

func coveredBy(namespaces []string, spec string) bool {
	bare := strings.TrimPrefix(spec, "\\")
	for _, ns := range namespaces {
		if strings.HasPrefix(bare, ns+"\\") {
			return true
		}
	}
	return false
}

func (Plugin) Lookup(dep string) (modules.Match, bool) { return modules.Find("php", dep) }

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
		if st, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err == nil && !st.IsDir() && strings.HasSuffix(rel, ".php") {
			files = []string{rel}
		}
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no unit or source file `%s`", unit)
	}
	var all []lang.Fn
	var decls []Decl
	for _, f := range files {
		data, err := lang.ReadSource(filepath.Join(root, filepath.FromSlash(f)))
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", f, err)
		}
		fns, d := Read(f, data)
		all, decls = append(all, fns...), append(decls, d...)
	}
	QualifyClashing(all, decls)
	plan := lang.NewPlanner(files)
	plan.AddFile(all, nil, nil, false)
	return plan.Finish(true, nil), nil
}
