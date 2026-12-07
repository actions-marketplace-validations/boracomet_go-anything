package java

// Spring MVC's routes: every method of a @RestController or @Controller class annotated with
// @RequestMapping, @GetMapping, @PostMapping, @PutMapping, @PatchMapping or @DeleteMapping, under
// the class's own @RequestMapping. A path that is not a string literal (a constant, a property
// placeholder), mappings declared where Spring serves them through another class (an interface,
// a base class) and functional routes (RouterFunction) are unenumerated route sites. The
// servlet's context path (server.servlet.context-path) is not in the code: internal/spring reads
// it from the application's properties.

import (
	"fmt"
	"sort"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/syntax"
)

type routes struct{}

func (routes) Name() string                   { return "java-spring-routes" }
func (routes) Lang() core.Lang                { return core.LangJava }
func (routes) Families() []obligations.Family { return []obligations.Family{obligations.Route} }

func init() { obligations.RegisterDetector(routes{}) }

// verbMappings are the composed mapping annotations and the method each one maps.
var verbMappings = map[string]string{
	"GetMapping": "GET", "PostMapping": "POST", "PutMapping": "PUT", "PatchMapping": "PATCH", "DeleteMapping": "DELETE",
}

// controllerAnnotations make a class a Spring MVC controller.
var controllerAnnotations = []string{"RestController", "Controller"}

// narrowing are the mapping attributes that narrow which requests to a path a handler takes:
// another handler may answer the same path when they do not match.
var narrowing = []string{"params", "headers", "consumes", "produces"}

func (routes) Detect(f *obligations.File) obligations.Surface {
	var s obligations.Surface
	text := string(f.Source)
	if !strings.Contains(text, "Mapping") && !strings.Contains(text, "RouterFunction") {
		return s
	}
	tree, why := parsed(f)
	if tree == nil {
		s.Unresolved = append(s.Unresolved, obligations.UnresolvedInFile{Family: obligations.Route, Line: 1, Reason: why})
		return s
	}
	if tree.HasError() {
		s.Unresolved = append(s.Unresolved, obligations.UnresolvedInFile{Family: obligations.Route, Line: 1, Reason: "the file has syntax errors: routes in it may be missing"})
	}
	r := &routeReader{src: f.Source, s: &s}
	syntax.Walk(tree.Root(), func(n *sitter.Node) bool {
		switch n.Kind() {
		case "class_declaration", "interface_declaration", "record_declaration", "enum_declaration":
			r.class(n)
		case "method_invocation":
			// RouterFunctions.route().GET("/x", handler)...: Spring's functional endpoints.
			if obj := n.ChildByFieldName("object"); obj != nil && simpleName(obj, f.Source) == "RouterFunctions" {
				r.recognise()
				r.site(n, "functional routes (RouterFunctions) are not read: list them by hand or port them as they are")
			}
		}
		return true
	})
	return s
}

type routeReader struct {
	src  []byte
	s    *obligations.Surface
	seen bool
}

func (r *routeReader) site(n *sitter.Node, format string, a ...any) {
	r.s.Unresolved = append(r.s.Unresolved, obligations.UnresolvedInFile{Family: obligations.Route, Line: syntax.Line(n), Reason: fmt.Sprintf(format, a...)})
}

func (r *routeReader) recognise() {
	if !r.seen {
		r.seen = true
		r.s.Recognised = append(r.s.Recognised, obligations.Recognised{Family: obligations.Route, Name: "spring-mvc"})
	}
}

