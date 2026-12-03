package ts

import (
	sitter "github.com/tree-sitter/go-tree-sitter"
)

// Routes: express, fastify, koa, hono and the other servers. The reference is `ts/routes.rs`.

type routeState struct{}

func (c *collector) initRoutes()                          {}
func (c *collector) trackOriginAssignment(n *sitter.Node) {}
func (c *collector) routeCall(n *sitter.Node)             {}
func (c *collector) serverCall(n *sitter.Node)            {}
func (c *collector) routerOptionsNew(n *sitter.Node)      {}

// chainRouteArg is the path argument of `app.route(path)` when init is such a call (possibly a
// chain of verbs after it); nil otherwise.
func (c *collector) chainRouteArg(init *sitter.Node) *sitter.Node { return nil }
