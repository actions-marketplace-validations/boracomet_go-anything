package evidence

// The routes and the port, bound to the HTTP cases.
//
// A case is a method, a path without a query and a response status. A route is bound only when
// it is the only one that can answer the request. The rules, as they are:
//
//   - Only a 2xx response counts: a 3xx, a 4xx or a 5xx can come from another handler. The cases
//     set aside for this reason are cited in the note.
//   - The link is strict (same case, same trailing slash), but competition is judged broadly:
//     another route that would fit ignoring case and the trailing slash prevents the link. A
//     route relative to an unread mount prefix, `USE` and a form that cannot be evaluated are
//     competitors too.
//   - If the registry counts unread route sites, a route with a parameter is never bound
//     automatically. A fully literal route can still be bound.
//   - `WEBSOCKET` does not answer an ordinary HTTP request: it binds nothing.

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/obligations"
)

// allMethods fit any request.
var allMethods = []string{"ALL", "ANY", "USE", "*"}

// relative is the detail of a route declared under a mount prefix that was not read.
const relative = "relative to a mount prefix"

type segKind int

const (
	segLiteral segKind = iota
	// segParam takes a non-empty segment that satisfies the converter.
	segParam
	// segWild is a form the rule cannot evaluate: it may fit any segment.
	segWild
)

type conv int

const (
	convAny conv = iota
	convInt
	convSlug
	convUUID
	convFloat
)

type seg struct {
	kind    segKind
	literal string
	conv    conv
}

type route struct {
	id     string
	method string
	segs   []seg
	// tail: the path also fits what extends it (trailing wildcard, `USE`).
	tail bool
	// unlinkable: why the route is never bound automatically ("" when it can be).
	unlinkable string
	// ignored: `WEBSOCKET`, which does not answer an ordinary HTTP request.
	ignored bool
}

type fitResult int

const (
	fitNo fitResult = iota
	fitYes
	fitMaybe
)

type routesIndex struct {
	routes []route
	// unread is how many route sites the registry could not read.
	unread    int
	links     map[string]set
	ambiguous map[string]set
	// blocked: the cases that would have bound the route without the unread sites.
	blocked map[string]set
	// discarded: the cases set aside because their response is not 2xx.
	discarded map[string]set
	requests  []string
	port      string // "" when PORT chooses the port, else why not
	closed    string
}

var (
	paramColon = regexp.MustCompile(`:([A-Za-z_]\w*)\??`)
	paramAngle = regexp.MustCompile(`<(?:[A-Za-z_]\w*:)?([A-Za-z_]\w*)>`)
	paramBrace = regexp.MustCompile(`\{([A-Za-z_]\w*)(?::[^}]*)?\}`)
)

func newRoutesIndex(ledger *obligations.Ledger, requests []RecordedRequest, config *app.Config) *routesIndex {
	var routes []route
	for _, o := range ledger.Obligations {
		if o.Family == obligations.Route {
			routes = append(routes, routeOf(o))
		}
	}
	unread := 0
	for _, u := range ledger.Unresolved {
		if u.Family == obligations.Route {
			unread++
		}
	}
	x := routesFrom(routes, unread, requests, config)
	x.closed = routesClosedReason(ledger, unread)
	return x
}

func routesFrom(routes []route, unread int, requests []RecordedRequest, config *app.Config) *routesIndex {
	x := &routesIndex{
		routes: routes, unread: unread,
		links: map[string]set{}, ambiguous: map[string]set{}, blocked: map[string]set{}, discarded: map[string]set{},
	}
	add := func(m map[string]set, id, ref string) {
		if m[id] == nil {
			m[id] = set{}
		}
		m[id][ref] = true
	}
	for _, r := range requests {
		ref := "http:" + r.Name
		p := place(routes, unread, r.Method, r.Path, r.Status)
		switch p.kind {
		case placeSkipped:
			continue
		case placeDiscarded:
			for _, id := range p.ids {
				add(x.discarded, id, ref)
			}
		case placeLinked:
			add(x.links, p.ids[0], ref)
		case placeBlocked:
			add(x.blocked, p.ids[0], ref)
		case placeAmbiguous:
			for _, id := range p.ids {
				add(x.ambiguous, id, ref)
			}
		}
	}
	for _, r := range requests {
		x.requests = append(x.requests, "http:"+r.Name)
	}
	x.port = portFacts(requests, config)
	return x
}

