package obligations_test

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
)

// The routes of the TS/JS surface detector: express, fastify, koa, hono and the others, mounted
// routers and their prefixes, file conventions and a path compared by hand. Port of the route
// tests of rust-anything's src/obligations/ts/tests.rs, and of the route parts of
// tests/obligations_ts.rs, obligations_ts_leaks.rs and obligations_surface.rs.
//
// The unit tests read the surface of one file straight from the registered `ts-surface` detector
// (what the reference's `surface()` returns); the end to end ones go through the registry on a
// temporary repository. Only routes are asserted: the other families belong to other tests.

// bq writes the backtick of a JS template literal in a Go raw string: `´` stands for it.
func bq(s string) string { return strings.ReplaceAll(s, "´", "`") }

// rtSurface is the surface the TS detector reads in one file.
func rtSurface(t *testing.T, path, src string) obligations.Surface {
	t.Helper()
	for _, d := range obligations.DetectorsFor(core.LangTS) {
		if d.Name() == "ts-surface" {
			return d.Detect(&obligations.File{Path: path, Source: []byte(src), Lang: core.LangTS})
		}
	}
	t.Fatal("the ts-surface detector is not registered")
	return obligations.Surface{}
}

func rtRun(t *testing.T, src string) obligations.Surface { return rtSurface(t, "src/app.ts", src) }

func rtRunJS(t *testing.T, src string) obligations.Surface { return rtSurface(t, "src/app.js", src) }

// rtItems are the routes found, sorted.
func rtItems(s obligations.Surface) []string {
	out := []string{}
	for _, f := range s.Found {
		if f.Family == obligations.Route {
			out = append(out, f.Name)
		}
	}
	sort.Strings(out)
	return out
}

// rtReasons are the reasons of the unenumerated route sites, in order.
func rtReasons(s obligations.Surface) []string {
	out := []string{}
	for _, u := range s.Unresolved {
		if u.Family == obligations.Route {
			out = append(out, u.Reason)
		}
	}
	return out
}

func rtDetail(s obligations.Surface, name string) string {
	for _, f := range s.Found {
		if f.Family == obligations.Route && f.Name == name {
			return f.Detail
		}
	}
	return "<no such route>"
}

func rtEq(t *testing.T, label string, got, want []string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("%s:\n got %q\nwant %q", label, got, want)
	}
}

func rtNothingUnresolved(t *testing.T, label string, s obligations.Surface) {
	t.Helper()
	if r := rtReasons(s); len(r) != 0 {
		t.Errorf("%s: unresolved %q", label, r)
	}
}

func rtNoRoutes(t *testing.T, label string, s obligations.Surface) {
	t.Helper()
	if r := rtItems(s); len(r) != 0 {
		t.Errorf("%s: found %q", label, r)
	}
}

func rtRecognises(s obligations.Surface, f obligations.Family, name string) bool {
	for _, r := range s.Recognised {
		if r.Family == f && r.Name == name {
			return true
		}
	}
	return false
}

func rtHasReason(s obligations.Surface, start string) bool {
	for _, r := range rtReasons(s) {
		if strings.HasPrefix(r, start) {
			return true
		}
	}
	return false
}

const (
	rtNotLiteral = "route path is not a string literal"
	rtByHand     = "the path is matched by hand"
	rtRawServer  = "requests are handled by a raw http server; routes cannot be enumerated"
	rtRelative   = "relative to a mount prefix that was not read"
)

func rtPrefixSite(p string) string {
	return fmt.Sprintf("routes are mounted under a prefix \"%s\"; listed paths under it are relative", p)
}

// --- routes ---

const rtExpress = `
import express from "express";
const app = express();
const router = express.Router();
app.get("/users/:id", getUser);
app.post("/users", (req, res) => res.end());
app.del("/users/:id", remove);
router.all("*", fallback);
app.get(["/a", "/b"], h);
app.route("/items").get(list).post(create);
app.use("/api", router);
app.get("settings");
`

func TestRoutesExpressRoutesArraysAndRouteChains(t *testing.T) {
	s := rtRun(t, rtExpress)
	rtEq(t, "routes", rtItems(s), []string{"ALL *", "DELETE /users/:id", "GET /a", "GET /b", "GET /items", "GET /users/:id", "POST /items", "POST /users"})
	if d := rtDetail(s, "GET /users/:id"); d != "getUser" {
		t.Errorf("detail %q", d)
	}
	if !rtRecognises(s, obligations.Route, "express") {
		t.Errorf("express is not recognised: %v", s.Recognised)
	}
}

func TestRoutesMountingUnderAPrefixIsUnresolvedAndSaysSo(t *testing.T) {
	rtEq(t, "reasons", rtReasons(rtRun(t, rtExpress)), []string{rtPrefixSite("/api")})
}

func TestRoutesInACjsExpressFile(t *testing.T) {
	s := rtSurface(t, "server.js", "const express = require('express');\nconst app = express();\napp.get('/ping', (req, res) => res.send('ok'));")
	rtEq(t, "routes", rtItems(s), []string{"GET /ping"})
	rtNothingUnresolved(t, "cjs", s)
}

func TestRoutesNonRouteCallsAreNotReported(t *testing.T) {
	s := rtRun(t, `
        import express from "express";
        const map = new Map();
        map.get("/x");
        client.get("/users");
        headers.get("accept", def);
        app.get("not/a/path", handler);
    `)
	rtNoRoutes(t, "non routes", s)
	rtNothingUnresolved(t, "non routes", s)
}

func TestRoutesHttpClientCallsWithoutAFrameworkImportAreNotRoutes(t *testing.T) {
	s := rtRun(t, `
        import axios from "axios";
        const client = axios.create();
        client.get("/users");
        client.post("/users", body);
    `)
	rtNoRoutes(t, "client", s)
	rtNothingUnresolved(t, "client", s)
}

func TestRoutesDynamicRoutePathsAreUnresolved(t *testing.T) {
	s := rtRun(t, bq(`
        import express from "express";
        const app = express();
        app.get(path, handler);
        app.get(´/v${v}/x´, handler);
        app.get("/a" + suffix, handler);
        app.get(/^\/re/, handler);
        app.get(["/ok", dynamic], handler);
        app.route(base).get(list);
        app.get("/fine", handler);
    `))
	rtEq(t, "routes", rtItems(s), []string{"GET /fine", "GET /ok"})
	if n := len(rtReasons(s)); n != 6 {
		t.Errorf("%d sites: %q", n, rtReasons(s))
	}
}

func TestRoutesFastifyRoutesObjectsAndRegisterPrefix(t *testing.T) {
	s := rtRun(t, `
        import Fastify from "fastify";
        const fastify = Fastify();
        fastify.get("/health", async () => ({}));
        fastify.route({ method: "GET", url: "/a", handler: ha });
        fastify.route({ method: ["PUT", "PATCH"], url: "/b", handler });
        fastify.route({ method, url: "/c" });
        fastify.register(plugin, { prefix: "/v1" });
        fastify.register(other);
    `)
	rtEq(t, "routes", rtItems(s), []string{"GET /a", "GET /health", "PATCH /b", "PUT /b"})
	if n := len(rtReasons(s)); n != 2 {
		t.Errorf("%d sites: %q", n, rtReasons(s))
	}
	if !rtRecognises(s, obligations.Route, "fastify") {
		t.Errorf("fastify is not recognised: %v", s.Recognised)
	}
}

