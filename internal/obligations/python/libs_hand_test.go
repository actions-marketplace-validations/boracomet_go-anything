package python

// The tests of rust-anything's `python/tests.rs` for the libraries that count when used
// (`libs.rs`) and the routes written by hand (`hand.rs`).

import (
	"fmt"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/obligations"
)

func TestAServerPackageCountsWhenItIsUsedNotWhenItIsImported(t *testing.T) {
	for _, pkg := range []string{"tornado", "bottle", "falcon", "sanic", "pyramid", "cherrypy"} {
		eq(t, pkg+" imported", unresolved("import "+pkg+"\n", obligations.Route), none())
		eq(t, pkg+" from", unresolved("from "+pkg+" import thing\n", obligations.Route), none())
		used := fmt.Sprintf("import %s\n\napp = %s.App()\nother = %s.More()\n", pkg, pkg, pkg)
		eq(t, pkg+" used", unresolved(used, obligations.Route), []string{fmt.Sprintf("requests are handled by %s, which has no detector", pkg)})
	}
	class := `import tornado.web

class Hello(tornado.web.RequestHandler):
    def get(self):
        pass
`
	sites := run(class).Unresolved
	if len(sites) != 1 || sites[0].Line != 3 {
		t.Errorf("tornado class: %+v", sites)
	}
	named := "from bottle import route\n\n@route('/x')\ndef x(): pass\n"
	if n := len(unresolved(named, obligations.Route)); n != 1 {
		t.Errorf("bottle route: %d", n)
	}
}

func TestEnvironmentLibrariesCountWhenUsed(t *testing.T) {
	for _, pkg := range []string{"dotenv", "envparse", "dynaconf", "environ"} {
		eq(t, pkg+" imported", unresolved("import "+pkg+"\n", obligations.Env), none())
		used := fmt.Sprintf("import %s\n\n%s.thing()\n%s.other()\n", pkg, pkg, pkg)
		reasons := unresolved(used, obligations.Env)
		if len(reasons) != 1 || !strings.Contains(reasons[0], pkg) {
			t.Errorf("%s: %v", pkg, reasons)
		}
	}
	if n := len(unresolved("from dotenv import load_dotenv\n\nload_dotenv()\n", obligations.Env)); n != 1 {
		t.Errorf("load_dotenv: %d", n)
	}
}

func TestDecoupleAndEnvironsNameTheirVariables(t *testing.T) {
	decouple := `from decouple import config, Csv

PORT = config('PORT', default=80, cast=int)
HOSTS = config('HOSTS', cast=Csv())
OTHER = config(name_of_it)
`
	eq(t, "decouple found", found(decouple, obligations.Env), []string{"HOSTS", "PORT"})
	if n := len(unresolved(decouple, obligations.Env)); n != 1 {
		t.Errorf("decouple unresolved: %d", n)
	}
	if d, _ := detail(decouple, obligations.Env, "PORT"); d != "default 80" {
		t.Errorf("PORT detail %q", d)
	}
	environs := `from environs import Env

env = Env()
env.read_env()
PORT = env.int('PORT')
DEBUG = env.bool('DEBUG', False)
with env.prefixed('APP_'):
    NAME = env.str('NAME')
`
	// `env.str('NAME')` under `with env.prefixed('APP_')` reads `APP_NAME`, not `NAME`.
	eq(t, "environs found", found(environs, obligations.Env), []string{"APP_NAME", "DEBUG", "PORT"})
	eq(t, "environs unresolved", unresolved(environs, obligations.Env), none())
	nested := `from environs import Env
env = Env()
with env.prefixed('A_'):
    with env.prefixed('B_') as inner:
        X = env.int('X')
    with env.prefixed(PREFIX):
        Y = env.str('Y')
holder = env.prefixed('C_')
`
	eq(t, "nested found", found(nested, obligations.Env), []string{"A_B_X"})
	eq(t, "nested unresolved", unresolved(nested, obligations.Env), []string{
		"environs reads its variables under a prefix; they are not enumerated",
		"environs reads its variables under a prefix; they are not enumerated",
		"environs reads this variable under a prefix that is not a string literal; it is not enumerated",
	})
	direct := "import environs\nPORT = environs.Env().int('PORT')\n"
	eq(t, "direct found", found(direct, obligations.Env), []string{"PORT"})
	eq(t, "direct unresolved", unresolved(direct, obligations.Env), none())
}