func (x *routesIndex) route(o obligations.Obligation) Verdict {
	candidate := strPtr(routeCandidate(o))
	var r *route
	for i := range x.routes {
		if x.routes[i].id == o.ID {
			r = &x.routes[i]
			break
		}
	}
	if r == nil {
		return Uncovered("not a route the ledger lists", candidate)
	}
	if r.unlinkable != "" {
		return Uncovered(r.unlinkable+": bind a case", candidate)
	}
	if cases, ok := x.links[r.id]; ok {
		return Matched("http-route", cases)
	}
	var note string
	if len(x.requests) == 0 {
		note = "no recorded HTTP case"
	} else if cases, ok := x.blocked[r.id]; ok {
		note = fmt.Sprintf("%d route sites were not read; one of them may answer this request (%s): bind the case explicitly", x.unread, Cite(cases))
	} else if cases, ok := x.ambiguous[r.id]; ok {
		note = fmt.Sprintf("%s also fit another route (or one the rule cannot evaluate): bind a case", Cite(cases))
	} else if cases, ok := x.discarded[r.id]; ok {
		note = fmt.Sprintf("no recorded request answered by `%s` with a 2xx response; not counted for their status: %s", o.Name, Cite(cases))
	} else {
		note = fmt.Sprintf("no recorded request answered by `%s` with a 2xx response", o.Name)
	}
	return Uncovered(note, candidate)
}

// explains: does the registry explain a request that no case records? The route's id, or the
// reason it does not ("" id). `target` may carry a query.
func (x *routesIndex) explains(method, target string) (string, string) {
	if x.closed != "" {
		return "", x.closed
	}
	if x.unread > 0 {
		return "", fmt.Sprintf("%d route sites were not read", x.unread)
	}
	path := target
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	p := place(x.routes, x.unread, method, path, 200)
	switch p.kind {
	case placeLinked:
		return p.ids[0], ""
	case placeBlocked:
		return "", "a route site was not read"
	case placeAmbiguous:
		return "", "no single route answers it (or one the rule cannot evaluate may)"
	}
	return "", "the path is not one the rule can read"
}

// port: `env:PORT`, the variable that chooses the listening port.
func (x *routesIndex) portVerdict(o obligations.Obligation) Verdict {
	if x.port == "" {
		cases := set{}
		for _, r := range x.requests {
			cases[r] = true
		}
		return Matched("http-port", cases)
	}
	return Uncovered(fmt.Sprintf("%s: %s", o.Name, x.port), strPtr(`{"method":"GET","path":"/"}`))
}

func routesClosedReason(ledger *obligations.Ledger, unread int) string {
	for _, f := range ledger.Families {
		if f.Family != obligations.Route {
			continue
		}
		if f.Completeness.IsOpen() {
			return "the route family is " + f.Completeness.Label()
		}
		if unread > 0 {
			return fmt.Sprintf("%d route sites were not read", unread)
		}
		return ""
	}
	return "the ledger has no route family"
}

// httpConfig is what the evidence reads of the `http` section of the recording configuration.
type httpConfig struct {
	Port *int     `json:"port"`
	Args []string `json:"args"`
}

// portFacts: the port is chosen by `PORT` when HTTP cases exist, the start takes a free port
// (`http.port` absent) and the command does not receive it through `{port}`.
func portFacts(requests []RecordedRequest, config *app.Config) string {
	if len(requests) == 0 {
		return "no recorded HTTP case"
	}
	if config == nil {
		return "no readable " + CasesDir + "/" + ConfigFile
	}
	if !config.IsServer() {
		return "the recording has no `http` section"
	}
	var h httpConfig
	_ = json.Unmarshal(config.HTTP, &h)
	if h.Port != nil {
		return "the recording fixes the port (`http.port`), so PORT does not choose it"
	}
	for _, w := range append(slices.Clone(config.Run), h.Args...) {
		if strings.Contains(w, "{port}") {
			return "the command receives the port as `{port}`, not through PORT"
		}
	}
	return ""
}

type placeKind int

