package doctor

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// laravelRepo writes a repository whose go/app requires go.laravel.com at version.
func laravelRepo(t *testing.T, version string) string {
	t.Helper()
	root := t.TempDir()
	app := filepath.Join(root, "go", "app")
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	mod := "module app\n\ngo 1.27\n\nrequire (\n\tgo.laravel.com " + version + "\n\tgolang.org/x/crypto v0.59.0\n)\n"
	if err := os.WriteFile(filepath.Join(app, "go.mod"), []byte(mod), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

// The Laravel Go row says the pinned version and the proxy's latest release, from any folder of
// the repository; it is ok and optional whatever the proxy says, and absent without a front door.
func TestDoctorReportsThePinnedAndLatestLaravelGo(t *testing.T) {
	t.Setenv("GOPROXY", "")
	latest := "v0.3.1"
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/go.laravel.com/@latest" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`{"Version":"` + latest + `","Time":"2026-12-01T00:00:00Z"}`))
	}))
	defer proxy.Close()
	was := LaravelGoProxy
	defer func() { LaravelGoProxy = was }()
	LaravelGoProxy = proxy.URL

	root := laravelRepo(t, "v0.2.0")
	sub := filepath.Join(root, "app", "Http")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		dir, latest, want string
	}{
		{root, "v0.3.1", "go/app/go.mod pins go.laravel.com v0.2.0; v0.3.1 is released (go get go.laravel.com@v0.3.1 in go/app"},
		{sub, "v0.3.1", "../../go/app/go.mod pins go.laravel.com v0.2.0; v0.3.1 is released"},
		{root, "v0.2.0", "go/app/go.mod pins go.laravel.com v0.2.0, the latest release"},
		{root, "not a version", "latest release not checked: the module proxy's answer has no version"},
	} {
		latest = c.latest
		check, ok := LaravelGoCheck(c.dir, proxy.Client())
		if !ok || check.Status != OK || check.Required || !strings.Contains(check.Detail, c.want) {
			t.Errorf("%s with latest %s: %v %+v, want %q", c.dir, c.latest, ok, check, c.want)
		}
	}
	latest = "v0.3.1"
	if got := LaravelGoNews(root, proxy.Client()); got != "go/app pins go.laravel.com v0.2.0; v0.3.1 is released (go get go.laravel.com@v0.3.1 in go/app, then run app drift again)" {
		t.Errorf("news: %q", got)
	}
	if got := LaravelGoNews(laravelRepo(t, "v0.3.1"), proxy.Client()); got != "" {
		t.Errorf("news with the latest pinned: %q", got)
	}
	if got := LaravelGoNews(sub, proxy.Client()); got != "" {
		t.Errorf("news below the repository: %q", got)
	}
	if _, ok := LaravelGoCheck(t.TempDir(), proxy.Client()); ok {
		t.Error("a repository without go/app has a Laravel Go row")
	}
	// Offline: the proxy is gone, or GOPROXY=off. The row stays, ok, without the latest release.
	proxy.Close()
	if check, ok := LaravelGoCheck(root, nil); !ok || check.Status != OK || !strings.Contains(check.Detail, "pins go.laravel.com v0.2.0 (latest release not checked: offline") {
		t.Errorf("offline: %+v", check)
	}
	if got := LaravelGoNews(root, nil); got != "" {
		t.Errorf("news offline: %q", got)
	}
	t.Setenv("GOPROXY", "off")
	if check, _ := LaravelGoCheck(root, nil); !strings.Contains(check.Detail, "not checked: GOPROXY=off") {
		t.Errorf("GOPROXY=off: %+v", check)
	}
	if !(Report{Checks: []Check{{Name: "laravel-go", Status: OK}}}).OK() {
		t.Error("the Laravel Go row fails the report")
	}
}
