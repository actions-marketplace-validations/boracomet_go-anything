package python

// Rules of the route, mount and config detectors, on small snippets of code: the tests of
// rust-anything's `python/tests.rs` that concern `routes.rs`, `mounts.rs` and `config.rs`.
//
// The helpers are named for this file (`rt...`) so that the other detectors' tests can define
// their own `run`, `found`, `unresolved`. `rtRun` reads with `routeSurface`, which the merge points
// at the full dispatcher.

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/obligations"
)

// routeSurface is the reader the tests call: the temporary miniature until the dispatcher is
// merged, then `surface`.
func routeSurface(source string) obligations.Surface { return surfaceF4("app.py", source) }

func rtRun(source string) obligations.Surface { return routeSurface(source) }

// rtFound lists the items found for a family, `scope/name`, sorted.
func rtFound(source string, family obligations.Family) []string {
	out := []string{}
	for _, f := range rtRun(source).Found {
		if f.Family != family {
			continue
		}
		if f.Scope != "" {
			out = append(out, f.Scope+"/"+f.Name)
		} else {
			out = append(out, f.Name)
		}
	}
	sort.Strings(out)
	return out
}

// rtUnresolved lists the reasons of the unenumerated sites of a family, sorted.
func rtUnresolved(source string, family obligations.Family) []string {
	out := []string{}
	for _, u := range rtRun(source).Unresolved {
		if u.Family == family {
			out = append(out, u.Reason)
		}
	}
	sort.Strings(out)
	return out
}

func rtDetail(source string, family obligations.Family, name string) (string, bool) {
	for _, f := range rtRun(source).Found {
		if f.Family == family && f.Name == name {
			return f.Detail, f.Detail != ""
		}
	}
	return "", false
}

// rtRoutesWithDetail lists the routes found with their detail, `name | detail`, sorted.
func rtRoutesWithDetail(source string) []string {
	out := []string{}
	for _, f := range rtRun(source).Found {
		if f.Family == obligations.Route {
			out = append(out, f.Name+" | "+f.Detail)
		}
	}
	sort.Strings(out)
	return out
}

func rtEqual(t *testing.T, got, want []string, what string) {
	t.Helper()
	if want == nil {
		want = []string{}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\n got  %q\n want %q", what, got, want)
	}
}

func rtRecognised(s obligations.Surface, f obligations.Family, name string) bool {
	for _, r := range s.Recognised {
		if r.Family == f && r.Name == name {
			return true
		}
	}
	return false
}

func rtHasReason(source string, family obligations.Family, part string) bool {
	for _, r := range rtUnresolved(source, family) {
		if strings.Contains(r, part) {
			return true
		}
	}
	return false
}

// ---- config ------------------------------------------------------------------------------------

func TestFlaskConfigFromEnvvarNamesItsVariable(t *testing.T) {
	source := `from flask import Flask
app = Flask(__name__)
app.config.from_envvar('APP_SETTINGS')
app.config.from_envvar(NAME, silent=True)
cfg = app.config
cfg.from_envvar(variable_name='OTHER')
`
	rtEqual(t, rtFound(source, obligations.Env), []string{"APP_SETTINGS", "OTHER"}, "found")
	if d, _ := rtDetail(source, obligations.Env, "APP_SETTINGS"); d != "path of a Flask config file (from_envvar)" {
		t.Errorf("detail %q", d)
	}
	rtEqual(t, rtUnresolved(source, obligations.Env), []string{"environment variable name is not a string literal"}, "sites")
}

func TestFlaskConfigFromPrefixedEnvIsASiteWithItsPrefix(t *testing.T) {
	source := `from flask import Flask
app = Flask(__name__)
app.config.from_prefixed_env()
app.config.from_prefixed_env('MYAPP')
app.config.from_prefixed_env(prefix=PREFIX)
`
	rtEqual(t, rtFound(source, obligations.Env), nil, "found")
	rtEqual(t, rtUnresolved(source, obligations.Env), []string{
		"Flask reads every environment variable that starts with FLASK_ (from_prefixed_env); they are not enumerated",
		"Flask reads every environment variable that starts with MYAPP_ (from_prefixed_env); they are not enumerated",
		"Flask reads every environment variable under a prefix that is not a literal (PREFIX) (from_prefixed_env); they are not enumerated",
	}, "sites")
}

