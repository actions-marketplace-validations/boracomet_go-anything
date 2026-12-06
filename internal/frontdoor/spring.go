package frontdoor

// The Spring front door (`app front-door --spring`): go/app is a plain Go server on the standard
// library whose http.ServeMux answers the routes ported to Go (routes/routes.go), and whose
// fallback, routes/original.go, hands every request the mux has no pattern for to the original
// Spring Boot jar, started beside it as the HTTP front door starts it. The original/ package is
// the HTTP front door's, so fallbacks are counted and journaled the same way, and `app lift`
// refuses while any recorded case still falls back.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/spring"

	// The Spring route detector lists the routes to port in routes/routes.go.
	_ "github.com/boracomet/go-anything/internal/obligations/java"
)

// Spring is the kind of a front door for a Spring Boot app: a net/http server on the standard
// library.
const Spring Kind = "spring"

// IsSpring says the front door is the net/http front door of a Spring Boot app.
func (s *State) IsSpring() bool { return s.Kind == Spring }

// IsFramework says the front door is a framework's (Laravel Go, Spring): its routes are ported
// in go/app itself, not wired from units.
func (s *State) IsFramework() bool { return s.IsLaravelGo() || s.IsSpring() }

// springFiles are the files of a Spring front door for a recorded server, after .gitignore and
// go.mod.
func springFiles(repo, module string, config *app.Config, readySecs uint64, ready string, inRoot bool) ([]genFile, []string) {
	var notes []string
	var pending []obligations.Obligation
	contextPath := ""
	if a := spring.Detect(repo); a == nil {
		notes = append(notes, "not a Spring Boot app (no build that uses Spring Boot, or no @SpringBootApplication class): routes/routes.go starts empty")
	} else {
		contextPath = a.ContextPath
		if a.Reactive {
			notes = append(notes, "this is a WebFlux app: its routes are listed, but the reactive stack is out of scope; port them as plain net/http handlers")
		}
		if ledger, err := obligations.Build(repo, obligations.Options{Lang: core.LangJava}); err != nil {
			notes = append(notes, "the routes to port could not be listed: "+err.Error())
		} else {
			pending = ledger.Of(obligations.Route)
			if r := ledger.Family(obligations.Route); r.Reason != nil && r.Completeness.IsOpen() {
				notes = append(notes, "the route list is "+r.Completeness.Label()+": "+*r.Reason)
			}
		}
	}
	files := []genFile{
		{"main.go", strings.ReplaceAll(springMainGo, "MODULE", module)},
		{"routes/routes.go", springRoutesGo(pending, contextPath)},
		{"routes/serve.go", springServeGo},
		{"routes/original.go", springOriginalGo},
		{"original/original.go", httpOriginalGo(config.Run, inRoot, readySecs, ready)},
		{"original/proc_unix.go", procUnixGo},
		{"original/proc_other.go", procOtherGo},
		{"original/journal.go", journalGo},
		{"AGENTS.md", springAgentsMd(config.Name, contextPath)},
	}
	return files, notes
}

var (
	springRegexVar   = regexp.MustCompile(`\{(\w+):[^{}]*(?:\{[^{}]*\}[^{}]*)*\}`)
	springCatchAll   = regexp.MustCompile(`\{\*(\w+)\}`)
	springWildcard   = regexp.MustCompile(`(^|/)\*\*$`)
	springSegment    = regexp.MustCompile(`(^|/)\*(/|$)`)
	goPatternIllegal = regexp.MustCompile(`[^/]\{|\}[^/]`)
)