func TestRoutesHapiRoutesSingleAndArrays(t *testing.T) {
	s := rtRun(t, `
        const Hapi = require("@hapi/hapi");
        const server = Hapi.server();
        server.route({ method: "GET", path: "/users/{id}", handler: h });
        server.route([{ method: "post", path: "/users" }, { method: "*", path: "/any" }]);
        server.route(routes);
    `)
	rtEq(t, "routes", rtItems(s), []string{"ALL /any", "GET /users/{id}", "POST /users"})
	if n := len(rtReasons(s)); n != 1 {
		t.Errorf("%d sites: %q", n, rtReasons(s))
	}
}

func TestRoutesHonoRoutesOnMountAndBasePath(t *testing.T) {
	s := rtRun(t, `
        import { Hono } from "hono";
        import { cors } from "hono/cors";
        const app = new Hono();
        app.get("/", (c) => c.text("hi"));
        app.on(["GET", "POST"], "/multi", h);
        app.route("/books", books);
        const sub = new Hono().basePath("/api");
    `)
	rtEq(t, "routes", rtItems(s), []string{"GET /", "GET /multi", "POST /multi"})
	// `books` comes from elsewhere: its prefix stays a site. `basePath` on an application created
	// here is followed and leaves nothing behind.
	rtEq(t, "reasons", rtReasons(s), []string{rtPrefixSite("/books")})
}

func TestRoutesKoaRouterNamedRoutesAndPrefix(t *testing.T) {
	s := rtRun(t, `
        import Router from "@koa/router";
        const router = new Router({ prefix: "/api" });
        router.get("user", "/users/:id", handler);
        router.get("/plain", handler);
    `)
	// The router's literal prefix is composed in; the router is not mounted here, so its paths
	// stay relative to the mount in another file.
	rtEq(t, "routes", rtItems(s), []string{"GET /api/plain", "GET /api/users/:id"})
	if d := rtDetail(s, "GET /api/plain"); d != "handler; "+rtRelative {
		t.Errorf("detail %q", d)
	}
	rtNothingUnresolved(t, "koa", s)
}

func TestRoutesOtherFrameworksAreReadToo(t *testing.T) {
	for _, c := range []struct{ pkg, call string }{
		{"@tinyhttp/app", "app.get('/t', h)"},
		{"restify", "server.get('/t', h)"},
		{"polka", "app.get('/t', h)"},
		{"itty-router", "router.get('/t', h)"},
		{"koa-router", "router.get('/t', h)"},
	} {
		s := rtRun(t, fmt.Sprintf("import x from '%s';\n%s;", c.pkg, c.call))
		rtEq(t, c.pkg, rtItems(s), []string{"GET /t"})
	}
}

func TestRoutesARawHttpServerIsUnresolved(t *testing.T) {
	for _, src := range []string{
		"import http from 'node:http';\nhttp.createServer((req, res) => res.end()).listen(1);",
		"const http = require('http');\nhttp.createServer(handler);",
		"import { createServer } from 'https';\ncreateServer(opts, handler);",
		"import * as http2 from 'node:http2';\nhttp2.createSecureServer(opts, h);",
		"require('http').createServer(h);",
		"Bun.serve({ fetch() {} });",
		"Deno.serve((req) => new Response());",
	} {
		rtEq(t, src, rtReasons(rtRun(t, src)), []string{rtRawServer})
	}
}

func TestRoutesAFrameworkAppOnARawServerIsNotARawServer(t *testing.T) {
	s := rtRun(t, "import http from 'http';\nimport express from 'express';\nconst app = express();\napp.get('/x', h);\nhttp.createServer(app).listen(1);")
	rtEq(t, "routes", rtItems(s), []string{"GET /x"})
	rtNothingUnresolved(t, "raw server", s)
}

func TestRoutesNetCreateServerIsNotAnHttpServer(t *testing.T) {
	rtNothingUnresolved(t, "net", rtRun(t, "import net from 'node:net';\nnet.createServer(c => {});"))
}

func TestRoutesTypescriptSyntaxIsRead(t *testing.T) {
	s := rtRun(t, `
        import express, { Request } from "express";
        const app: express.Express = express();
        app.get("/typed", (req: Request, res): void => { const p = process.env.TYPED as string; });
    `)
	rtEq(t, "routes", rtItems(s), []string{"GET /typed"})
}

func TestRoutesRecognisedNamesTheFramework(t *testing.T) {
	s := rtRun(t, "import express from 'express';\nimport { parseArgs } from 'util';\nexpress().get('/a', h);\nparseArgs({options:{a:{}}});\nconst x = process.env.X;")
	if !rtRecognises(s, obligations.Route, "express") {
		t.Errorf("recognised: %v", s.Recognised)
	}
}

// --- origin of a route's receiver ---

func TestRoutesAReceiverMadeByTheFrameworkIsARouteLiteralOrNot(t *testing.T) {
	s := rtRun(t, bq(`
        import express, { Router } from "express";
        import { Hono } from "hono";
        const app = express();
        const r = Router();
        const h = new Hono();
        let late;
        late = express();
        app.get("/a", handler);
        r.get("/b", handler);
        h.get("/c", handler);
        late.get("/d", handler);
        app.get(dynamic, handler);
        r.post(´/x/${id}´, handler);
        h.get(other, handler);
        late.get(other2, handler);
    `))
	rtEq(t, "routes", rtItems(s), []string{"GET /a", "GET /b", "GET /c", "GET /d"})
	if n := len(rtReasons(s)); n != 4 {
		t.Errorf("%d sites: %q", n, rtReasons(s))
	}
}

func TestRoutesAReceiverProvedNotToBeTheFrameworkIsIgnored(t *testing.T) {
	s := rtRun(t, `
        import express from "express";
        import LRU from "lru-cache";
        import axios from "axios";
        const app = express();
        const cache = new LRU();
        const map = new Map();
        const lit = { get() {} };
        const client = axios.create();
        cache.get("/key", fallback);
        cache.get(key, fallback);
        map.get("/m", fallback);
        map.get(key, fallback);
        lit.get("/l", fallback);
        client.get("/users", cfg);
        client.get(url, cfg);
        app.get("/real", handler);
    `)
	rtEq(t, "routes", rtItems(s), []string{"GET /real"})
	rtNothingUnresolved(t, "proved not framework", s)
}

func TestRoutesAReceiverOfUnknownOriginIsARouteWhenTheCallHasARouteShape(t *testing.T) {
	s := rtRun(t, `
        import express from "express";
        import { shared } from "./shared";
        export function mount(v1, other) {
          v1.get("/lit", handler);
          v1.get(path, (req, res) => res.end());
          shared.get("/imported", handler);
          this.router.get(dyn, handler);
          other.get(key, 0);
          other.get("/not-a-route", 0);
          other.get("accept", handler);
        }
    `)
	// On an object of unknown origin, only literal data after the path makes it a plain access
	// (`other.get("/not-a-route", 0)`); a handler keeps the route, marked, and a computed path in
	// an express file is a site.
	rtEq(t, "routes", rtItems(s), []string{"GET /imported", "GET /lit"})
	if d := rtDetail(s, "GET /lit"); d != "handler; receiver of unknown origin" {
		t.Errorf("detail %q", d)
	}
	rtEq(t, "reasons", rtReasons(s), []string{
		rtNotLiteral, rtNotLiteral,
		"2 route(s) declared on an object whose origin is not known; they may not be routes",
	})
}