func TestStarletteConfigReadsAreNamedWithTheirPrefix(t *testing.T) {
	source := `from starlette.config import Config
def build():
    return plain('LATE')
plain = Config('.env')
config = Config('.env', env_prefix='APP_')
DEBUG = config('DEBUG', cast=bool, default=False)
URL = config.get('DATABASE_URL')
HOST = plain('HOST', str, 'localhost')
DIRECT = Config(env_prefix='X_')('Y')
`
	rtEqual(t, rtFound(source, obligations.Env), []string{"APP_DATABASE_URL", "APP_DEBUG", "HOST", "LATE", "X_Y"}, "found")
	if d, _ := rtDetail(source, obligations.Env, "APP_DEBUG"); d != "default False" {
		t.Errorf("detail %q", d)
	}
	if d, _ := rtDetail(source, obligations.Env, "HOST"); d != "default 'localhost'" {
		t.Errorf("detail %q", d)
	}
	rtEqual(t, rtUnresolved(source, obligations.Env), nil, "sites")
}

func TestStarletteConfigThatCannotBeNamedIsASite(t *testing.T) {
	source := `from starlette.config import Config
import settings
config = Config('.env', env_prefix=settings.PREFIX)
mapped = Config(environ={'A': '1'})
plain = Config()
A = config('A')
B = mapped('B')
C = plain(name)
setup(plain)
`
	rtEqual(t, rtFound(source, obligations.Env), nil, "found")
	rtEqual(t, rtUnresolved(source, obligations.Env), []string{
		"environment variable name is not a string literal",
		"starlette Config plain is passed on; the variables read through it are not enumerated",
		"starlette Config reads its variables under a prefix that is not known (env_prefix=settings.PREFIX); they are not enumerated",
		"starlette Config reads its variables under a prefix that is not known (environ={'A': '1'}); they are not enumerated",
	}, "sites")
}

// ---- routes ------------------------------------------------------------------------------------

const flaskSource = `from flask import Flask, Blueprint
app = Flask(__name__)
api = Blueprint('api', __name__)

@app.route('/')
def index(): pass

@app.route('/users/<int:id>', methods=['GET', 'delete'])
def user(id): pass

@app.post('/users')
def create(): pass

@api.route('/ping')
def ping(): pass

app.add_url_rule('/health', 'health', health, methods=['GET', 'HEAD'])
app.add_url_rule('/classy', view_func=Classy.as_view('classy'))
app.register_blueprint(api)
`

func TestFlaskRoutes(t *testing.T) {
	rtEqual(t, rtFound(flaskSource, obligations.Route), []string{
		"ANY /classy", "DELETE /users/<int:id>", "GET /", "GET /health", "GET /ping", "GET /users/<int:id>",
		"HEAD /health", "POST /users",
	}, "found")
	rtEqual(t, rtUnresolved(flaskSource, obligations.Route), nil, "sites")
	if d, _ := rtDetail(flaskSource, obligations.Route, "POST /users"); d != "handler create" {
		t.Errorf("detail %q", d)
	}
	if !rtRecognised(rtRun(flaskSource), obligations.Route, "flask") {
		t.Error("flask is not recognised")
	}
}

func TestFlaskPrefixesAndDynamicRoutesAreUnresolved(t *testing.T) {
	source := `from flask import Flask, Blueprint
app = Flask(__name__)
bp = Blueprint('b', __name__, url_prefix='/v1')
other = Blueprint('o', __name__)
app.register_blueprint(other, url_prefix='/o')
app.register_blueprint(bp)
PATH = '/x'

@app.route(PATH)
def a(): pass

@app.route('/y', methods=METHODS)
def b(): pass

@app.route(f'/z/{PATH}')
def c(): pass
`
	rtEqual(t, rtFound(source, obligations.Route), nil, "found")
	// Both blueprints are mounted under literal prefixes: nothing is relative.
	rtEqual(t, rtUnresolved(source, obligations.Route), []string{
		"route methods are not string literals",
		"route path is not a string literal",
		"route path is not a string literal",
	}, "sites")
}

const fastapiSource = `import fastapi
from fastapi import FastAPI, APIRouter

app = FastAPI()
router = APIRouter()

@app.get('/items/{item_id}')
async def item(item_id: int): ...

@router.post('/items')
def new(): ...

@app.api_route('/multi', methods=['GET', 'POST'])
def multi(): ...

@app.websocket('/ws')
async def ws(sock): ...

@app.delete('/items/{item_id}')
def drop(item_id): ...

router.add_api_route('/added', endpoint, methods=['PUT'])
app.include_router(router)
`

func TestFastAPIRoutes(t *testing.T) {
	rtEqual(t, rtFound(fastapiSource, obligations.Route), []string{
		"DELETE /items/{item_id}", "GET /items/{item_id}", "GET /multi", "POST /items", "POST /multi", "PUT /added",
		"WEBSOCKET /ws",
	}, "found")
	rtEqual(t, rtUnresolved(fastapiSource, obligations.Route), nil, "sites")
}

