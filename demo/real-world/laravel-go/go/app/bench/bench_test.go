// Package bench times the ported handlers in process: the Laravel Go app's ServeHTTP on a recorded
// request, no network, so the numbers are the handler's and the framework's alone.
package bench

import (
	"net/http"
	"net/http/httptest"
	"testing"

	laravel "go.laravel.com"

	"app/bootstrap"
)

func serve(b *testing.B, path string) {
	app, err := laravel.New(bootstrap.Options())
	if err != nil {
		b.Fatal(err)
	}
	defer app.Close()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Accept", "application/json")
	for b.Loop() {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			b.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
	}
}

func BenchmarkArticles(b *testing.B) { serve(b, "/api/articles") }
func BenchmarkArticle(b *testing.B)  { serve(b, "/api/articles/how-to-train-your-dragon") }
func BenchmarkTags(b *testing.B)     { serve(b, "/api/tags") }