// GoPattern is a Spring route (`GET /api/notes/{id}`) as an http.ServeMux pattern (Go 1.22),
// with the checks Go's pattern cannot make: `{id:\d+}` becomes `{id}` and its regexp a check for
// the handler, `{*rest}` and a trailing `**` become `{rest...}`, `*` a named segment. `ANY` is no
// method at all. ok is false when the path has a form Go's patterns cannot hold (a variable
// beside literal text in one segment): that route is ported by hand.
func GoPattern(route string) (pattern string, checks []string, ok bool) {
	method, path, found := strings.Cut(route, " ")
	if !found {
		method, path = "ANY", route
	}
	for _, m := range springRegexVar.FindAllStringSubmatch(path, -1) {
		re := strings.TrimPrefix(m[0][len(m[1])+1:len(m[0])-1], ":")
		checks = append(checks, fmt.Sprintf("%s matches %s", m[1], re))
	}
	path = springRegexVar.ReplaceAllString(path, "{$1}")
	path = springCatchAll.ReplaceAllString(path, "{$1...}")
	path = springWildcard.ReplaceAllString(path, "${1}{rest...}")
	n := 0
	for springSegment.MatchString(path) {
		n++
		path = springSegment.ReplaceAllString(path, fmt.Sprintf("${1}{segment%d}${2}", n))
	}
	if strings.Contains(path, "*") || goPatternIllegal.MatchString(path) || strings.Contains(path, "...}/") {
		return "", nil, false
	}
	if method == "ANY" {
		return path, checks, true
	}
	return method + " " + path, checks, true
}

func springRoutesGo(pending []obligations.Obligation, contextPath string) string {
	var b strings.Builder
	b.WriteString("package routes\n\nimport \"net/http\"\n\n")
	fmt.Fprintf(&b, "// Register registers the routes of the Spring app ported to Go. A route registered here answers\n// in Go; every request the mux has no pattern for still goes to the original jar\n// (routes/original.go). Port one route at a time: a handler, a line here, then\n// `%s app replay . --build go/app/bin/<binary>` until it passes with that route answered in Go.\n", core.Name)
	if contextPath != "" {
		fmt.Fprintf(&b, "//\n// The app is served under its context path %s (server.servlet.context-path): the paths below\n// include it.\n", contextPath)
	}
	b.WriteString("func Register(mux *http.ServeMux) {\n")
	list := append([]obligations.Obligation(nil), pending...)
	sort.SliceStable(list, func(i, j int) bool {
		_, pi, _ := strings.Cut(list[i].Name, " ")
		_, pj, _ := strings.Cut(list[j].Name, " ")
		if pi != pj {
			return pi < pj
		}
		return list[i].Name < list[j].Name
	})
	if len(list) > 0 {
		fmt.Fprintf(&b, "\t// Routes of the Spring app still answered by the original (`%s obligations`), as Go\n\t// patterns:\n", core.Name)
		for _, o := range list {
			method, path, _ := strings.Cut(o.Name, " ")
			full := method + " " + strings.TrimSuffix(contextPath, "/") + path
			if contextPath != "" && path == "/" {
				full = method + " " + contextPath
			}
			pattern, checks, ok := GoPattern(full)
			detail := ""
			if o.Detail != nil {
				detail = *o.Detail
			}
			if !ok {
				fmt.Fprintf(&b, "\t//   %-34s %s; Go's patterns cannot hold this path: match it in a handler\n", full, detail)
				continue
			}
			if len(checks) > 0 {
				detail += "; check " + strings.Join(checks, ", ")
			}
			fmt.Fprintf(&b, "\t//   mux.HandleFunc(%-28q ...)  // %s\n", pattern, detail)
		}
	}
	b.WriteString("}\n")
	return b.String()
}

const springMainGo = `// The front door of a Spring Boot app, on the standard library: the http.ServeMux of
// routes/routes.go answers the routes ported to Go, and the original jar, started beside it,
// answers every other request (routes/original.go). Generated by ` + "`" + core.Name + " app front-door --spring`" + `;
// yours from then on, and ` + "`" + core.Name + " app lift`" + ` replaces it once nothing falls back.
package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"time"

	"MODULE/original"
	"MODULE/routes"
)

func main() {
	original.ReportFallbacks()
	orig := original.Start()
	mux := http.NewServeMux()
	routes.Register(mux)
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	listener, err := net.Listen("tcp", ":"+port)
	if err != nil {
		orig.Stop()
		fmt.Fprintf(os.Stderr, "front door: binding port %s: %v\n", port, err)
		os.Exit(1)
	}
	server := &http.Server{Handler: routes.WithOriginal(mux, http.HandlerFunc(orig.Proxy))}
	go func() { _ = server.Serve(listener) }()
	// Ctrl-C or SIGTERM: stop taking requests, give the open ones ten seconds, stop the original.
	<-orig.Stopping()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	_ = server.Shutdown(ctx)
	cancel()
	orig.Stop()
}
`