func TestFastAPIPrefixesAreUnresolved(t *testing.T) {
	source := `from fastapi import FastAPI, APIRouter
app = FastAPI(root_path='/api')
r = APIRouter(prefix='/users')
plain = APIRouter(prefix='')
app.include_router(r, prefix='/v1')
app.include_router(plain)
app.mount('/static', files)

@r.get('/')
def list_users(): ...
`
	rtEqual(t, rtFound(source, obligations.Route), []string{"GET /v1/users/"}, "found")
	rtEqual(t, rtUnresolved(source, obligations.Route), []string{
		"routes are mounted under a prefix (root_path); listed paths under it are relative",
		"routes of files, which are not read here, are mounted under a prefix (path \"/static\"); listed paths under it are relative",
	}, "sites")
}

// ---- mount prefixes ----------------------------------------------------------------------------

func TestFlaskBlueprintPrefixesAreComposed(t *testing.T) {
	source := `from flask import Flask, Blueprint
app = Flask(__name__)
bp = Blueprint('api', __name__, url_prefix='/api')
admin = Blueprint('admin', __name__, url_prefix='/ignored')

@bp.route('/users', methods=['GET', 'POST'])
def users(): pass

@admin.route('/panel')
def panel(): pass

app.register_blueprint(bp)
app.register_blueprint(admin, url_prefix='/admin')
`
	rtEqual(t, rtFound(source, obligations.Route), []string{"GET /admin/panel", "GET /api/users", "POST /api/users"}, "found")
	rtEqual(t, rtUnresolved(source, obligations.Route), nil, "sites")
	if d, _ := rtDetail(source, obligations.Route, "GET /api/users"); d != "handler users" {
		t.Errorf("detail %q", d)
	}
}

// `BlueprintSetupState`: a single slash between prefix and rule, an empty rule gives the prefix,
// and a nested blueprint joins the prefixes of its parents.
func TestFlaskJoinRuleSlashesEmptyRulesAndNesting(t *testing.T) {
	source := `from flask import Flask, Blueprint
app = Flask(__name__)
parent = Blueprint('p', __name__, url_prefix='/parent/')
child = Blueprint('c', __name__, url_prefix='child')
root = Blueprint('r', __name__, None, None, None, '/pos')
parent.register_blueprint(child)
app.register_blueprint(parent)
app.register_blueprint(root)

@child.route('/leaf')
def leaf(): pass

@parent.route('')
def index(): pass

@root.route('x')
def x(): pass
`
	rtEqual(t, rtFound(source, obligations.Route), []string{"GET /parent/", "GET /parent/child/leaf", "GET /pos/x"}, "found")
	rtEqual(t, rtUnresolved(source, obligations.Route), nil, "sites")
}

func TestABlueprintMountedTwiceGivesOneRoutePerPrefix(t *testing.T) {
	source := `from flask import Flask, Blueprint
app = Flask(__name__)
bp = Blueprint('b', __name__)
app.register_blueprint(bp, url_prefix='/one')
app.register_blueprint(bp, url_prefix='/two', name='b2')

@bp.get('/x')
def x(): pass
`
	rtEqual(t, rtFound(source, obligations.Route), []string{"GET /one/x", "GET /two/x"}, "found")
	rtEqual(t, rtUnresolved(source, obligations.Route), nil, "sites")
}

func TestUnreadFlaskPrefixesLeaveRelativePathsAndSites(t *testing.T) {
	source := `from flask import Flask, Blueprint
from .config import PREFIX
from .app import app
loose = Blueprint('l', __name__, url_prefix='/loose')
dynamic = Blueprint('d', __name__, url_prefix=PREFIX)
elsewhere = Blueprint('e', __name__)
app.register_blueprint(elsewhere, url_prefix='/e')

@loose.route('/a')
def a(): pass

@dynamic.route('/b')
def b(): pass

@elsewhere.route('/c')
def c(): pass
`
	rtEqual(t, rtRoutesWithDetail(source), []string{
		"GET /b | handler b; relative to a mount prefix that was not read",
		"GET /e/c | handler c; relative to a mount prefix that was not read",
		"GET /loose/a | handler a; relative to a mount prefix that was not read",
	}, "routes")
	rtEqual(t, rtUnresolved(source, obligations.Route), []string{
		"app is not built in this file and may be mounted under a prefix; listed paths under it are relative",
		"dynamic has a prefix that is not a literal (url_prefix=PREFIX); listed paths under it are relative",
		"loose (prefix \"/loose\") is not mounted in this file; listed paths under it are relative",
	}, "sites")
}

