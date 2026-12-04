package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"

	"app/handlers/health"
)

// Bare registers the routes outside the web and api groups: no session, no CSRF check, no
// prefix (a health check, a webhook). Until the lift it ends with the fallback to the original,
// which Laravel Go reaches only when no other route matches.
func Bare(route *routing.Router, cfg *config.Config) {
	route.Get("/up", health.Up)
	ToOriginal(route, cfg) // go-anything: every request no route answers goes to the original; `app lift` removes this line
}
