package doctor

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/semver"
)

// LaravelGoModule is the module of Laravel Go, which `app front-door --laravel-go` pins in go/app.
const LaravelGoModule = "go.laravel.com"

// LaravelGoProxy is the module proxy asked for Laravel Go's latest release. Tests replace it.
var LaravelGoProxy = "https://proxy.golang.org"

// laravelGoTimeout bounds the question: doctor stays quick offline or behind a slow network.
const laravelGoTimeout = 3 * time.Second

// FindLaravelGoApp is the go/app/go.mod of the Laravel Go front door of the repository that holds
// dir (dir or a parent), and the go.laravel.com version it requires; "" when there is none.
func FindLaravelGoApp(dir string) (gomod, version string) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", ""
	}
	for {
		path := filepath.Join(dir, "go", "app", "go.mod")
		if v := laravelGoPin(path); v != "" {
			return path, v
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", ""
		}
		dir = parent
	}
}

// laravelGoPin is the go.laravel.com version the go.mod at path requires; "" for none.
func laravelGoPin(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	f, err := modfile.ParseLax(path, data, nil)
	if err != nil {
		return ""
	}
	for _, r := range f.Require {
		if r.Mod.Path == LaravelGoModule {
			return r.Mod.Version
		}
	}
	return ""
}

// LaravelGoNews is the information line `app drift` adds when the Laravel Go front door of repo
// (repo/go/app/go.mod) pins an older go.laravel.com than its latest release, and "" otherwise:
// no front door, the latest pinned, or no answer from the module proxy (offline, GOPROXY=off).
// It is news, never drift.
func LaravelGoNews(repo string, client *http.Client) string {
	pinned := laravelGoPin(filepath.Join(repo, "go", "app", "go.mod"))
	if pinned == "" {
		return ""
	}
	latest, _ := laravelGoLatest(client)
	if latest == "" || semver.Compare(latest, pinned) <= 0 {
		return ""
	}
	return fmt.Sprintf("go/app pins %s %s; %s is released (go get %s@%s in go/app, then run app drift again)",
		LaravelGoModule, pinned, latest, LaravelGoModule, latest)
}

// LaravelGoCheck is an information row for a repository with a Laravel Go front door: the
// go.laravel.com version go/app pins and, when the module proxy answers, its latest release. It
// is never required and always ok: a newer release is news, not a fault. Offline (no answer, or
// GOPROXY=off) the latest release is skipped. ok is false when dir has no Laravel Go front door.
func LaravelGoCheck(dir string, client *http.Client) (check Check, ok bool) {
	gomod, pinned := FindLaravelGoApp(dir)
	if gomod == "" {
		return Check{}, false
	}
	rel := gomod
	if wd, err := filepath.Abs(dir); err == nil {
		if r, err := filepath.Rel(wd, gomod); err == nil {
			rel = r
		}
	}
	check = Check{Name: "laravel-go", Status: OK, Required: false}
	latest, why := laravelGoLatest(client)
	switch {
	case latest == "":
		check.Detail = fmt.Sprintf("%s pins %s %s (latest release not checked: %s)", filepath.ToSlash(rel), LaravelGoModule, pinned, why)
	case semver.Compare(latest, pinned) > 0:
		check.Detail = fmt.Sprintf("%s pins %s %s; %s is released (go get %s@%s in %s, then check the app again)",
			filepath.ToSlash(rel), LaravelGoModule, pinned, latest, LaravelGoModule, latest, filepath.ToSlash(filepath.Dir(rel)))
	default:
		check.Detail = fmt.Sprintf("%s pins %s %s, the latest release", filepath.ToSlash(rel), LaravelGoModule, pinned)
	}
	return check, true
}

// laravelGoLatest asks the module proxy for go.laravel.com's latest version, or says why not.
func laravelGoLatest(client *http.Client) (version, why string) {
	if strings.TrimSpace(os.Getenv("GOPROXY")) == "off" {
		return "", "GOPROXY=off"
	}
	if client == nil {
		client = http.DefaultClient
	}
	ctx, cancel := context.WithTimeout(context.Background(), laravelGoTimeout)
	defer cancel()
	url := strings.TrimSuffix(LaravelGoProxy, "/") + "/" + LaravelGoModule + "/@latest"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err.Error()
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", "offline or the module proxy did not answer"
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "the module proxy answered " + resp.Status
	}
	var info struct{ Version string }
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil || !semver.IsValid(info.Version) {
		return "", "the module proxy's answer has no version"
	}
	return info.Version, ""
}
