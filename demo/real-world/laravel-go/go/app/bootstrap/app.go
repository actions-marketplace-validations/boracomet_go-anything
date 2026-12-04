// Package bootstrap holds the application's options, as in every Laravel Go app.
package bootstrap

import (
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/mysql"
	"go.laravel.com/db/postgres"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/middleware"

	"app/routes"
)

// Options are the application's routes, middleware and database drivers. Until the lift, a bare
// route marks every request that web.go and api.go do not answer for the original
// (routes/original.go). The database is the one the original uses: DATABASE_URL (sqlite:path,
// postgres://..., mysql://...). The settings are the process environment over this
// application's own .env (Root), never the original's .env: Laravel Go reads the same names as
// Laravel with other values.
func Options() laravel.Options {
	return laravel.Options{
		Env: config.ReadEnv(Root()),
		Routes: laravel.Routes{
			Web:  routes.Web,
			API:  routes.API,
			Bare: routes.Bare,
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			// Laravel (PHP) sends no security headers and checks no host unless the app asks, and
			// its CORS middleware follows config/cors.php: port what the original sends, since
			// Laravel Go's CORS answers Vary: Origin on every request.
			m.Remove(middleware.SecurityHeaders{}, middleware.TrustHosts{}, middleware.HandleCORS{})
		},
		Configure: func(cfg *config.Config, env *config.Env) {
			// This app's own folder, not the working directory: Laravel Go serves files from
			// <base>/public, and the original's public/ holds its PHP.
			cfg.App.BasePath = Root()
		},
		Drivers: []db.Driver{sqlite.Driver, postgres.Driver, mysql.Driver},
	}
}