// --- an origin is proven only for a name bound once ---

func TestRoutesANameBoundTwiceHasNoProvenOrigin(t *testing.T) {
	s := rtRun(t, "import express from 'express';\nconst cache = new Map();\nfunction mount(cache) { cache.get(path, handler); }")
	if n := len(rtReasons(s)); n != 1 {
		t.Errorf("%d sites: %q", n, rtReasons(s))
	}
	rtNoRoutes(t, "bound twice", s)
}

func TestRoutesANameBoundOnceKeepsItsProvenOrigin(t *testing.T) {
	s := rtRun(t, "import express from 'express';\nconst cache = new Map();\ncache.get('/k', h);")
	rtNoRoutes(t, "bound once", s)
	rtNothingUnresolved(t, "bound once", s)
}

func TestRoutesACatchOrArrowParameterOrSecondDeclarationMakesTheOriginUnknown(t *testing.T) {
	for _, src := range []string{
		"import express from 'express'; const c = new Map(); try {} catch (c) { c.get(p, h); }",
		"import express from 'express'; const c = new Map(); const f = (c) => c.get(p, h);",
		"import express from 'express'; var c = new Map(); { var c = 1; } c.get(p, h);",
	} {
		if n := len(rtReasons(rtRun(t, src))); n != 1 {
			t.Errorf("%s: %d sites", src, n)
		}
	}
}

func TestRoutesAReassignmentToAnotherOriginMakesTheOriginUnknown(t *testing.T) {
	s := rtRun(t, "import express from 'express'; let x; x = new Map(); x = express(); x.get('/a', h); x.get(p, h);")
	// Unknown origin: the shape of a route is enough to list it, marked; a computed path is not
	// enumerated.
	rtEq(t, "routes", rtItems(s), []string{"GET /a"})
	if d := rtDetail(s, "GET /a"); d != "h; receiver of unknown origin" {
		t.Errorf("detail %q", d)
	}
	if n := len(rtReasons(s)); n != 2 {
		t.Errorf("%d sites: %q", n, rtReasons(s))
	}
	s = rtRun(t, "import express from 'express'; let x; x = new Map(); x.get('/a', h); x.get(p, h);")
	rtNoRoutes(t, "map", s)
	rtNothingUnresolved(t, "map", s)
	s = rtRun(t, "import express from 'express'; let x; x = express(); x = express.Router(); x.get('/a', h);")
	rtEq(t, "routes", rtItems(s), []string{"GET /a"})
}

// --- routes on a receiver of unknown origin, in any file ---

func TestRoutesARouterRequiredFromAnotherFileGivesRoutesWithoutAFrameworkImport(t *testing.T) {
	s := rtRun(t, "const router = require('./router');\nrouter.delete('/items/:id', h);")
	rtEq(t, "require", rtItems(s), []string{"DELETE /items/:id"})
	s = rtRun(t, "import router from './router';\nrouter.post('/items', (req, res) => {});\nrouter.get('x', h);")
	rtEq(t, "import", rtItems(s), []string{"POST /items"})
	s = rtRun(t, "function mount(r) { r.get('/a', h); }\nclass A { m() { this.router.put('/b', async () => {}); } }")
	rtEq(t, "param", rtItems(s), []string{"GET /a", "PUT /b"})
}

func TestRoutesAComputedPathOnAnUnknownObjectIsASiteUnlessALiteralFollows(t *testing.T) {
	s := rtRun(t, "import router from './router';\nrouter.get(path, (req, res) => {});")
	if n := len(rtReasons(s)); n != 1 {
		t.Errorf("%d sites: %q", n, rtReasons(s))
	}
	// A plain name can be a handler (`app.get(PATH, list)`): a site, even if that makes one too
	// many for `map.get(key, fallback)`. A literal is never a function.
	s = rtRun(t, "const map = getMap();\nmap.get(key, cb);\nmap.get(key, 3);\nmap.get(key, { a });")
	rtEq(t, "reasons", rtReasons(s), []string{rtNotLiteral})
	rtNoRoutes(t, "map", s)
	// The router received as a parameter in a file without a framework, with or without another
	// package.
	for _, src := range []string{
		"module.exports = (app) => { app.post(ROUTES.login, login); };",
		"const _ = require('lodash');\nmodule.exports = (app) => { app.post(ROUTES.login, login); };",
		"module.exports = (app) => { app.get(path, ...handlers); };",
		"module.exports = (app) => { app.get(path, [auth, list]); };",
	} {
		s := rtRun(t, src)
		if n := len(rtReasons(s)); n != 1 {
			t.Errorf("%s: %d sites: %q", src, n, rtReasons(s))
		}
		rtNoRoutes(t, src, s)
	}
	// fastify: the handler is in the options object.
	s = rtRun(t, "module.exports = async (fastify) => { fastify.get('/x', { schema, handler }); };")
	rtEq(t, "fastify", rtItems(s), []string{"GET /x"})
	s = rtRun(t, "module.exports = async (fastify) => { fastify.get(path, { handler }); };")
	if n := len(rtReasons(s)); n != 1 {
		t.Errorf("%d sites: %q", n, rtReasons(s))
	}
	s = rtRun(t, "import express from 'express';\nfunction f(map) { map.get(key, cb); }")
	if n := len(rtReasons(s)); n != 1 {
		t.Errorf("%d sites: %q", n, rtReasons(s))
	}
}

func TestRoutesALiteralWithoutLeadingSlashOnAnUnknownReceiverIsIgnored(t *testing.T) {
	s := rtRun(t, "function f(cache) { cache.get('key', h); }")
	rtNoRoutes(t, "cache", s)
	rtNothingUnresolved(t, "cache", s)
	s = rtRun(t, "import express from 'express'; const cache = new Map(); cache.get('/k', h);")
	rtNoRoutes(t, "map", s)
	rtNothingUnresolved(t, "map", s)
}

// --- servers without a detector and hand-written routing ---

func TestRoutesServersWithoutADetectorAreReportedAtUse(t *testing.T) {
	for _, c := range []struct{ pkg, src string }{
		{"@nestjs/common", "import { Controller, Get } from '@nestjs/common';\n@Controller('x') class A { @Get() f() {} }"},
		{"h3", "import { createApp } from 'h3';\ncreateApp();"},
		{"@trpc/server", "import { initTRPC } from '@trpc/server';\ninitTRPC.create();"},
		{"apollo-server-express", "import { ApolloServer } from 'apollo-server-express';\nnew ApolloServer({});"},
		{"socket.io", "import { Server } from 'socket.io';\nnew Server();"},
		{"ws", "import { WebSocketServer } from 'ws';\nnew WebSocketServer({});"},
		{"elysia", "import { Elysia } from 'elysia';\nnew Elysia();"},
		{"@adonisjs/core", "import router from '@adonisjs/core';\nrouter.x();"},
		{"moleculer", "import { ServiceBroker } from 'moleculer';\nnew ServiceBroker();"},
	} {
		rtEq(t, c.pkg, rtReasons(rtRun(t, c.src)), []string{fmt.Sprintf("routes are declared by %s, which has no detector", c.pkg)})
	}
	rtNothingUnresolved(t, "import only", rtRun(t, "import { Controller } from '@nestjs/common';"))
}