const (
	// placeSkipped: no absolute path, the request is judged against nothing.
	placeSkipped placeKind = iota
	// placeDiscarded: a non-2xx response; ids are the routes that could have received it.
	placeDiscarded
	// placeLinked: the only route that answers it, without reservation.
	placeLinked
	// placeBlocked: the only route, but an unread site may also answer it.
	placeBlocked
	// placeAmbiguous: several routes (or a route and a competitor).
	placeAmbiguous
)

type placement struct {
	kind placeKind
	ids  []string
}

// place is where the rule files a request: the only function that judges a request against
// the routes.
func place(routes []route, unread int, method, path string, status int) placement {
	rest, ok := strings.CutPrefix(path, "/")
	if !ok {
		return placement{kind: placeSkipped}
	}
	parts := strings.Split(rest, "/")
	method = strings.ToUpper(method)
	var candidates []*route
	for i := range routes {
		if !routes[i].ignored && methodFits(routes[i].method, method) {
			candidates = append(candidates, &routes[i])
		}
	}
	if status < 200 || status >= 300 {
		ids := []string{}
		for _, r := range candidates {
			if fit(r, parts, false) != fitNo {
				ids = append(ids, r.id)
			}
		}
		return placement{kind: placeDiscarded, ids: ids}
	}
	broad := broadParts(parts)
	var exact []*route
	competitors := 0
	for _, r := range candidates {
		if fit(r, parts, false) == fitYes && r.unlinkable == "" {
			exact = append(exact, r)
		}
		if fit(r, broad, true) != fitNo {
			competitors++
		}
	}
	if len(exact) == 1 && competitors == 1 {
		only := exact[0]
		if unread > 0 && slices.ContainsFunc(only.segs, func(s seg) bool { return s.kind == segParam }) {
			return placement{kind: placeBlocked, ids: []string{only.id}}
		}
		return placement{kind: placeLinked, ids: []string{only.id}}
	}
	ids := []string{}
	for _, r := range exact {
		ids = append(ids, r.id)
	}
	return placement{kind: placeAmbiguous, ids: ids}
}

func methodFits(route, request string) bool {
	return slices.Contains(allMethods, route) || route == request
}

// broadParts is the segments of a request read broadly: no trailing slash, lowercase.
func broadParts(parts []string) []string {
	out := make([]string, len(parts))
	for i, p := range parts {
		out[i] = asciiLower(p)
	}
	for len(out) > 1 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}

func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

// fit: does the route answer these segments? With `broad`, case and the trailing slash are
// ignored: that is the read that finds competitors, not the one that binds.
func fit(r *route, parts []string, broad bool) fitResult {
	segs := r.segs
	if broad {
		for len(segs) > 1 && segs[len(segs)-1].kind == segLiteral && segs[len(segs)-1].literal == "" {
			segs = segs[:len(segs)-1]
		}
	}
	wild := slices.ContainsFunc(segs, func(s seg) bool { return s.kind == segWild })
	// An unevaluated segment may be optional: the request may lack it.
	minLen := len(segs)
	if wild && minLen > 0 {
		minLen--
	}
	if len(parts) < minLen || (!r.tail && len(parts) > len(segs)) {
		return fitNo
	}
	for i := 0; i < len(segs) && i < len(parts); i++ {
		s, part := segs[i], parts[i]
		switch s.kind {
		case segLiteral:
			if !(s.literal == part || (broad && asciiLower(s.literal) == asciiLower(part))) {
				return fitNo
			}
		case segParam:
			if !convFits(s.conv, part) {
				return fitNo
			}
		}
	}
	if wild || r.tail {
		return fitMaybe
	}
	return fitYes
}

func convFits(c conv, part string) bool {
	if part == "" {
		return false
	}
	switch c {
	case convInt:
		return allBytes(part, isDigit)
	case convFloat:
		a, b, ok := strings.Cut(part, ".")
		return ok && digits(a) && digits(b)
	case convSlug:
		for _, piece := range strings.Split(part, "-") {
			if piece == "" || !allBytes(piece, func(b byte) bool { return ('a' <= b && b <= 'z') || isDigit(b) }) {
				return false
			}
		}
		return true
	case convUUID:
		groups := strings.Split(part, "-")
		if len(groups) != 5 {
			return false
		}
		for i, n := range []int{8, 4, 4, 4, 12} {
			if len(groups[i]) != n || !allBytes(groups[i], isHex) {
				return false
			}
		}
		return true
	}
	return true
}

