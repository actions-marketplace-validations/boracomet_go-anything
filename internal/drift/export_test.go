package drift

import "net/http"

// SetLaravelGoNews replaces the Laravel Go news for a test, which then asks no network.
func SetLaravelGoNews(t interface{ Cleanup(func()) }, f func(repo string, client *http.Client) string) {
	was := laravelGoNews
	laravelGoNews = f
	t.Cleanup(func() { laravelGoNews = was })
}