func TestRoutesFileBasedRoutesAreReportedFromThePath(t *testing.T) {
	for _, c := range []struct{ path, convention string }{
		{"app/api/users/route.ts", "app/**/route"},
		{"src/app/api/users/route.js", "app/**/route"},
		{"pages/api/users.ts", "pages/api/**"},
		{"src/pages/api/users/[id].ts", "pages/api/**"},
		{"src/routes/api/+server.ts", "**/+server"},
		{"app/routes/users.tsx", "app/routes/**"},
		{"src/routes/blog/+page.server.ts", "src/routes/**/+page.server"},
	} {
		rtEq(t, c.path, rtReasons(rtSurface(t, c.path, "export const x = 1;")), []string{"file-based route (" + c.convention + ")"})
	}
	for _, p := range []string{"src/app.ts", "src/lib/route.ts", "page.tsx", "src/pages/index.ts"} {
		rtNothingUnresolved(t, p, rtSurface(t, p, "export const x = 1;"))
	}
}

func TestRoutesHandWrittenRoutingIsReportedInAServerFile(t *testing.T) {
	for _, src := range []string{
		"import Koa from 'koa'; const app = new Koa(); app.use(ctx => { if (ctx.path === '/ping') ctx.body = 1; });",
		"import http from 'http'; http.createServer((req, res) => { if (req.url == '/a') {} });",
		"import http from 'http'; http.createServer((req, res) => { switch (req.url) { case '/a': break; } });",
		"import http from 'http'; http.createServer((req, res) => { if (req.url.startsWith('/api')) {} });",
		"import http from 'http'; http.createServer((req, res) => { if (/^\\/x/.test(req.url)) {} });",
		"import http from 'node:http'; http.createServer((req, res) => { req.url.match(/x/); });",
		"import express from 'express'; const a = (req) => req.path !== '/health';",
		"import express from 'express'; const a = (req) => req.originalUrl.includes('/x');",
		"import Koa from 'koa'; const a = (ctx) => ctx.request.path === '/x' || ctx.request.url === '/y' || ctx.url === '/z';",
		"import http from 'http'; const a = (request) => request.url === '/x';",
		"import http from 'http'; const a = (req) => new URL(req.url, 'http://x').pathname === '/x';",
		"import http from 'http'; const a = (req) => { const { pathname } = new URL(req.url, 'http://x'); return pathname === '/x'; };",
		"import http from 'http'; const a = (req) => { const u = new URL(req.url, 'http://x'); return u.pathname === '/x'; };",
		"import http from 'http'; const a = (req) => { const p = req.url; return p === '/x'; };",
	} {
		s := rtRun(t, src)
		found := false
		for _, r := range rtReasons(s) {
			found = found || r == rtByHand
		}
		if !found {
			t.Errorf("%s: %q", src, rtReasons(s))
		}
	}
}

func TestRoutesComparingAPathInAFileWithoutAServerIsNotRouting(t *testing.T) {
	rtNothingUnresolved(t, "no server", rtRun(t, "const a = (req) => req.url === '/x';"))
	rtNothingUnresolved(t, "method", rtRun(t, "import http from 'http'; const a = (req) => req.method === 'GET';"))
}

func TestRoutesARawHttpServerIsStillReported(t *testing.T) {
	rtEq(t, "raw", rtReasons(rtRun(t, "import http from 'http'; http.createServer((req, res) => res.end());")), []string{rtRawServer})
}

// --- depth ---

func TestRoutesAVeryDeepChainGivesSitesNotACrash(t *testing.T) {
	routes := strings.Repeat(".get('/a', h)", 300)
	s := rtRun(t, "import express from 'express'; express()"+routes+";")
	if len(s.Found) == 0 {
		t.Errorf("a chain of routes found nothing")
	}
	deep := strings.Repeat("a.", 300)
	s = rtRun(t, "import express from 'express'; "+deep+"b.get(p, h);")
	if len(s.Unresolved) == 0 {
		t.Errorf("a deep receiver left no site")
	}
}

func TestRoutesNextStyleFileConventionsEachGiveTheirOwnSite(t *testing.T) {
	next := "import { NextResponse } from 'next/server';\nexport const x = NextResponse;"
	for _, c := range []struct{ path, src, convention string }{
		{"app/dashboard/page.tsx", "export default function P() {}", "app/**/page"},
		{"src/app/page.jsx", "export default function P() {}", "app/**/page"},
		{"pages/about.tsx", "import Link from 'next/link';\nexport default Link;", "pages/**"},
		{"src/pages/blog/[id].ts", "import React from 'react';\nexport default React;", "pages/**"},
		{"middleware.ts", next, "middleware"},
		{"src/middleware.js", next, "middleware"},
		{"server/api/users.get.ts", "export default 1;", "server/api/**"},
		{"server/routes/health.ts", "export default 1;", "server/routes/**"},
		{"server/middleware/auth.ts", "export default 1;", "server/middleware/**"},
	} {
		s := rtSurface(t, c.path, c.src)
		rtEq(t, c.path, rtReasons(s), []string{"file-based route (" + c.convention + ")"})
		if len(s.Unresolved) > 0 && s.Unresolved[0].Line != 1 {
			t.Errorf("%s: line %d", c.path, s.Unresolved[0].Line)
		}
	}
}

func TestRoutesFilesOutsideEveryConventionGiveNoSite(t *testing.T) {
	for _, c := range []struct{ path, src string }{
		{"pages/about.tsx", "export default function A() {}"},
		{"src/pages/_app.tsx", "import React from 'react';\nexport default React;"},
		{"pages/_document.tsx", "import React from 'react';\nexport default React;"},
		{"middleware.ts", "export default 1;"},
		{"lib/middleware.ts", "import { x } from 'next/server';\nexport default x;"},
		{"components/Nav.tsx", "import Link from 'next/link';\nexport const Nav = () => Link;"},
	} {
		rtNothingUnresolved(t, c.path, rtSurface(t, c.path, c.src))
	}
}

func TestRoutesNextUrlPathnameIsMatchedByHand(t *testing.T) {
	s := rtRun(t, "import { NextResponse } from 'next/server';\nimport http from 'http';\nexport const m = (request) => request.nextUrl.pathname === '/a';")
	found := false
	for _, r := range rtReasons(s) {
		found = found || r == rtByHand
	}
	if !found {
		t.Errorf("%q", rtReasons(s))
	}
}

// --- mount prefixes ---

