package python_test

// The route family of the Python ledger, end to end, on the fixture `py-server`: the port of
// `a_flask_server_lists_routes_and_reports_the_dynamic_one` and of the route part of
// `raw_argv_and_a_raw_http_server_leave_commands_flags_and_routes_unknown` from
// rust-anything's tests/obligations_python.rs.
//
// They need the whole dispatcher (the registered Python surface detector reads routes), which
// arrives when the branches are merged: until then they skip.

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
	_ "github.com/boracomet/go-anything/internal/obligations/python"
)

func fixture(name string) string {
	return filepath.Join("..", "..", "..", "testdata", "fixtures", "obligations", name)
}

func needRoutes(t *testing.T) {
	t.Helper()
	for _, d := range obligations.DetectorsFor(core.LangPython) {
		for _, f := range d.Families() {
			if f == obligations.Route {
				return
			}
		}
	}
	t.Skip("no registered Python detector reads routes yet: needs the merge of the dispatcher")
}

func routeIDs(l *obligations.Ledger) []string {
	var out []string
	for _, o := range l.Of(obligations.Route) {
		out = append(out, o.ID)
	}
	return out
}

func TestAFlaskServerListsRoutesAndReportsTheDynamicOne(t *testing.T) {
	needRoutes(t)
	l, err := obligations.Build(fixture("py-server"), obligations.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if l.Shape != "server" {
		t.Errorf("shape %s", l.Shape)
	}
	want := []string{
		"route:shop/app.py#DELETE /items/<name>",
		"route:shop/app.py#GET /",
		"route:shop/app.py#GET /users",
		"route:shop/app.py#GET /users/<int:user_id>",
		"route:shop/app.py#POST /users",
	}
	if got := routeIDs(l); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("routes %v", got)
	}
	for _, o := range l.Of(obligations.Route) {
		if o.ID == "route:shop/app.py#POST /users" && (o.Detail == nil || *o.Detail != "handler users") {
			t.Errorf("detail %v", o.Detail)
		}
	}
	if c := l.Family(obligations.Route).Completeness; c != obligations.Partial {
		t.Errorf("route family %s", c)
	}
	var sites []string
	for _, u := range l.Unresolved {
		if u.Family == obligations.Route {
			sites = append(sites, u.Site+" "+u.Reason)
		}
	}
	if strings.Join(sites, "\n") != "shop/app.py:30 route path is not a string literal" {
		t.Errorf("sites %v", sites)
	}
}

func TestARawHTTPServerLeavesRoutesUnknown(t *testing.T) {
	needRoutes(t)
	l, err := obligations.Build(fixture("py-raw"), obligations.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if got := routeIDs(l); len(got) != 0 {
		t.Errorf("routes %v", got)
	}
	n := 0
	for _, u := range l.Unresolved {
		if u.Family == obligations.Route {
			n++
		}
	}
	if n != 2 {
		t.Errorf("%d route sites: %v", n, l.Unresolved)
	}
	for _, u := range l.Unresolved {
		if u.Family == obligations.Route && !strings.Contains(u.Reason, "raw http server") {
			t.Errorf("reason %q", u.Reason)
		}
	}
	if c := l.Family(obligations.Route).Completeness; c != obligations.Unknown {
		t.Errorf("route family %s", c)
	}
}

func TestTheHandWrittenPythonServerReportsItsRawHandler(t *testing.T) {
	needRoutes(t)
	l, err := obligations.Build(filepath.Join("..", "..", "..", "testdata", "fixtures", "analyze", "http", "python"), obligations.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if l.Shape != "server" || len(routeIDs(l)) != 0 {
		t.Errorf("shape %s, routes %v", l.Shape, routeIDs(l))
	}
	if c := l.Family(obligations.Route).Completeness; c != obligations.Unknown {
		t.Errorf("route family %s", c)
	}
	var sites []string
	for _, u := range l.Unresolved {
		if u.Family == obligations.Route {
			sites = append(sites, u.Site)
		}
	}
	if strings.Join(sites, ",") != "server.py:9,server.py:24,server.py:48" {
		t.Errorf("sites %v", sites)
	}
}
