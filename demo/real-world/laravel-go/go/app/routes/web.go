package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"
)

// Web registers the routes of routes/web.php ported to Laravel Go, for every request. A route
// registered here answers in Go; every other request still falls back to the original
// (routes/original.go). Port one route at a time: a handler in handlers/<resource>, a line here,
// then `go-anything app replay . --build go/app/bin/<binary>` until it passes with that route answered in Go.
func Web(route *routing.Router, cfg *config.Config) {
}