func TestFastAPIRouterPrefixesAreComposedInAnyOrder(t *testing.T) {
	source := `from fastapi import FastAPI, APIRouter
app = FastAPI()
app.include_router(api, prefix='/api')
api = APIRouter()
api.include_router(items)
items = APIRouter(prefix='/items')
sub = APIRouter()
app.include_router(sub, prefix='/v1')

@items.get('/{id}')
def item(id): ...

@sub.post('/x')
def x(): ...
`
	rtEqual(t, rtFound(source, obligations.Route), []string{"GET /api/items/{id}", "POST /v1/x"}, "found")
	rtEqual(t, rtUnresolved(source, obligations.Route), nil, "sites")
}

func TestFastAPIPlainRouterAndInclude(t *testing.T) {
	source := `from fastapi import FastAPI, APIRouter
app = FastAPI()
router = APIRouter(prefix='/items')
app.include_router(router)

@router.get('/{id}')
def get_item(id): ...
`
	rtEqual(t, rtFound(source, obligations.Route), []string{"GET /items/{id}"}, "found")
	rtEqual(t, rtUnresolved(source, obligations.Route), nil, "sites")
}

func TestFastAPIRefusedAndComputedPrefixesAreSites(t *testing.T) {
	source := `from fastapi import FastAPI, APIRouter
import settings
app = FastAPI()
bad = APIRouter(prefix='/bad/')
computed = APIRouter(prefix='/c')
app.include_router(bad)
app.include_router(computed, prefix=settings.PREFIX)

@bad.get('/x')
def x(): ...

@computed.get('/y')
def y(): ...
`
	rtEqual(t, rtRoutesWithDetail(source), []string{"GET /c/y | handler y; relative to a mount prefix that was not read"}, "routes")
	rtEqual(t, rtUnresolved(source, obligations.Route), []string{
		"bad is mounted under prefix \"/bad/\", which fastapi refuses; listed paths under it are relative",
		"computed is mounted under a prefix that is not a literal (prefix=settings.PREFIX); listed paths under it are relative",
	}, "sites")
}

func TestStarletteNestedMountsAreComposed(t *testing.T) {
	source := `from starlette.applications import Starlette
from starlette.routing import Route, Mount, Router

inner = Mount('/inner/', routes=[Route('/leaf', leaf)])
users = Router(routes=[Route('/list', listing)])
app = Starlette(routes=[
    Mount('/m', routes=[Route('/inner', h), inner]),
    Mount('/users', app=users),
    Route('/', home),
])
`
	rtEqual(t, rtFound(source, obligations.Route), []string{"GET /", "GET /m/inner", "GET /m/inner/leaf", "GET /users/list"}, "found")
	rtEqual(t, rtUnresolved(source, obligations.Route), nil, "sites")
}

func TestAMountOutsideAnyAppIsRelative(t *testing.T) {
	source := `from starlette.routing import Route, Mount
api = Mount('/api', routes=[Route('/x', x)])
`
	rtEqual(t, rtRoutesWithDetail(source), []string{"GET /x | handler x; relative to a mount prefix that was not read"}, "routes")
	rtEqual(t, rtUnresolved(source, obligations.Route), []string{"Mount('/api') is not mounted in this file; listed paths under it are relative"}, "sites")
}

func TestStarletteAndFastAPIMountMethodsAreComposed(t *testing.T) {
	source := `from fastapi import FastAPI
app = FastAPI()
sub = FastAPI()
app.mount('/sub', sub)

@sub.get('/ping')
def ping(): ...
`
	// A mounted application is served only under its prefix.
	rtEqual(t, rtFound(source, obligations.Route), []string{"GET /sub/ping"}, "found")
	rtEqual(t, rtUnresolved(source, obligations.Route), nil, "sites")
}

func TestAiohttpSubappsAndRouteTablesAreComposed(t *testing.T) {
	source := `from aiohttp import web
routes = web.RouteTableDef()
app = web.Application()
admin = web.Application()
admin.add_routes([web.get('/users', users)])
admin.router.add_post('/ban', ban)
app.add_subapp('/admin/', admin)
app.add_routes(routes)

@routes.get('/home')
async def home(request): ...
`
	rtEqual(t, rtFound(source, obligations.Route), []string{"GET /admin/users", "GET /home", "POST /admin/ban"}, "found")
	rtEqual(t, rtUnresolved(source, obligations.Route), nil, "sites")
}