func isDigit(b byte) bool { return '0' <= b && b <= '9' }
func isHex(b byte) bool {
	return isDigit(b) || ('a' <= b && b <= 'f') || ('A' <= b && b <= 'F')
}

func allBytes(s string, f func(byte) bool) bool {
	for i := 0; i < len(s); i++ {
		if !f(s[i]) {
			return false
		}
	}
	return true
}

func digits(s string) bool { return s != "" && allBytes(s, isDigit) }

// routeOf is the route of an obligation: `METHOD /path`.
func routeOf(o obligations.Obligation) route {
	method, path, ok := strings.Cut(o.Name, " ")
	if !ok {
		method, path = "", o.Name
	}
	method = strings.ToUpper(method)
	r := route{id: o.ID, method: method}
	note := func(why string) {
		if r.unlinkable == "" {
			r.unlinkable = why
		}
	}
	if o.Detail != nil && strings.Contains(*o.Detail, relative) {
		note("declared under a mount prefix that was not read")
	}
	if method == "" || !strings.HasPrefix(path, "/") {
		note("the route has no absolute path the rule can read")
	}
	r.ignored = method == "WEBSOCKET"
	r.tail = method == "USE"
	if method == "USE" {
		note("middleware mounted on a prefix answers requests below it")
	}
	for _, part := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		s, wild, why := segment(part)
		if why != "" {
			note(why)
		}
		r.tail = r.tail || wild
		r.segs = append(r.segs, s)
	}
	return r
}

func isName(s string) bool {
	return s != "" && allBytes(s, func(b byte) bool {
		return ('a' <= b && b <= 'z') || ('A' <= b && b <= 'Z') || isDigit(b) || b == '_'
	})
}

func convOf(c string) (conv, bool) {
	switch c {
	case "", "str", "string":
		return convAny, true
	case "int", "integer":
		return convInt, true
	case "slug":
		return convSlug, true
	case "uuid":
		return convUUID, true
	case "float":
		return convFloat, true
	}
	return 0, false
}

// segment reads a path segment: what it is, whether it can also cover what follows, why it
// cannot be evaluated.
func segment(part string) (seg, bool, string) {
	unknown := func(why string) (seg, bool, string) { return seg{kind: segWild}, true, why }
	if part == "" {
		return seg{kind: segLiteral}, false, ""
	}
	if n, ok := strings.CutPrefix(part, ":"); ok {
		if isName(n) {
			return seg{kind: segParam, conv: convAny}, false, ""
		}
		return unknown(fmt.Sprintf("`%s` is a parameter form the rule does not read", part))
	}
	for _, oc := range [][2]string{{"<", ">"}, {"{", "}"}} {
		if strings.HasPrefix(part, oc[0]) && strings.HasSuffix(part, oc[1]) && len(part) >= 2 {
			inner := part[1 : len(part)-1]
			c, n := "", inner
			if a, b, ok := strings.Cut(inner, ":"); ok {
				if oc[0] == "<" {
					c, n = a, b
				} else {
					c, n = b, a
				}
			}
			if cv, ok := convOf(c); ok && isName(n) {
				return seg{kind: segParam, conv: cv}, false, ""
			}
			return unknown(fmt.Sprintf("`%s` has a converter or a form the rule does not read", part))
		}
	}
	if strings.ContainsAny(part, `:<>{}*?()[]+\^$|`) {
		return unknown(fmt.Sprintf("`%s` is a segment form the rule does not read", part))
	}
	return seg{kind: segLiteral, literal: part}, false, ""
}

// routeCandidate is the request of a candidate case: parameters become `<name>`.
func routeCandidate(o obligations.Obligation) string {
	method, path, ok := strings.Cut(o.Name, " ")
	if !ok {
		method, path = "GET", o.Name
	}
	if slices.Contains(allMethods, method) || method == "WEBSOCKET" {
		method = "GET"
	}
	path = paramBrace.ReplaceAllString(path, "<$1>")
	path = paramAngle.ReplaceAllString(path, "<$1>")
	path = paramColon.ReplaceAllString(path, "<$1>")
	return `{"method":` + jstr(method) + `,"path":` + jstr(path) + `}`
}
