// Package health answers the two health checks: the original's /api/health and Laravel's /up.
package health

import (
	_ "embed"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/web"

	"app/conduit"
)

// API is routes/api.php's `Route::get('health', fn() => new Response('OK'))`.
func API(r *web.Request) *web.Response { return conduit.HTML("OK") }

// up is the page Laravel's health route renders (vendor/laravel/framework's health-up view, MIT),
// as the original serves it.
//
//go:embed up.html
var up string

// Up is Laravel's /up.
func Up(r *web.Request) *web.Response {
	start := time.Now()
	ms := strconv.FormatInt(time.Since(start).Round(time.Millisecond).Milliseconds(), 10)
	return conduit.HTML(strings.Replace(up, "{{ms}}", ms+"ms.", 1))
}

// NotFound is Laravel's 404 for a path under /api that no route matches, as a client that wants
// JSON gets it: "The route api/nope could not be found."
func NotFound(r *web.Request) *web.Response {
	return conduit.Message(404, "The route "+strings.TrimPrefix(r.URL.Path, "/")+" could not be found.")
}