func TestMountCyclesAndDeepNestingStop(t *testing.T) {
	source := "from flask import Flask, Blueprint\na = Blueprint('a', __name__)\nb = Blueprint('b', __name__)\n" +
		"a.register_blueprint(b, url_prefix='/b')\nb.register_blueprint(a, url_prefix='/a')\n@a.route('/x')\ndef x(): pass\n"
	if !rtHasReason(source, obligations.Route, "form a cycle or nest too deeply") {
		t.Errorf("no cycle site: %v", rtRun(source).Unresolved)
	}
	// A chain of 40 nested blueprints stops without a panic.
	var b strings.Builder
	b.WriteString(source)
	for i := 0; i < 40; i++ {
		fmt.Fprintf(&b, "n%d = Blueprint('n%d', __name__)\nn%d.register_blueprint(n%d, url_prefix='/p')\n", i, i, i, i+1)
	}
	b.WriteString("n40 = Blueprint('n40', __name__)\n@n40.route('/deep')\ndef deep(): pass\n")
	for _, f := range rtRun(b.String()).Found {
		if strings.HasSuffix(f.Name, "/deep") && !strings.Contains(f.Detail, "relative") {
			t.Errorf("a deep route is not relative: %+v", f)
		}
	}
}

func TestStarletteRoutesAndMounts(t *testing.T) {
	source := `from starlette.applications import Starlette
from starlette.routing import Route, Mount, WebSocketRoute

routes = [
    Route('/', home),
    Route('/items', items, methods=['GET', 'POST']),
    WebSocketRoute('/ws', sock),
    Mount('/static', app=files),
]
app = Starlette(routes=routes)
app.add_route('/late', late, methods=['PATCH'])
`
	rtEqual(t, rtFound(source, obligations.Route), []string{"GET /", "GET /items", "PATCH /late", "POST /items", "WEBSOCKET /ws"}, "found")
	if n := len(rtUnresolved(source, obligations.Route)); n != 1 {
		t.Errorf("%d sites: %v", n, rtUnresolved(source, obligations.Route))
	}
}

func TestDjangoRoutesIncludesAndRegexes(t *testing.T) {
	source := `from django.urls import path, re_path, include
from django.urls import path as p

urlpatterns = [
    path('articles/', views.index, name='index'),
    p('', views.home),
    path('api/', include('api.urls')),
    re_path(r'^old/(?P<y>[0-9]+)/$', views.old),
    path(PREFIX + 'x/', views.x),
]
`
	rtEqual(t, rtFound(source, obligations.Route), []string{"ANY /", "ANY /articles/"}, "found")
	if d, _ := rtDetail(source, obligations.Route, "ANY /articles/"); d != `path literal "articles/"; view views.index` {
		t.Errorf("detail %q", d)
	}
	reasons := rtUnresolved(source, obligations.Route)
	if len(reasons) != 3 {
		t.Fatalf("%q", reasons)
	}
	if !rtHasReason(source, obligations.Route, "route is a regular expression") ||
		!rtHasReason(source, obligations.Route, "mounted under a prefix") ||
		!rtHasReason(source, obligations.Route, "route path is not a string literal") {
		t.Errorf("%q", reasons)
	}
}

func TestAPathFunctionThatIsNotDjangoIsNotARoute(t *testing.T) {
	rtEqual(t, rtFound("import os\nx = os.path('a/')\n", obligations.Route), nil, "os.path")
	rtEqual(t, rtFound("def path(a, b): pass\npath('a/', 1)\n", obligations.Route), nil, "own path")
}

func TestAiohttpRoutes(t *testing.T) {
	source := `from aiohttp import web

routes = web.RouteTableDef()

@routes.get('/hello')
async def hello(request): ...

@routes.route('PUT', '/put')
async def put(request): ...

app = web.Application()
app.add_routes([web.post('/submit', submit), web.view('/v', View)])
app.router.add_get('/ping', ping)
app.router.add_route('DELETE', '/gone', gone)
app.router.add_static('/files', 'dir')
app.router.add_resource('/res')
`
	rtEqual(t, rtFound(source, obligations.Route), []string{"ANY /v", "DELETE /gone", "GET /hello", "GET /ping", "POST /submit", "PUT /put"}, "found")
	if n := len(rtUnresolved(source, obligations.Route)); n != 2 {
		t.Errorf("%d sites: %v", n, rtUnresolved(source, obligations.Route))
	}
}

func TestRouteLikeCallsThatAreNotRoutesAreIgnored(t *testing.T) {
	source := `import requests
d = {}
a = d.get('/x')
b = requests.get('/users')
c = requests.post('/users', json={})
client.get('/other')
`
	rtEqual(t, rtFound(source, obligations.Route), nil, "found")
	rtEqual(t, rtUnresolved(source, obligations.Route), nil, "sites")
}