func TestRoutesAPrefixHeldByAConstantOrAnArrayIsAMountSite(t *testing.T) {
	s := rtRunJS(t, `const express = require('express');
const users = require('./users');
const API_PREFIX = '/api/v1';
const app = express();
app.use(API_PREFIX, users);
app.use(['/admin', '/staff'], users);`)
	rtEq(t, "reasons", rtReasons(s), []string{
		rtPrefixSite("/api/v1"),
		"routes are mounted under the prefixes \"/admin\", \"/staff\"; listed paths under them are relative",
	})
}

func TestRoutesAPrefixThatIsNotALiteralIsAMountSite(t *testing.T) {
	for _, prefix := range []string{
		"PREFIX", "config.prefix", "getPrefix()", "path.join('/a', 'b')", "process.env.PREFIX",
		"flag ? '/a' : '/b'", "BASE + '/v1'", "PREFIX || '/x'", "[PREFIX, '/b']", "settings.get('prefix')", "LET_PREFIX",
	} {
		s := rtRunJS(t, fmt.Sprintf(`import express from 'express';
import path from 'node:path';
import settings from 'config';
import { PREFIX } from './config';
import users from './users';
let LET_PREFIX = '/x';
const app = express();
app.use(%s, users);`, prefix))
		if n := len(rtReasons(s)); n != 1 {
			t.Errorf("%s: %d sites: %q", prefix, n, rtReasons(s))
		}
		if !rtHasReason(s, "routes are mounted under a prefix") {
			t.Errorf("%s: %q", prefix, rtReasons(s))
		}
	}
	// Outside a framework file, on a router received as a parameter.
	s := rtRunJS(t, "import { PREFIX } from './config';\nexport default (router) => { router.use(PREFIX, sub); };")
	rtEq(t, "param", rtReasons(s), []string{"routes are mounted under a prefix that is not a string literal; listed paths under it are relative"})
}

func TestRoutesMiddlewareBeforeARouterIsNotAPrefix(t *testing.T) {
	s := rtRunJS(t, `import express from 'express';
import cors from 'cors';
import helmet from 'helmet';
import passport from 'passport';
import users from './users';
const app = express();
const api = express.Router();
const limiter = rateLimit({ max: 10 });
function auth(req, res, next) { next(); }
const log = (req, res, next) => next();
app.use(cors(), users);
app.use(helmet(), express.json(), users);
app.use(express.json(), users);
app.use(auth, users);
app.use(log, users);
app.use(api, users);
app.use([auth, log], users);
app.use((req, res, next) => next(), users);
app.use('/', users);
app.use(passport.initialize(), users);
passport.use('local', strategy);
passport.use(STRATEGY_NAME, strategy);
app.use(users);
import rateLimit from 'express-rate-limit';`)
	rtEq(t, "reasons", rtReasons(s), []string{})
}

func TestRoutesEveryHttpMethodExpressRegistersIsARoute(t *testing.T) {
	s := rtRunJS(t, `import express from 'express';
const app = express();
app.search('/s', h);
app.trace('/t', h);
app.copy('/c', h);
app.propfind('/p', h);
app['m-search']('/m', h);
app.route('/doc').get(h).purge(h);
const r = express.Router();
r.lock('/l', h);`)
	rtEq(t, "routes", rtItems(s), []string{"COPY /c", "GET /doc", "LOCK /l", "M-SEARCH /m", "PROPFIND /p", "PURGE /doc", "SEARCH /s", "TRACE /t"})
	rtNothingUnresolved(t, "verbs", s)
}

func TestRoutesRestifyOptsIsAnOptionsRoute(t *testing.T) {
	s := rtRun(t, "import restify from 'restify';\nconst server = restify.createServer();\nserver.opts('/a', h);\nserver.del('/b', h);")
	rtEq(t, "routes", rtItems(s), []string{"DELETE /b", "OPTIONS /a"})
	rtNothingUnresolved(t, "restify", s)
}

func TestRoutesARarerMethodOnAnObjectOfUnknownOriginIsASiteNotARoute(t *testing.T) {
	// `fs.copy`, `client.lock`: the name of a rare HTTP method is used elsewhere too.
	s := rtRun(t, `import express from 'express';
export function setup(fs, router) {
  router.copy('/a', handler);
  fs.copy('/src', '/dst');
  fs.move('/a', '/b');
  fn.bind(this);
  handler.bind(null, '/x');
}`)
	rtNoRoutes(t, "rarer", s)
	rtEq(t, "reasons", rtReasons(s), []string{"route-shaped call to .copy() on an object of unknown origin; only some frameworks declare COPY routes this way"})
}

func TestRoutesAnotherMethodCalledWithAPathOnAFrameworkObjectIsASite(t *testing.T) {
	s := rtRun(t, `import { AutoRouter } from 'itty-router';
const router = AutoRouter();
router.anything('/x', h);
router.fetch('/y', init);`)
	rtEq(t, "reasons", rtReasons(s), []string{"route-shaped call to .anything() on a server framework object, a method the detector does not read"})
	// Methods known not to declare a route, and a first argument that is not a path, do nothing.
	s = rtRun(t, `import express from 'express';
const app = express();
app.listen('/tmp/app.sock', () => {});
app.set('views', dir);
app.engine('html', render);
app.param('id', load);
app.disable('x-powered-by');`)
	rtNothingUnresolved(t, "not routes", s)
}

func TestRoutesKoaRouterRedirectDeclaresARouteOnItsSource(t *testing.T) {
	s := rtRun(t, `import Router from '@koa/router';
const router = new Router();
router.redirect('/old', '/new');
router.redirect('home', '/new');
router.redirect(OLD, '/new');
export default async (ctx) => { ctx.redirect('/login'); };`)
	rtEq(t, "routes", rtItems(s), []string{"ALL /old"})
	// The router is not mounted anywhere here: the path is relative to its mount.
	if d := rtDetail(s, "ALL /old"); d != "redirect to /new; "+rtRelative {
		t.Errorf("detail %q", d)
	}
	rtEq(t, "reasons", rtReasons(s), []string{"redirect source is a route name, so its path cannot be listed", rtNotLiteral})
}

func TestRoutesHonoMountHandsAPathToAnotherApplication(t *testing.T) {
	s := rtRun(t, "import { Hono } from 'hono';\nconst app = new Hono();\napp.mount('/legacy', legacy.fetch);")
	rtEq(t, "reasons", rtReasons(s), []string{"requests under \"/legacy\" are handled by a mounted application, whose routes cannot be enumerated"})
}

func TestRoutesBoundCalledAndAppliedRouteMethodsAreRoutes(t *testing.T) {
	s := rtRun(t, `import express from 'express';
const app = express();
const get = app.get.bind(app);
get('/bound', h);
const post = app.post.bind(app, '/prebound');
post(h);
app.post.call(app, '/called', h);
app.put.apply(app, ['/applied', h]);
app.get.call(app, 'env');
const { patch } = app;
patch('/destructured', h);`)
	rtEq(t, "routes", rtItems(s), []string{"GET /bound", "PATCH /destructured", "POST /called", "POST /prebound", "PUT /applied"})
	rtNothingUnresolved(t, "bound", s)
}

