package apphttp

import "testing"

func TestRouteForPicksTheMostLiteralLedgerRoute(t *testing.T) {
	ledger := []string{"GET /api/articles", "GET /api/articles/feed", "GET /api/articles/{slug}", "DELETE /api/articles/{slug}/comments/{id:int}", "ANY /api/*", "GET /"}
	for _, c := range []struct{ method, path, want string }{
		{"GET", "/api/articles", "GET /api/articles"},
		{"GET", "/api/articles/feed", "GET /api/articles/feed"},
		{"GET", "/api/articles/how-to", "GET /api/articles/{slug}"},
		{"HEAD", "/api/articles/how-to", "GET /api/articles/{slug}"},
		{"DELETE", "/api/articles/a/comments/7", "DELETE /api/articles/{slug}/comments/{id:int}"},
		{"POST", "/api/articles", "ANY /api/*"},
		{"GET", "/", "GET /"},
		// No ledger route fits: the request itself.
		{"GET", "/other", "GET /other"},
		// Trailing slashes are ignored, as Laravel and most routers do.
		{"GET", "/api/articles//", "GET /api/articles"},
	} {
		if got := routeFor(ledger, c.method, c.path); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.method, c.path, got, c.want)
		}
	}
	if got := routeFor(nil, "GET", "/x"); got != "GET /x" {
		t.Errorf("no ledger: %q", got)
	}
}