func TestRouteTextInStringsAndCommentsIsNotARoute(t *testing.T) {
	source := `from flask import Flask
app = Flask(__name__)
# @app.route('/commented')
DOC = "@app.route('/quoted')"
`
	rtEqual(t, rtFound(source, obligations.Route), nil, "found")
}

func TestADecoratedFunctionOnAnAppFromAnotherModuleIsStillARoute(t *testing.T) {
	rtEqual(t, rtFound("from .core import router\n\n@router.get('/things')\ndef things(): ...\n", obligations.Route), []string{"GET /things"}, "router")
	rtEqual(t, rtFound("from .core import app\n\n@app.route('/a', methods=['POST'])\ndef a(): ...\n", obligations.Route), []string{"POST /a"}, "flask-like")
}

func TestRawServersAreUnresolved(t *testing.T) {
	handler := `from http.server import BaseHTTPRequestHandler, HTTPServer

class H(BaseHTTPRequestHandler):
    def do_GET(self): pass

HTTPServer(('', 80), H).serve_forever()
`
	rtEqual(t, rtFound(handler, obligations.Route), nil, "handler found")
	if n := len(rtUnresolved(handler, obligations.Route)); n != 2 {
		t.Errorf("handler: %d sites", n)
	}
	for name, source := range map[string]string{
		"socketserver": "import socketserver\nclass H(socketserver.BaseRequestHandler): pass\n",
		"wsgi":         "def application(environ, start_response):\n    return []\n",
		"asgi":         "async def app(scope, receive, send):\n    pass\n",
	} {
		if n := len(rtUnresolved(source, obligations.Route)); n != 1 {
			t.Errorf("%s: %d sites", name, n)
		}
	}
}

func TestAWSGICallableInAFlaskFileIsNotReported(t *testing.T) {
	source := "from flask import Flask\napp = Flask(__name__)\ndef middleware(environ, start_response): pass\n"
	rtEqual(t, rtUnresolved(source, obligations.Route), nil, "sites")
}

func TestDeeplyNestedRoutesDoNotOverflowTheStack(t *testing.T) {
	_ = rtRun("x = " + strings.Repeat("(", 300) + "1" + strings.Repeat(")", 300) + "\n")
	_ = rtRun("x = " + strings.Join(make20000(), " + ") + "\n")
	const deep = 20000
	_ = rtRun("import django\nurlpatterns = " + strings.Repeat("[", deep) + "1" + strings.Repeat("]", deep) + "\n")
}

func make20000() []string {
	out := make([]string, 20000)
	for i := range out {
		out[i] = "a"
	}
	return out
}

// ---- origin of a route receiver ----------------------------------------------------------------

func TestAReceiverBuiltByAFrameworkGivesRoutesAndUnresolvedPaths(t *testing.T) {
	source := `from flask import Flask
app = Flask(__name__)
P = '/p'

@app.get('/ok')
def a(): ...

@app.get(P)
def b(): ...
`
	rtEqual(t, rtFound(source, obligations.Route), []string{"GET /ok"}, "found")
	rtEqual(t, rtUnresolved(source, obligations.Route), []string{"route path is not a string literal"}, "sites")
}

func TestAReceiverOfProvenOtherOriginIsNeverARoute(t *testing.T) {
	source := `import requests
import httpx
from flask import Flask
from requests import Session

app = Flask(__name__)
session = requests.Session()
other = Session()
cache = {}
stuff = dict()
client = httpx.Client()

requests.get('/x')
cache.get('/k')
session.get('/s')
client.post('/c')
@session.get('/deco')
def a(): ...
@other.route('/r')
def b(): ...
@cache.get('/k')
def c(): ...
@stuff.get(PATH)
def d(): ...
@requests.get('/direct')
def e(): ...
@'text'.route('/lit')
def f(): ...
`
	rtEqual(t, rtFound(source, obligations.Route), nil, "found")
	rtEqual(t, rtUnresolved(source, obligations.Route), nil, "sites")
}

func TestAReceiverOfUnknownOriginInAFrameworkFileGivesRoutesAndUnresolvedPaths(t *testing.T) {
	source := `from flask import Flask
from .core import app, router

@app.get('/lit')
def a(): ...

@app.route(PATH)
def b(): ...

def register(bp):
    @bp.post('/in-param')
    def c(): ...
    bp.add_url_rule('/rule', 'r', view)
    bp.add_url_rule(RULE, 'r2', view)

router.add_route('/late', late, methods=['PUT'])
router.add_route(LATE, late)
`
	rtEqual(t, rtFound(source, obligations.Route), []string{"GET /lit", "GET /rule", "POST /in-param", "PUT /late"}, "found")
	rtEqual(t, rtUnresolved(source, obligations.Route), []string{
		"route path is not a string literal", "route path is not a string literal", "route path is not a string literal",
	}, "sites")
}