func TestRoutesRouteMethodsPassedOnOrCalledWithComputedPathsAreSites(t *testing.T) {
	s := rtRun(t, `import express from 'express';
const app = express();
register(app.get.bind(app));
app.post.apply(app, args);
app.post.call(app, path, h);
const get = app.get.bind(app);
get(path, h);
app.use.call(app, '/x', r);`)
	rtNoRoutes(t, "passed on", s)
	if n := len(rtReasons(s)); n != 5 {
		t.Errorf("%d sites: %q", n, rtReasons(s))
	}
	// Control: `bind` and `call` outside a framework object are not routes.
	s = rtRun(t, `import express from 'express';
const m = new Map();
const g = m.get.bind(m);
g('/k', 1);
fn.call(null, '/x', h);`)
	rtNoRoutes(t, "control", s)
}

func TestRoutesARouteHeldInAVariableDeclaresItsVerbs(t *testing.T) {
	s := rtRun(t, `import express from 'express';
const app = express();
const doc = app.route('/doc');
doc.get(show).post(save);
const other = app.route(PATH);
other.delete(remove);`)
	rtEq(t, "routes", rtItems(s), []string{"GET /doc", "POST /doc"})
	rtEq(t, "reasons", rtReasons(s), []string{rtNotLiteral})
}

func TestRoutesASpreadRouteCallIsASiteEvenAlone(t *testing.T) {
	s := rtRun(t, `import express from 'express';
const app = express();
app.get(...args);
new Map().get(...k);`)
	rtEq(t, "reasons", rtReasons(s), []string{rtNotLiteral})
}

func TestRoutesExpressStaticServesPathsThatCannotBeListed(t *testing.T) {
	s := rtRun(t, `import express from 'express';
const app = express();
app.use(express.static('public'));
app.use('/assets', require('express').static(dir));`)
	rtEq(t, "reasons", rtReasons(s), []string{
		"files under \"public\" are served by express.static; their paths cannot be enumerated",
		"files are served by express.static from a directory that is not a string literal; their paths cannot be enumerated",
		rtPrefixSite("/assets"),
	})
}

func TestRoutesRouterAndPluginOptionsThatAreNotLiteralMayHoldAPrefix(t *testing.T) {
	s := rtRun(t, `import Router from '@koa/router';
const a = new Router(options);
const b = new Router({ ...options });
const c = new Router({ methods: ['GET'] });`)
	if n := len(rtReasons(s)); n != 2 {
		t.Errorf("%d sites: %q", n, rtReasons(s))
	}
	s = rtRun(t, `import Fastify from 'fastify';
const app = Fastify();
app.register(plugin, opts);
app.register(plugin, { routes: { prefix: '/v2' } });
app.register(cors, { origin: true });
app.register(plugin);`)
	rtEq(t, "reasons", rtReasons(s), []string{
		"plugin options are not an object literal, so a path prefix cannot be ruled out",
		rtPrefixSite("/v2"),
	})
}

func TestRoutesAnExpressRouterMountedInTheSameFileTakesThePrefixWhateverTheOrder(t *testing.T) {
	s := rtRun(t, `
        import express from "express";
        const app = express();
        app.use("/api", router);
        app.use(express.json());
        const router = express.Router();
        router.get("/users", handler);
        router.get("/", handler);
    `)
	rtEq(t, "routes", rtItems(s), []string{"GET /api", "GET /api/users"})
	if d := rtDetail(s, "GET /api/users"); d != "handler" {
		t.Errorf("detail %q", d)
	}
	rtNothingUnresolved(t, "mounted", s)
}

func TestRoutesARouterUnderSeveralPrefixesAndChainedMountsGivesEachComposedPath(t *testing.T) {
	s := rtRun(t, `
        const express = require("express");
        const app = express();
        const v1 = express.Router();
        const users = express.Router();
        users.get("/me", h);
        v1.use("/users", users);
        app.use(["/api", "/v1/"], v1);
        app.get("/health", h);
    `)
	rtEq(t, "routes", rtItems(s), []string{"GET /api/users/me", "GET /health", "GET /v1/users/me"})
	rtNothingUnresolved(t, "chained", s)
}

func TestRoutesAMountThatCannotBeFollowedKeepsTheRelativePathAndItsSite(t *testing.T) {
	s := rtRun(t, `
        import express from "express";
        const app = express();
        const router = express.Router();
        router.get("/u", h);
        router.get("*", h);
        app.use(PREFIX, router);
        const other = express.Router();
        other.get("/o", h);
        app.use("/x", other);
        app.use("/x", other);
        const fallback = express.Router();
        fallback.all("*", h);
        app.use("/f", fallback);
    `)
	rtEq(t, "routes", rtItems(s), []string{"ALL *", "GET *", "GET /u", "GET /x/o"})
	if d := rtDetail(s, "GET /u"); d != "h; "+rtRelative {
		t.Errorf("detail %q", d)
	}
	rtEq(t, "reasons", rtReasons(s), []string{
		"routes are mounted under a prefix that is not a string literal; listed paths under it are relative",
		rtPrefixSite("/f"),
	})
}

func TestRoutesMountsThatFormACycleEndWithARelativePath(t *testing.T) {
	s := rtRun(t, `
        import express from "express";
        const a = express.Router();
        const b = express.Router();
        a.use("/b", b);
        b.use("/a", a);
        a.get("/z", h);
    `)
	rtEq(t, "routes", rtItems(s), []string{"GET /z"})
	if d := rtDetail(s, "GET /z"); d != "h; "+rtRelative {
		t.Errorf("detail %q", d)
	}
	rtEq(t, "reasons", rtReasons(s), []string{"1 route(s) sit under mounts that form a cycle or nest too deeply; listed paths under them are relative"})
}

func TestRoutesAFastifyPrefixWithoutALeadingSlashGetsOne(t *testing.T) {
	s := rtRun(t, `
        import Fastify from "fastify";
        const app = Fastify();
        app.register(async (inst) => {
          inst.get("/b", h);
          inst.get("/", h);
          inst.register(async (deep) => { deep.get("/c", h); }, { prefix: "x" });
        }, { prefix: "v1" });
        app.register(async (inst) => { inst.get("/s", h); }, { prefix: "/v2/" });
    `)
	rtEq(t, "routes", rtItems(s), []string{"GET /v1", "GET /v1/b", "GET /v1/x/c", "GET /v2/s"})
	rtNothingUnresolved(t, "fastify", s)
}

func TestRoutesFastifyJoinsTheRouteOnceUnderTheComposedPrefix(t *testing.T) {
	// fastify serves `/v1/`, not `/v1`: the composed prefix `/v1/` keeps its trailing slash.
	s := rtRun(t, `
        import Fastify from "fastify";
        const app = Fastify();
        app.register(async (inst) => {
          inst.register(async (deep) => {
            deep.get("/", h);
            deep.get("/c", h);
          }, { prefix: "/" });
        }, { prefix: "v1" });
    `)
	rtEq(t, "routes", rtItems(s), []string{"GET /v1/", "GET /v1/c"})
	rtNothingUnresolved(t, "fastify", s)
}

