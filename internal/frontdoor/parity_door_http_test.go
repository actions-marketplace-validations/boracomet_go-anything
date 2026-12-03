package frontdoor

// rust-anything's front_door_http.rs tests, for the Go server front door: the generated main.go,
// original/original.go and units/units.go (each also built here), and the routes `wire` takes.

import (
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func pdoorHTTPState(routes ...string) *State {
	return &State{Schema: schema, Name: "srv", Kind: HTTP, Module: "m", Binary: "srv",
		Units: []WiredUnit{{Name: "api", Module: "api_go", Path: "../api-go", Routes: routes, Switch: "GO_ANYTHING_UNIT_API"}}}
}

func pdoorHas(t *testing.T, code string, wanted ...string) {
	t.Helper()
	for _, w := range wanted {
		if !strings.Contains(code, w) {
			t.Errorf("%q missing from\n%s", w, code)
		}
	}
}

func pdoorBefore(t *testing.T, code, first, then string) {
	t.Helper()
	a, b := strings.Index(code, first), strings.Index(code, then)
	if a < 0 || b < 0 || a > b {
		t.Errorf("%q must come before %q in\n%s", first, then, code)
	}
}

// TestParityTheFrontDoorProxiesWithAReadTimeout is
// `the_front_door_requires_a_reqwest_with_read_timeout`: each read from the original is bounded,
// never the whole answer. Go needs no client library for it, only the standard library.
func TestParityTheFrontDoorProxiesWithAReadTimeout(t *testing.T) {
	code := httpOriginalGo([]string{"python3", "server.py"}, true, 60, "")
	pdoorHas(t, code, "const readTimeout = 60 * time.Second", "_ = c.SetReadDeadline(time.Now().Add(readTimeout))", "return idleConn{c}, nil")
	if strings.Contains(code, "\t\tTimeout:") {
		t.Errorf("a timeout on the whole request cuts a long answer\n%s", code)
	}
	pdoorBuildsFor(t, map[string]string{"original/original.go": code, "original/proc_unix.go": procUnixGo, "original/proc_other.go": procOtherGo, "original/journal.go": journalGo}, "", "windows")
}

// TestParityGeneratedServersSendWithoutNagleDelays: the front door and the lifted server listen
// with net.Listen, whose connections Go opens with TCP_NODELAY set; checked on a connection
// accepted the same way.
func TestParityGeneratedServersSendWithoutNagleDelays(t *testing.T) {
	for _, code := range []string{httpMainGo, liftedHTTPMainGo} {
		pdoorHas(t, code, `net.Listen("tcp", ":"+port)`, "server.Serve(listener)")
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		if c, err := net.Dial("tcp", l.Addr().String()); err == nil {
			defer c.Close()
			_, _ = c.Read(make([]byte, 1))
		}
	}()
	c, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	raw, err := c.(*net.TCPConn).SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	nodelay := -1
	if err := raw.Control(func(fd uintptr) {
		nodelay, err = pdoorNoDelay(fd)
	}); err != nil {
		t.Fatal(err)
	}
	if err != nil {
		t.Skipf("TCP_NODELAY cannot be read here: %v", err)
	}
	if nodelay == 0 {
		t.Fatal("an accepted connection waits for Nagle")
	}
}

func TestParityShutdownStopsTheOriginalAfterABoundedDrain(t *testing.T) {
	code := httpMainGo
	pdoorHas(t, code, "context.WithTimeout(context.Background(), 10*time.Second)")
	pdoorBefore(t, code, "<-orig.Stopping()", "server.Shutdown(ctx)")
	pdoorBefore(t, code, "server.Shutdown(ctx)", "\torig.Stop()\n}")
}

func TestParityASignalWhileTheOriginalStartsReachesItAndStopsTheStart(t *testing.T) {
	code := httpOriginalGo([]string{"python3", "server.py"}, true, 60, "")
	pdoorBefore(t, code, "signal.Notify(signals, os.Interrupt, syscall.SIGTERM)", "cmd.Start()")
	// A SIGTERM once the original serves is left to the drain.
	pdoorHas(t, code, "(sig == os.Interrupt || !started.Load())", "signalGroup(cmd, sig, false)")
	pdoorBefore(t, code, "case <-stopping:", "case <-done:")
}

func TestParityTheOriginalWaitsForTheSavedReadyRequest(t *testing.T) {
	code := httpOriginalGo([]string{"python3", "server.py"}, true, 60, "GET /health")
	pdoorHas(t, code, "const ready = \"GET /health\"", "resp.StatusCode >= 200 && resp.StatusCode < 300", "c := *client")
	for _, gone := range []string{"http.DefaultClient", "http.Get("} {
		if strings.Contains(code, gone) {
			t.Errorf("%q: the ready request goes through the front door's own client\n%s", gone, code)
		}
	}
	pdoorHas(t, httpOriginalGo([]string{"python3", "server.py"}, true, 60, ""), "const ready = \"\"")
}

func TestParityTheOriginalIsStoppedWithItsTreeOnEveryExitAndStreamsThrough(t *testing.T) {
	code := httpOriginalGo([]string{"sh", "-c", "node server.js"}, true, 60, "")
	pdoorHas(t, code,
		`[]string{"127.0.0.1", "[::1]"}`,
		`base: "http://" + up + ":" + strconv.Itoa(port)`,
		`net.Listen("tcp", net.JoinHostPort("::1", strconv.Itoa(port)))`,
		"taken(port) && attempt < 3",
		"ownGroup(cmd)",
		"_, _ = io.Copy(w, resp.Body)",
		// Every way out of the start stops the original's tree: interrupted, exited, not ready.
		"case <-stopping:\n\t\t\t\tsignalGroup(cmd, syscall.SIGKILL, true)",
		"case <-done:\n\t\t\t\t// What the original started goes with it, on every way out.\n\t\t\t\tsignalGroup(cmd, syscall.SIGKILL, true)",
		"if !time.Now().Before(deadline) {\n\t\t\t\tsignalGroup(cmd, syscall.SIGKILL, true)",
	)
	pdoorHas(t, procUnixGo, "Setpgid: true", "syscall.Kill(-cmd.Process.Pid, s)")
	pdoorHas(t, procOtherGo, `"taskkill", "/T", "/F"`)
	for _, gone := range []string{"io.ReadAll(resp.Body)", "Timeout:     60"} {
		if strings.Contains(code, gone) {
			t.Errorf("%q still in\n%s", gone, code)
		}
	}
	// On every exit of main: a port it cannot bind, and the end of the drain.
	pdoorBefore(t, httpMainGo, "orig.Stop()\n\t\tfmt.Fprintf(os.Stderr, \"front door: binding port", "os.Exit(1)")
}

// TestParityParametersAreReadAfterAStaticPrefixAndEscapedBracesAreNotParameters runs the
// generated pathParams.
func TestParityParametersAreReadAfterAStaticPrefixAndEscapedBracesAreNotParameters(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil || testing.Short() {
		t.Skip("runs go")
	}
	at := strings.Index(routerGo, "// pathParams matches")
	program := "package main\n\nimport (\n\t\"encoding/json\"\n\t\"net/url\"\n\t\"os\"\n\t\"strings\"\n)\n\n" + routerGo[at:] + `
func main() {
	var out [][2]any
	for _, c := range [][2]string{{"/users/{id}", "/users/42"}, {"/users/id{id}", "/users/id42"}, {"/users/{{id}}", "/users/{id}"}, {"/files/{*rest}", "/files/a/b%20c"}, {"/asset_{*rest}", "/asset_x/y"}} {
		p, ok := pathParams(c[0], c[1])
		out = append(out, [2]any{p, ok})
	}
	_ = json.NewEncoder(os.Stdout).Encode(out)
}
`
	dir := pdoorBuildsFor(t, map[string]string{"main.go": program}, "")
	cmd := exec.Command("go", "run", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%v %s", err, out)
	}
	var got [][2]json.RawMessage
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	want := []string{`{"id":"42"} true`, `{"id":"42"} true`, `{} true`, `{"rest":"a/b c"} true`, `{"rest":"x/y"} true`}
	for i, w := range want {
		if g := string(got[i][0]) + " " + string(got[i][1]); g != w {
			t.Errorf("case %d: %s, want %s", i, g, w)
		}
	}
}

func TestParityAParameterNamedDifferentlyAtTheSamePlaceIsRefused(t *testing.T) {
	s := pdoorHTTPState("GET /users/{id}", "GET /files/{*rest}")
	for _, clash := range []string{"GET /users/{name}", "DELETE /users/{name}", "GET /users/{*rest}", "/files/{name}"} {
		if _, err := checkRoutes(s, "other", []string{clash}); err == nil || !strings.Contains(err.Error(), "cannot be routed apart") {
			t.Errorf("%s: %v", clash, err)
		}
	}
	for _, fine := range []string{"DELETE /users/{id}", "GET /users/me", "GET /users/{id}/posts", "GET /users/{name}/posts", "GET /files/x/{*rest}", "GET /users/{{id}}", "GET /users/id{id}"} {
		if _, err := checkRoutes(s, "other", []string{fine}); err != nil {
			t.Errorf("%s: %v", fine, err)
		}
	}
	if _, err := checkRoutes(s, "api", []string{"GET /a/{x}", "POST /a/{y}"}); err == nil {
		t.Error("two routes of one wire")
	}
	s = pdoorHTTPState("GET /cmd/{tool}/{sub}")
	if _, err := checkRoutes(s, "other", []string{"GET /cmd/{xxx}/names"}); err != nil {
		t.Error(err)
	}
	for _, clash := range []string{"GET /cmd/{xxx}/{sub}", "GET /cmd/{xxx}/{*rest}"} {
		if _, err := checkRoutes(s, "other", []string{clash}); err == nil {
			t.Errorf("%s accepted", clash)
		}
	}
	if _, err := checkRoutes(pdoorHTTPState("GET /asset_{*rest}"), "other", []string{"GET /asset_{id}/foo"}); err == nil {
		t.Error("/asset_{id}/foo accepted")
	}
}

func TestParityUnitsRouteWithKillSwitchesAndFallback(t *testing.T) {
	s := pdoorHTTPState("GET /div/{a}/{b}", "POST /div/{a}/{b}", "GET /hello", "*")
	code := httpUnitsGo(s.Module, s)
	pdoorHas(t, code,
		`{"GET", "/div/{a}/{b}", "GET /div/{a}/{b}", "API", api.Handle},`,
		`{"POST", "/div/{a}/{b}", "POST /div/{a}/{b}", "API", api.Handle},`,
		`{"", "*", "*", "API", api.Handle},`,
		"if sentToOriginal(rt.unit) {",
		"params, ok = pathParams(rt.path, r.URL.EscapedPath())",
		"rt.handle(rt.key, params, w, r)",
		"orig.Proxy(w, r)",
	)
	// Literal paths first, `*` last.
	pdoorBefore(t, code, `"GET /hello"`, `"GET /div/{a}/{b}"`)
	pdoorBefore(t, code, `"POST /div/{a}/{b}"`, `{"", "*", "*"`)
	lifted := liftedUnitsGo(s)
	if strings.Contains(lifted, "original") || strings.Contains(lifted, "GO_ANYTHING_UNIT") {
		t.Errorf("%s", lifted)
	}
	pdoorHas(t, lifted, "func Router() http.Handler {")
	pdoorHas(t, httpUnitsGo("m", pdoorHTTPState()), "func Router(orig *original.Original) http.Handler { return http.HandlerFunc(orig.Proxy) }")
	noStar := pdoorHTTPState("GET /hello")
	pdoorHas(t, liftedUnitsGo(noStar), "w.WriteHeader(http.StatusNotFound)")
	glue := httpGlueGo("api_go", "api")
	pdoorBuildsFor(t, map[string]string{
		"units/units.go":         code,
		"units/api/api.go":       glue,
		"original/original.go":   httpOriginalGo([]string{"node", "server.js"}, true, 60, ""),
		"original/proc_unix.go":  procUnixGo,
		"original/proc_other.go": procOtherGo,
		"original/journal.go":    journalGo,
		"lifted/units.go":        liftedUnitsGo(s),
		"nostar/units.go":        liftedUnitsGo(noStar),
	}, "")
}
