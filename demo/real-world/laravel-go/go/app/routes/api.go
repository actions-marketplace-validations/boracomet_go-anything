package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"

	"app/conduit"
	"app/handlers/articles"
	"app/handlers/comments"
	"app/handlers/favorites"
	"app/handlers/follows"
	"app/handlers/health"
	"app/handlers/profiles"
	"app/handlers/users"
)

// API registers the routes of routes/api.php ported to Laravel Go, for requests under /api
// (Laravel Go adds the prefix, as Laravel does for routes/api.php). A route registered here
// answers in Go; every other request still falls back to the original (routes/original.go).
func API(route *routing.Router, cfg *config.Config) {
	api := route.Middleware(conduit.CORS)
	api.Get("/health", health.API)
	api.Get("/tags", articles.Tags)

	anyone := api.Middleware(conduit.Authenticate)
	member := api.Middleware(conduit.Guard)

	anyone.Get("/articles", articles.Index)
	member.Post("/articles", articles.Store)
	member.Get("/articles/feed", articles.Feed)
	anyone.Get("/articles/{slug}", articles.Show)
	member.Middleware(articles.CanChange).Put("/articles/{slug}", articles.Update)
	member.Middleware(articles.CanChange).Delete("/articles/{slug}", articles.Destroy)

	member.Post("/articles/{slug}/favorite", favorites.Store)
	member.Delete("/articles/{slug}/favorite", favorites.Destroy)

	anyone.Get("/articles/{slug}/comments", comments.Index)
	member.Post("/articles/{slug}/comments", comments.Store)
	member.Middleware(comments.CanDelete).Delete("/articles/{slug}/comments/{commentId}", comments.Destroy)

	member.Get("/user", users.Show)
	member.Put("/user", users.Update)
	api.Post("/users", users.Store)
	api.Post("/users/login", users.Login)

	anyone.Get("/profiles/{username}", profiles.Show)
	member.Post("/profiles/{username}/follow", follows.Store)
	member.Delete("/profiles/{username}/follow", follows.Destroy)

	// Every route of routes/api.php is ported: Laravel's 404 for the rest of /api is too.
	api.Fallback(health.NotFound)
}