func TestRoutesAFastifyJoinThatDependsOnTheMajorVersionIsASite(t *testing.T) {
	// `/v1/` above `x`: `/v1//x/c` under fastify 4, `/v1/x/c` under fastify 5.
	s := rtRun(t, `
        import Fastify from "fastify";
        const app = Fastify();
        app.register(async (inst) => {
          inst.register(async (deep) => { deep.get("/c", h); }, { prefix: "x" });
        }, { prefix: "/v1/" });
    `)
	rtEq(t, "routes", rtItems(s), []string{"GET /x/c"})
	if d := rtDetail(s, "GET /x/c"); d != "h; "+rtRelative {
		t.Errorf("detail %q", d)
	}
	rtEq(t, "reasons", rtReasons(s), []string{rtPrefixSite("/v1/")})
}

func TestRoutesKoaRouterPrefixesAndNestedRoutersAreComposed(t *testing.T) {
	s := rtRun(t, `
        import Koa from "koa";
        import Router from "@koa/router";
        const app = new Koa();
        const router = new Router({ prefix: "/api" });
        const r2 = new Router();
        r2.get("/y", h);
        router.get("/x", h);
        router.use("/nested", r2.routes());
        app.use(router.routes()).use(router.allowedMethods());
        const r3 = new Router();
        r3.prefix("/v3/");
        r3.get("/", h);
        app.use(r3.routes());
    `)
	rtEq(t, "routes", rtItems(s), []string{"GET /api/nested/y", "GET /api/x", "GET /v3"})
	if d := rtDetail(s, "GET /api/x"); d != "h" {
		t.Errorf("detail %q", d)
	}
	rtNothingUnresolved(t, "koa", s)
}

func TestRoutesAFastifyInlinePluginTakesItsPrefix(t *testing.T) {
	s := rtRun(t, `
        import Fastify from "fastify";
        const app = Fastify();
        app.register(async (inst) => {
          inst.get("/b", h);
          inst.get("/", h);
        }, { prefix: "/v1" });
        app.register(async function (api) { api.post("/c", h); });
        app.register(external, { prefix: "/ext" });
        app.get("/root", h);
    `)
	rtEq(t, "routes", rtItems(s), []string{"GET /root", "GET /v1", "GET /v1/b", "POST /c"})
	rtEq(t, "reasons", rtReasons(s), []string{rtPrefixSite("/ext")})
}

func TestRoutesHonoBasePathAndRouteAreComposed(t *testing.T) {
	s := rtRun(t, `
        import { Hono } from "hono";
        const app = new Hono();
        const api = new Hono().basePath("/api").get("/z", h);
        const books = new Hono();
        books.get("/", h);
        books.get("/:id", h);
        app.route("/books", books);
    `)
	rtEq(t, "routes", rtItems(s), []string{"GET /api/z", "GET /books", "GET /books/:id"})
	if d := rtDetail(s, "GET /books"); d != "h" {
		t.Errorf("detail %q", d)
	}
	rtNothingUnresolved(t, "hono", s)
}

// --- routes on an object of unknown origin ---

func TestRoutesLiteralArgumentsOnAnUnknownReceiverAreNotARoute(t *testing.T) {
	s := rtRun(t, `
        import express from "express";
        export async function download(sftp) {
          await sftp.get("/remote/report.csv", "/tmp/report.csv");
          await sftp.put("/tmp/a", "/remote/a", { mode: 0o644 }, ["x", 1, null, true]);
        }
    `)
	rtNoRoutes(t, "sftp", s)
	rtNothingUnresolved(t, "sftp", s)
}

func TestRoutesOnAnUnknownReceiverAreMarkedWithOneSitePerFile(t *testing.T) {
	s := rtRun(t, `
        import express from "express";
        export function mount(r) {
          r.get("/x", h);
          r.post("/y", (req, res) => res.end());
        }
    `)
	rtEq(t, "routes", rtItems(s), []string{"GET /x", "POST /y"})
	if d := rtDetail(s, "GET /x"); d != "h; receiver of unknown origin" {
		t.Errorf("detail %q", d)
	}
	if d := rtDetail(s, "POST /y"); d != "receiver of unknown origin" {
		t.Errorf("detail %q", d)
	}
	rtEq(t, "reasons", rtReasons(s), []string{"2 route(s) declared on an object whose origin is not known; they may not be routes"})
}

// --- end to end, through the registry ---

func rtSites(l *obligations.Ledger, f obligations.Family) [][2]string {
	var out [][2]string
	for _, u := range l.Unresolved {
		if u.Family == f {
			out = append(out, [2]string{u.Site, u.Reason})
		}
	}
	return out
}

const rtServerTS = `import express from "express";

const app = express();
const prefix = process.env.API_PREFIX ?? "/api";

app.get("/health", (_req, res) => res.send("ok"));
app.get("/users/:id", getUser);
app.post("/users", createUser);
app.delete("/users/:id", removeUser);
app.get(` + "`${prefix}/status`" + `, status);

function getUser(_req: unknown, res: { send(s: string): void }) {
  res.send("user");
}
function createUser(_req: unknown, res: { send(s: string): void }) {
  res.send("created");
}
function removeUser(_req: unknown, res: { send(s: string): void }) {
  res.send("removed");
}
function status(_req: unknown, res: { send(s: string): void }) {
  res.send(process.env.STATUS_TEXT ?? "up");
}

app.listen(Number(process.env.PORT ?? 3000));
`

func TestRoutesAnExpressAppWithADynamicPathIsPartialAndNamesTheSite(t *testing.T) {
	l := build(t, tsRepo(t, map[string]string{"src/server.ts": rtServerTS}), core.LangTS)
	rtEq(t, "ids", ids(l, obligations.Route), []string{
		"route:src/server.ts#DELETE /users/:id", "route:src/server.ts#GET /health",
		"route:src/server.ts#GET /users/:id", "route:src/server.ts#POST /users",
	})
	if c := family(l, obligations.Route).Completeness; c != obligations.Partial {
		t.Errorf("completeness %s", c)
	}
	sites := rtSites(l, obligations.Route)
	if len(sites) != 1 || sites[0] != [2]string{"src/server.ts:10", rtNotLiteral} {
		t.Errorf("sites %v", sites)
	}
	for _, o := range l.Of(obligations.Route) {
		if o.Name == "GET /users/:id" {
			if o.Site != "src/server.ts:7" || o.Detail == nil || *o.Detail != "getUser" {
				t.Errorf("GET /users/:id: site %s detail %v", o.Site, o.Detail)
			}
		}
	}
}

func TestRoutesMountedUnderAConstantOrAnArrayPrefixLeaveSitesInline(t *testing.T) {
	l := build(t, tsRepo(t, map[string]string{
		"src/app.js": `const express = require('express');
const { execSync } = require('child_process');
const users = require('./users');

const API_PREFIX = '/api/v1';
const app = express();
app.use(API_PREFIX, users);
app.use(['/admin', '/staff'], users);

execSync('pg_dump "$DATABASE_URL" > /tmp/dump.sql');

async function main() {
  const { env } = await import('node:process');
  app.listen(env.PORT);
}

main();
`,
		"src/users.js": `const express = require('express');

const router = express.Router();
router.get('/users', (req, res) => res.json([]));

module.exports = router;
`,
	}), core.LangTS)
	rtEq(t, "ids", ids(l, obligations.Route), []string{"route:src/users.js#GET /users"})
	for _, o := range l.Of(obligations.Route) {
		if o.Detail == nil || *o.Detail != rtRelative {
			t.Errorf("detail %v", o.Detail)
		}
	}
	if !family(l, obligations.Route).Completeness.IsOpen() {
		t.Errorf("route family is %s", family(l, obligations.Route).Completeness)
	}
	want := [][2]string{
		{"src/app.js:7", rtPrefixSite("/api/v1")},
		{"src/app.js:8", "routes are mounted under the prefixes \"/admin\", \"/staff\"; listed paths under them are relative"},
	}
	got := rtSites(l, obligations.Route)
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("sites\n got %v\nwant %v", got, want)
	}
}