func TestADjangoUrlpatternsThatIsNotALiteralListOfCallsIsUnresolved(t *testing.T) {
	literal := `from django.urls import path, re_path, include
urlpatterns = [path('a/', v), re_path(r'^b/$', v), path('c/', include('c.urls'))]
urlpatterns += [path('d/', v)]
`
	rtEqual(t, rtFound(literal, obligations.Route), []string{"ANY /a/", "ANY /d/"}, "literal")
	for _, body := range []string{
		"urlpatterns = base + [path('a/', v)]",
		"urlpatterns = [path(p, v) for p in paths]",
		"urlpatterns = [path('a/', v), *router.urls]",
		"urlpatterns += static('/m', document_root=R)",
		"urlpatterns = build_patterns()",
		"urlpatterns.extend(more)",
		"urlpatterns.append(make())",
	} {
		source := "from django.urls import path, include\n" + body + "\n"
		if !rtHasReason(source, obligations.Route, "urlpatterns is not built from a literal list") {
			t.Errorf("%s: %v", body, rtRun(source).Unresolved)
		}
	}
	looped := `from django.urls import path
urlpatterns = []
for name in names:
    urlpatterns.append(path(name + '/', v))
`
	rtEqual(t, rtUnresolved(looped, obligations.Route), []string{"route path is not a string literal"}, "looped")
	// Without Django imported, the name means nothing.
	rtEqual(t, rtUnresolved("urlpatterns = build()\n", obligations.Route), nil, "no django")
}

func TestADRFRouterRegisterIsAnUnresolvedRoute(t *testing.T) {
	for _, receiver := range []string{
		"from rest_framework.routers import DefaultRouter\nrouter = DefaultRouter()\n",
		"from rest_framework import routers\nr = routers.SimpleRouter()\nrouter = r\n",
	} {
		source := receiver + "router.register('users', UserViewSet)\n"
		rtEqual(t, rtUnresolved(source, obligations.Route), []string{"routes are generated by a DRF router"}, receiver)
	}
	other := "from rest_framework.routers import DefaultRouter\nregistry = Thing()\nregistry.register('x', y)\n"
	rtEqual(t, rtUnresolved(other, obligations.Route), nil, "other")
}

func TestFlaskDecoratorsCalledByHandAreRoutes(t *testing.T) {
	source := `from flask import Flask
app = Flask(__name__)
def secret(): pass
def form(): pass
app.get('/g')(secret)
app.route('/x', methods=['POST', 'PUT'])(form)
`
	rtEqual(t, rtFound(source, obligations.Route), []string{"GET /g", "POST /x", "PUT /x"}, "found")
	if d, _ := rtDetail(source, obligations.Route, "GET /g"); d != "handler secret" {
		t.Errorf("detail %q", d)
	}
}

func TestRoutesOnObjectsFromElsewhereAreNeverDropped(t *testing.T) {
	factory := `import views
def register(app):
    app.add_url_rule('/login', view_func=views.login)
    @app.route('/home')
    def home(): pass
`
	rtEqual(t, rtFound(factory, obligations.Route), []string{"GET /home", "GET /login"}, "factory")
	relative := `from .web import bp
from . import views
@bp.get('items')
def items(): pass
bp.add_api_route('stats', views.stats)
bp.add_route('x', views.x)
`
	rtEqual(t, rtFound(relative, obligations.Route), nil, "relative found")
	site := "a route may be declared on an object whose origin is not known in this file"
	rtEqual(t, rtUnresolved(relative, obligations.Route), []string{site, site, site}, "relative sites")
}

func TestAComputedRouteMethodIsASite(t *testing.T) {
	reason := "route method is computed (getattr); the routes it declares are not enumerated"
	computed := `from fastapi import APIRouter
router = APIRouter()
def h(): pass
for m in ('get', 'post'):
    getattr(router, m)('/x')(h)
`
	rtEqual(t, rtUnresolved(computed, obligations.Route), []string{reason}, "computed")
	param := "def setup(app, method, view):\n    getattr(app, method)('/y')(view)\n"
	rtEqual(t, rtUnresolved(param, obligations.Route), []string{reason}, "param")
}