func TestDecoupleReaderHelpersAreNotSites(t *testing.T) {
	source := "from decouple import config, Csv, Choices, undefined\nX = config('X', default=undefined)\nY = Csv()\nZ = Choices(['a'])\n"
	eq(t, "found", found(source, obligations.Env), []string{"X"})
	eq(t, "unresolved", unresolved(source, obligations.Env), none())
}

// ---- routes written by hand -------------------------------------------------------------------

func matchedByHand(reasons []string) bool {
	for _, r := range reasons {
		if strings.Contains(r, "matched by hand") {
			return true
		}
	}
	return false
}

// Needs the routes detector (isRawHandler of routes.go): until it is merged this fails.
func TestAPathMatchedByHandInAnHTTPServerHandlerIsAnUnresolvedRoute(t *testing.T) {
	handler := `from http.server import BaseHTTPRequestHandler

class H(BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path == '/health':
            self.send_response(200)
`
	reasons := unresolved(handler, obligations.Route)
	// The reference also files the raw server class itself (routes.go): two sites once merged.
	if len(reasons) < 1 || !matchedByHand(reasons) {
		t.Errorf("handler: %v", reasons)
	}
	tainted := `from http.server import BaseHTTPRequestHandler
from urllib.parse import urlparse

class H(BaseHTTPRequestHandler):
    def do_POST(self):
        path = urlparse(self.path).path
        if path.startswith('/api'):
            pass
        elif path in ('/a', '/b'):
            pass
`
	n := 0
	for _, u := range run(tainted).Unresolved {
		if strings.Contains(u.Reason, "matched by hand") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("one site for each function, got %d", n)
	}
	matched := `from http.server import BaseHTTPRequestHandler

class H(BaseHTTPRequestHandler):
    def do_GET(self):
        match self.path:
            case '/x':
                pass
`
	if !matchedByHand(unresolved(matched, obligations.Route)) {
		t.Error("match statement")
	}
}

func TestAPathMatchedByHandInAWSGIOrASGIAppIsAnUnresolvedRoute(t *testing.T) {
	wsgi := `def app(environ, start_response):
    path = environ['PATH_INFO']
    if path == '/ping':
        pass
    if environ.get('PATH_INFO', '').endswith('.json'):
        pass
`
	if !matchedByHand(unresolved(wsgi, obligations.Route)) {
		t.Error("wsgi")
	}
	asgi := `async def app(scope, receive, send):
    if scope['path'] == '/ws':
        pass
`
	if !matchedByHand(unresolved(asgi, obligations.Route)) {
		t.Error("asgi")
	}
}

func TestComparisonsThatAreNotTheRequestPathAreNotSites(t *testing.T) {
	files := `import os

class Store:
    def check(self):
        if self.path == '/tmp/x':
            return True
        return os.path.join('/a', self.path).startswith('/a')
`
	eq(t, "files", unresolved(files, obligations.Route), none())
	method := `def app(environ, start_response):
    if environ['REQUEST_METHOD'] == 'GET':
        pass
`
	if matchedByHand(unresolved(method, obligations.Route)) {
		t.Error("the request method is not the path")
	}
}

func TestHandMatchingUsesTheSharedReason(t *testing.T) {
	source := "def app(environ, start_response):\n    if environ['PATH_INFO'] == '/ping':\n        pass\n"
	found := false
	for _, r := range unresolved(source, obligations.Route) {
		found = found || r == "the path is matched by hand"
	}
	if !found {
		t.Errorf("%v", unresolved(source, obligations.Route))
	}
}

func TestAHandMatchedPathNeedsALiteralThatLooksLikeAPath(t *testing.T) {
	source := "def app(environ, start_response):\n    if environ['PATH_INFO'] == 'ping':\n        pass\n"
	if matchedByHand(unresolved(source, obligations.Route)) {
		t.Error("a literal without a leading slash is not a route")
	}
}