func TestRoutesARouteOnARouterRequiredFromAnotherModuleIsListed(t *testing.T) {
	l := build(t, tsRepo(t, map[string]string{
		"src/router.js": "const express = require('express');\nmodule.exports = express.Router();\n",
		"src/routes.js": "const router = require('./router');\nrouter.delete('/items/:id', (req, res) => res.end());\n",
		"src/app.js": "const express = require('express');\nconst app = express();\nrequire('./routes');\n" +
			"app.get('/health', (req, res) => res.end());\napp.use(require('./router'));\napp.listen(3000);\n",
	}), core.LangTS)
	rtEq(t, "ids", ids(l, obligations.Route), []string{"route:src/app.js#GET /health", "route:src/routes.js#DELETE /items/:id"})
}

func TestRoutesAFileBasedRouteIsASiteAndTheFamilyApplies(t *testing.T) {
	l := build(t, tsRepo(t, map[string]string{
		"app/api/users/route.ts": "export async function GET() { return Response.json([]); }\n",
	}), core.LangTS)
	if r := ids(l, obligations.Route); len(r) != 0 {
		t.Errorf("routes %v", r)
	}
	if c := family(l, obligations.Route).Completeness; c != obligations.Unknown {
		t.Errorf("completeness %s", c)
	}
	sites := rtSites(l, obligations.Route)
	if len(sites) != 1 || sites[0][0] != "app/api/users/route.ts:1" || !strings.HasPrefix(sites[0][1], "file-based route (") {
		t.Errorf("sites %v", sites)
	}
}

func TestRoutesAPathMatchedByHandInAMiddlewareIsASite(t *testing.T) {
	l := build(t, tsRepo(t, map[string]string{
		"src/server.js": "const Koa = require('koa');\nconst app = new Koa();\napp.use((ctx) => {\n  if (ctx.path === '/ping') ctx.body = 'pong';\n});\napp.listen(3000);\n",
	}), core.LangTS)
	if !family(l, obligations.Route).Completeness.IsOpen() {
		t.Errorf("route family is %s", family(l, obligations.Route).Completeness)
	}
	found := false
	for _, s := range rtSites(l, obligations.Route) {
		found = found || s == [2]string{"src/server.js:4", rtByHand}
	}
	if !found {
		t.Errorf("sites %v", rtSites(l, obligations.Route))
	}
}

func TestRoutesAUiComponentOfAFileRoutedFrameworkIsNotARouteSite(t *testing.T) {
	l := build(t, tsRepo(t, map[string]string{
		"src/links.ts": "import Link from 'next/link';\nexport const HomeLink = Link;\n",
	}), core.LangTS)
	if s := rtSites(l, obligations.Route); len(s) != 0 {
		t.Errorf("sites %v", s)
	}
}

func TestRoutesAClientFromAnotherPackageIsNeverARoute(t *testing.T) {
	l := build(t, tsRepo(t, map[string]string{
		"src/client.js": "import memjs from \"memjs\";\n" +
			"export function fetchUser(client, id) {\n" +
			"  client.get(\"/users/\" + id, (err, v) => v);\n" +
			"  client.get(\"/cache\", (err, v) => v);\n" +
			"}\n" +
			"export const shared = memjs.createClient();\n" +
			"shared.get(\"/session\", (err, v) => v);\n",
		"src/api.js": "import axios from \"axios\";\nexport const load = () => axios.get(\"/api\");\n",
	}), core.LangTS)
	if r := ids(l, obligations.Route); len(r) != 0 {
		t.Errorf("routes %v", r)
	}
	// The computed path (`"/users/" + id`) may be a route: it stays a site, like the two literal
	// paths. (The fourth site of the reference is the `memjs` package itself, which the packages
	// concern reports.)
	sites := rtSites(l, obligations.Route)
	n := 0
	for _, s := range sites {
		if strings.HasPrefix(s[0], "src/client.js:") && strings.HasPrefix(s[1], "route-shaped call on an object") {
			n++
		}
		if strings.HasPrefix(s[0], "src/api.js") {
			t.Errorf("a site in api.js: %v", s)
		}
	}
	if n != 3 {
		t.Errorf("%d route-shaped sites in client.js: %v", n, sites)
	}
	if !family(l, obligations.Route).Completeness.IsOpen() {
		t.Errorf("route family is %s", family(l, obligations.Route).Completeness)
	}
}

// --- forms of the tree-sitter reading that the reference's oxc tests do not name ---

func TestRoutesOptionalChainingWrappersAndComputedVerbNamesAreRead(t *testing.T) {
	s := rtRunJS(t, "import express from 'express'; const app = express(); app?.get('/a', h); (app as any).get('/b', h); app!.get('/c', h); app['post']('/d', h);")
	rtEq(t, "routes", rtItems(s), []string{"GET /a", "GET /b", "GET /c", "POST /d"})
	rtNothingUnresolved(t, "wrappers", s)
}

func TestRoutesACompoundAssignmentOfARouterNameStopsTheMountFromBeingFollowed(t *testing.T) {
	// `r ||= other`: the reference's visit sees every assignment operator, the name stands for two
	// values, so the mount under `/x` stays a site and `r`'s route is not given the prefix.
	s := rtRunJS(t, "import express from 'express'; let r = express.Router(); r ||= other; const app = express(); app.use('/x', r); r.get('/y', h);")
	rtEq(t, "routes", rtItems(s), []string{"GET /y"})
	rtEq(t, "reasons", rtReasons(s), []string{rtPrefixSite("/x")})
}

func TestRoutesAKoaRouterCalledWithoutNewKeepsItsPrefix(t *testing.T) {
	s := rtRunJS(t, "import Router from '@koa/router'; const r = Router({prefix: '/p'}); r.get('/a', h);")
	rtEq(t, "routes", rtItems(s), []string{"GET /p/a"})
}

func TestRoutesTheHandlerIsTheNameOfTheLastArgument(t *testing.T) {
	s := rtRunJS(t, "import express from 'express'; const app = express(); app.get('/a', async function (req, res) {}); app.get('/b', ctrl.list); app.get('/c', ...mws, h);")
	rtEq(t, "routes", rtItems(s), []string{"GET /a", "GET /b", "GET /c"})
	for name, want := range map[string]string{"GET /a": "", "GET /b": "list", "GET /c": "h"} {
		if d := rtDetail(s, name); d != want {
			t.Errorf("%s: detail %q, want %q", name, d, want)
		}
	}
}