// class reads the handler methods of one class (its nested classes are read on their own: Spring
// does not give them the outer class's prefix).
func (r *routeReader) class(n *sitter.Node) {
	name := syntax.Text(n.ChildByFieldName("name"), r.src)
	anns := annotations(n, r.src)
	isController := false
	for _, c := range controllerAnnotations {
		if _, ok := find(anns, c); ok {
			isController = true
		}
	}
	prefixes := []string{""}
	if m, ok := find(anns, "RequestMapping"); ok {
		r.recognise()
		paths, ok := mappingPaths(m, r.src)
		if !ok {
			r.site(m.node, "the @RequestMapping path of %s is not a string literal: every route of the class is unread", name)
			return
		}
		if len(paths) > 0 {
			prefixes = paths
		}
		if _, ok := m.pairs["method"]; ok {
			r.site(m.node, "@RequestMapping on %s narrows the methods of every route of the class: check each route's method by hand", name)
		}
	}
	body := n.ChildByFieldName("body")
	if body == nil {
		return
	}
	for _, m := range syntax.NamedChildren(body) {
		if m.Kind() != "method_declaration" {
			continue
		}
		manns := annotations(m, r.src)
		mapping, verbs, ok := methodMapping(manns)
		if !ok {
			continue
		}
		r.recognise()
		method := syntax.Text(m.ChildByFieldName("name"), r.src)
		if !isController {
			kind := "a class"
			if n.Kind() == "interface_declaration" {
				kind = "an interface"
			}
			r.site(mapping.node, "%s.%s is mapped in %s that is not a @RestController or @Controller: Spring serves it through the controllers that implement or extend %s, under their prefix", name, method, kind, name)
			continue
		}
		paths, ok := mappingPaths(mapping, r.src)
		if !ok {
			r.site(mapping.node, "the path of %s.%s is not a string literal", name, method)
			continue
		}
		if len(paths) == 0 {
			paths = []string{""}
		}
		if verbs == nil {
			list, ok := requestMethods(mapping.pairs["method"], r.src)
			if !ok {
				r.site(mapping.node, "the method of %s.%s is not a RequestMethod constant", name, method)
				continue
			}
			verbs = list
			if len(verbs) == 0 {
				verbs = []string{"ANY"}
			}
		}
		detail := name + "." + method
		var narrowed []string
		for _, k := range narrowing {
			if _, ok := mapping.pairs[k]; ok {
				narrowed = append(narrowed, k)
			}
		}
		if len(narrowed) > 0 {
			detail += " (only when its " + strings.Join(narrowed, ", ") + " match)"
		}
		for _, prefix := range prefixes {
			for _, p := range paths {
				full := joinPath(prefix, p)
				if strings.Contains(full, "${") {
					r.site(mapping.node, "the path of %s.%s has a property placeholder (%s): its value is configuration", name, method, full)
					continue
				}
				for _, v := range verbs {
					r.s.Found = append(r.s.Found, obligations.Found{Family: obligations.Route, Name: v + " " + full, Line: syntax.Line(m), Detail: detail})
				}
			}
		}
	}
}

// methodMapping is the mapping annotation of a method and the verbs it fixes (nil for
// @RequestMapping, whose `method` says). ok is false when the method is not a handler.
func methodMapping(anns []annotation) (annotation, []string, bool) {
	for _, a := range anns {
		if v, ok := verbMappings[a.name]; ok {
			return a, []string{v}, true
		}
		if a.name == "RequestMapping" {
			return a, nil, true
		}
	}
	return annotation{}, nil, false
}

// mappingPaths are the paths of a mapping annotation: its value, `value` or `path`. An empty
// list is a mapping with no path (the class prefix alone).
func mappingPaths(a annotation, src []byte) ([]string, bool) {
	n := a.value
	if n == nil {
		n = a.pairs["value"]
	}
	if n == nil {
		n = a.pairs["path"]
	}
	return stringValues(n, src)
}

// requestMethods reads `method = RequestMethod.POST` or `{RequestMethod.GET, RequestMethod.HEAD}`.
func requestMethods(n *sitter.Node, src []byte) ([]string, bool) {
	if n == nil {
		return nil, true
	}
	items := []*sitter.Node{n}
	if n.Kind() == "element_value_array_initializer" {
		items = syntax.NamedChildren(n)
	}
	var out []string
	for _, it := range items {
		switch it.Kind() {
		case "line_comment", "block_comment":
			continue
		case "field_access", "identifier", "scoped_identifier":
			v := simpleName(it, src)
			switch v {
			case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "TRACE":
				out = append(out, v)
			default:
				return nil, false
			}
		default:
			return nil, false
		}
	}
	sort.Strings(out)
	return out, true
}

// joinPath joins a class prefix and a method path as Spring does: each part gets a leading `/`,
// and an empty result is `/`.
func joinPath(prefix, p string) string {
	clean := func(s string) string {
		s = strings.TrimSpace(s)
		if s != "" && !strings.HasPrefix(s, "/") {
			s = "/" + s
		}
		return s
	}
	out := clean(prefix)
	if p := clean(p); p != "" {
		out = strings.TrimSuffix(out, "/") + p
	}
	if out == "" {
		out = "/"
	}
	return out
}