func TestADjangoViewThatIsAnIncludeWithoutIncludeIsMountedUnderAPrefix(t *testing.T) {
	admin := `from django.contrib import admin
from django.urls import path
urlpatterns = [path('admin/', admin.site.urls), path('x/', views.x)]
`
	rtEqual(t, rtFound(admin, obligations.Route), []string{"ANY /x/"}, "admin found")
	rtEqual(t, rtUnresolved(admin, obligations.Route), []string{
		"routes are mounted under a prefix (path() view admin.site.urls); listed paths under it are relative",
	}, "admin sites")
	tuple := `from django.urls import path
api_patterns = [path('items/', views.items)]
urlpatterns = [path('api/', (api_patterns, 'api', 'api'))]
`
	rtEqual(t, rtFound(tuple, obligations.Route), []string{"ANY /api/items/"}, "tuple found")
	rtEqual(t, rtUnresolved(tuple, obligations.Route), nil, "tuple sites")
	list := `from django.urls import path
urlpatterns = [path('api/', [path('a/', v), path('b/', w)])]
`
	// A list in the file made of path(): tracked, no site, and nothing at the root.
	rtEqual(t, rtFound(list, obligations.Route), []string{"ANY /api/a/", "ANY /api/b/"}, "list found")
	rtEqual(t, rtUnresolved(list, obligations.Route), nil, "list sites")
	unknownCall := `from django.urls import path, re_path
urlpatterns = [path('p/', make_urls()), re_path(r'^r/', other.urls)]
`
	rtEqual(t, rtFound(unknownCall, obligations.Route), nil, "unknown found")
	if !rtHasReason(unknownCall, obligations.Route, "path() view make_urls()") ||
		!rtHasReason(unknownCall, obligations.Route, "route is a regular expression") {
		t.Errorf("%q", rtUnresolved(unknownCall, obligations.Route))
	}
	// Control: an ordinary view stays a route, with no site.
	plain := "from django.urls import path\nurlpatterns = [path('x/', views.x)]\n"
	rtEqual(t, rtFound(plain, obligations.Route), []string{"ANY /x/"}, "plain found")
	rtEqual(t, rtUnresolved(plain, obligations.Route), nil, "plain sites")
}

func TestARouteDecoratorAliasDeclaresRoutes(t *testing.T) {
	flask := `from flask import Flask
app = Flask(__name__)
route = app.route
@route('/a')
def a(): pass
@app.route('/b')
def b(): pass
`
	rtEqual(t, rtFound(flask, obligations.Route), []string{"GET /a", "GET /b"}, "flask")
	fastapi := `from fastapi import FastAPI
app = FastAPI()
get = app.get
post = app.post
@get('/g')
def g(): pass
@post('/p')
def p(): pass
`
	rtEqual(t, rtFound(fastapi, obligations.Route), []string{"GET /g", "POST /p"}, "fastapi found")
	rtEqual(t, rtUnresolved(fastapi, obligations.Route), nil, "fastapi sites")
	// A route method passed as a value: a site.
	passed := "from flask import Flask\napp = Flask(__name__)\nregister(app.route)\n"
	rtEqual(t, rtUnresolved(passed, obligations.Route), []string{
		"route method app.route is used as a value; the routes it declares are not enumerated",
	}, "passed")
}

func TestStdlibServersOutsideHTTPServerAreSites(t *testing.T) {
	xmlrpc := `from xmlrpc.server import SimpleXMLRPCServer
server = SimpleXMLRPCServer(('localhost', 8000))
server.register_function(pow)
server.serve_forever()
`
	rtEqual(t, rtUnresolved(xmlrpc, obligations.Route), []string{
		"a server is started with xmlrpc.server.SimpleXMLRPCServer; what it serves is not enumerated",
	}, "xmlrpc")
	for _, source := range []string{
		"import socketserver\ns = socketserver.ThreadingTCPServer(('', 1), H)\n",
		"from wsgiref.simple_server import make_server\nmake_server('', 8000, app).serve_forever()\n",
		"import asyncio\nasync def main():\n    await asyncio.start_server(handle, '0.0.0.0', 8888)\n",
		"import socket\ns = socket.socket()\ns.bind(('', 1))\ns.listen()\nc, a = s.accept()\n",
		"import socket\ns = socket.create_server(('', 1))\n",
		"import asyncio\nasync def m(loop):\n    await loop.create_server(P, port=1)\n",
	} {
		if len(rtUnresolved(source, obligations.Route)) == 0 {
			t.Errorf("no site: %q", source)
		}
		rtEqual(t, rtFound(source, obligations.Route), nil, source)
	}
	// Control: an xmlrpc client does not open a server.
	client := "import xmlrpc.client\np = xmlrpc.client.ServerProxy('http://x')\n"
	rtEqual(t, rtUnresolved(client, obligations.Route), nil, "client")
}