const springLiftedMainGo = `// The app, on the standard library: lifted by ` + "`" + core.Name + " app lift`" + ` from its front door.
package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"MODULE/routes"
)

func main() {
	mux := http.NewServeMux()
	routes.Register(mux)
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	listener, err := net.Listen("tcp", ":"+port)
	if err != nil {
		fmt.Fprintf(os.Stderr, "binding port %s: %v\n", port, err)
		os.Exit(1)
	}
	server := &http.Server{Handler: routes.Handler(mux)}
	go func() { _ = server.Serve(listener) }()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = server.Shutdown(ctx)
}
`

// springServeGo is routes/serve.go: the mux served as Spring serves its routes. It stays after
// the lift.
const springServeGo = `package routes

import (
	"net/http"
	"path"
)

// Unmatched answers every request no route of Register takes as it is, including the ones
// http.ServeMux would redirect on its own (` + "`//x` to `/x`, `/tree` to `/tree/`" + `), which Spring answers
// without a redirect. While it is nil, the front door hands those requests to the original jar,
// and once lifted they get Go's 404: set it, in Register, to what the jar answers them (Spring
// Boot's 404 or its error body) once every route is ported.
var Unmatched http.Handler

// Matches says whether one of mux's patterns takes the request as it is: a path the mux would not
// clean or complete with a slash and redirect.
func Matches(mux *http.ServeMux, r *http.Request) bool {
	_, pattern := mux.Handler(r)
	if pattern == "" {
		return false
	}
	if r.Method != http.MethodConnect && cleanPath(r.URL.Path) != r.URL.Path {
		return false
	}
	// The mux redirects /tree to /tree/ and names /tree/ as the pattern.
	return pattern != r.URL.Path+"/"
}

// Handler serves mux for the requests it matches and Unmatched (Go's 404 while it is nil) for
// the rest.
func Handler(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case Matches(mux, r):
			mux.ServeHTTP(w, r)
		case Unmatched != nil:
			Unmatched.ServeHTTP(w, r)
		default:
			http.NotFound(w, r)
		}
	})
}

// cleanPath is the path http.ServeMux serves a request under: rooted, without . and ..
// segments or doubled slashes, keeping a trailing slash.
func cleanPath(p string) string {
	if p == "" {
		return "/"
	}
	if p[0] != '/' {
		p = "/" + p
	}
	np := path.Clean(p)
	if p[len(p)-1] == '/' && np != "/" {
		if len(p) == len(np)+1 && p[:len(np)] == np {
			return p
		}
		np += "/"
	}
	return np
}
`

const springOriginalGo = `package routes

import "net/http"

// The fallback to the original jar. Generated by ` + "`" + core.Name + " app front-door --spring`" + `; ` + "`app lift`" + `
// removes this file once nothing falls back.

// WithOriginal answers with mux when one of its patterns takes the request as it is (Matches),
// with Unmatched when it is set, and with the original otherwise: the request as it came in. A
// path the mux knows with a method it does not (Go would answer 405) goes to the original too,
// which may still have that method's route to port.
func WithOriginal(mux *http.ServeMux, original http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case Matches(mux, r):
			mux.ServeHTTP(w, r)
		case Unmatched != nil:
			Unmatched.ServeHTTP(w, r)
		default:
			original.ServeHTTP(w, r)
		}
	})
}
`

func springAgentsMd(name, contextPath string) string {
	under := ""
	if contextPath != "" {
		under = " Every route is under the app's context path `" + contextPath + "`."
	}
	return "# " + name + " in Go\n\n" +
		"This folder is the Go front door of a Spring Boot app, generated by `" + core.Name + " app front-door --spring`: a server on\n" +
		"the standard library (`net/http`, no framework). The `http.ServeMux` built in `routes/routes.go` answers the routes ported\n" +
		"to Go; every request it has no pattern for is proxied to the original jar (`routes/original.go`, `original/`)." + under + "\n\n" +
		"Port one route at a time:\n\n" +
		"1. Write the handler (`func(w http.ResponseWriter, r *http.Request)`, path variables with `r.PathValue`), answering what\n" +
		"   the jar answers: status, the headers that matter, the body byte for byte (`go/app-cases/http/*.body` is what it\n" +
		"   answered). Jackson writes `null` fields that `encoding/json` would omit with `omitempty`, and Spring Boot's error\n" +
		"   body is `{\"timestamp\",\"status\",\"error\",\"path\"}`: match the recording, not the framework you know.\n" +
		"2. Register it in `routes/routes.go` (`mux.HandleFunc(\"GET /api/notes/{id}\", ...)`) and remove it from the list there.\n" +
		"   Requests no route takes (and the ones `http.ServeMux` would redirect, which Spring does not) go to the jar until\n" +
		"   `routes.Unmatched` answers them as the jar does (`routes/serve.go`).\n" +
		"3. `" + core.Name + " app replay . --build go/app/bin/<binary>` (after `go build -o bin/<binary> .` in go/app): every case must\n" +
		"   pass, and the route must leave the \"still falling back\" list.\n\n" +
		"The database is the one the jar uses: read the same `DATABASE_URL`-style variables (`" + core.Name + " obligations` lists the\n" +
		"environment the app reads) and open it with `database/sql` and the database's driver.\n\n" +
		"When no case falls back and `" + core.Name + " obligations . --check` is clean, `" + core.Name + " app lift .` removes the fallback and\n" +
		"checks the app again with the original hidden.\n"
}

// springLiftApp lifts a Spring front door in a staged copy: the plain net/http main, no original/
// and no fallback.
func springLiftApp(appDir string, s *State) error {
	main := filepath.Join(appDir, "main.go")
	current, err := os.ReadFile(main)
	if err != nil {
		return err
	}
	if IsGeneratedMain(string(current), s) {
		if err := (genFile{"main.go", strings.ReplaceAll(springLiftedMainGo, "MODULE", s.Module)}).write(appDir); err != nil {
			return err
		}
	}
	for _, gone := range []string{"original", filepath.Join("routes", "original.go")} {
		if err := os.RemoveAll(filepath.Join(appDir, gone)); err != nil {
			return err
		}
	}
	s.Lifted = true
	return s.saveIn(appDir)
}

// springLiftBlockers are what keeps a Spring front door from being lifted besides its replay:
// code other than the generated main and fallback that still reaches the original.
func springLiftBlockers(appDir string, s *State, codeOnly func(string) string) []string {
	var out []string
	main, _ := os.ReadFile(filepath.Join(appDir, "main.go"))
	if !IsGeneratedMain(string(main), s) && strings.Contains(codeOnly(string(main)), "original.") {
		out = append(out, "main.go was changed and still calls the original: serve the mux of routes.Register alone, then lift again")
	}
	_ = filepath.WalkDir(appDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(appDir, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel == "original" || rel == binDir || strings.HasPrefix(d.Name(), ".") && rel != "." {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(rel, ".go") || rel == "main.go" || rel == "routes/original.go" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		code := codeOnly(string(data))
		if strings.Contains(code, `"`+s.Module+`/original"`) || strings.Contains(code, "WithOriginal") {
			out = append(out, fmt.Sprintf("%s still hands requests to the original: answer them in Go, then lift again", rel))
		}
		return nil
	})
	return out
}

// FrameworkLiftBlockers are what keeps a framework's front door (Laravel Go, Spring) from being
// lifted besides its replay.
func FrameworkLiftBlockers(appDir string, s *State, codeOnly func(string) string) []string {
	if s.IsSpring() {
		return springLiftBlockers(appDir, s, codeOnly)
	}
	return LaravelLiftBlockers(appDir, s, codeOnly)
}

var errSpringWire = errors.New("a Spring front door has no units to wire: port a route as a handler, register it in go/app/routes/routes.go, then `" + core.Name + " app replay . --build go/app/bin/<binary>`")
