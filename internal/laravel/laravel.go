// Package laravel recognises a Laravel (PHP) application and maps its parts to the official
// Laravel Go framework (go.laravel.com), saying plainly what Laravel Go does not have yet. It is
// read by `analyze --whole-app`, the PHP obligations and `app front-door --laravel-go`.
package laravel

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// GoModule and GoVersion are the Laravel Go release the front door is generated for. Laravel Go
// is beta: the map below was read from that release's own docs (docs/*.md in the module).
const (
	GoModule  = "go.laravel.com"
	GoVersion = "v0.2.0"
	// GoRelease is the release, as people name it.
	GoRelease = "Laravel Go " + GoVersion + " (beta)"
)

// App is a recognised Laravel application.
type App struct {
	// Version is laravel/framework's constraint in composer.json (`^11.9`).
	Version string `json:"version"`
	// Evidence is what made it a Laravel app.
	Evidence []string `json:"evidence"`
	// RouteFiles are routes/*.php, relative and sorted.
	RouteFiles []string `json:"route_files"`
	// Packages are composer.json's `require` names.
	Packages []string `json:"packages"`
}

// Part is one part of a Laravel app and where it goes in Laravel Go.
type Part struct {
	// Part names it: routes, controllers, Eloquent models, Blade views, ...
	Part string `json:"part"`
	// Found is what was found, with a count.
	Found string `json:"found"`
	// Where are up to five of its files.
	Where []string `json:"where"`
	// Go is the Laravel Go package (or "" when Laravel Go has none).
	Go string `json:"go"`
	// Fit is `good`, `partial` or `none`.
	Fit  string `json:"fit"`
	Note string `json:"note"`
}

var frameworkSpec = regexp.MustCompile(`^laravel/framework$`)

// Detect says whether root is a Laravel application: composer.json requires laravel/framework,
// and there is an `artisan` file or a routes/*.php file. nil when it is not.
func Detect(root string) *App {
	data, err := os.ReadFile(filepath.Join(root, "composer.json"))
	if err != nil {
		return nil
	}
	var composer struct {
		Require map[string]string `json:"require"`
	}
	if json.Unmarshal(data, &composer) != nil {
		return nil
	}
	version, ok := "", false
	var packages []string
	for name, v := range composer.Require {
		packages = append(packages, name)
		if frameworkSpec.MatchString(name) {
			version, ok = v, true
		}
	}
	if !ok {
		return nil
	}
	sort.Strings(packages)
	app := &App{Version: version, Packages: packages, Evidence: []string{"composer.json requires laravel/framework " + version}}
	if isFile(filepath.Join(root, "artisan")) {
		app.Evidence = append(app.Evidence, "`artisan` at the root")
	}
	app.RouteFiles = RouteFiles(root)
	if len(app.RouteFiles) > 0 {
		app.Evidence = append(app.Evidence, "routes: "+strings.Join(app.RouteFiles, ", "))
	}
	if len(app.Evidence) == 1 {
		return nil
	}
	return app
}

// RouteFiles are the PHP files under routes/, relative with slashes, sorted.
func RouteFiles(root string) []string {
	var out []string
	_ = filepath.WalkDir(filepath.Join(root, "routes"), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() && strings.HasSuffix(d.Name(), ".php") {
			if rel, err := filepath.Rel(root, path); err == nil {
				out = append(out, filepath.ToSlash(rel))
			}
		}
		return nil
	})
	sort.Strings(out)
	return out
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// phpFiles are the .php files under dir (relative to root), whose text matches want when want
// is not nil.
func phpFiles(root, dir string, want *regexp.Regexp) []string {
	var out []string
	_ = filepath.WalkDir(filepath.Join(root, filepath.FromSlash(dir)), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if d.Name() == "vendor" || d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".php") {
			return nil
		}
		if want != nil {
			data, err := os.ReadFile(path)
			if err != nil || !want.Match(data) {
				return nil
			}
		}
		if rel, err := filepath.Rel(root, path); err == nil {
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// countIn counts the matches of re in the files.
func countIn(root string, files []string, re *regexp.Regexp) int {
	n := 0
	for _, f := range files {
		if data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f))); err == nil {
			n += len(re.FindAllIndex(data, -1))
		}
	}
	return n
}

func firstFive(files []string) []string {
	if len(files) > 5 {
		return append([]string{}, files[:5]...)
	}
	return files
}

var (
	routeCall     = regexp.MustCompile(`Route::(?:get|post|put|patch|delete|options|any|match|resource|apiResource|resources|apiResources|view|redirect|permanentRedirect|fallback)\s*\(`)
	eloquentModel = regexp.MustCompile(`extends\s+(?:\\?Illuminate\\Database\\Eloquent\\)?(?:Model|Authenticatable|Pivot)\b`)
	formRequest   = regexp.MustCompile(`extends\s+(?:\\?Illuminate\\Foundation\\Http\\)?FormRequest\b|->validate\s*\(|Validator::make\s*\(`)
	artisanCmd    = regexp.MustCompile(`extends\s+(?:\\?Illuminate\\Console\\)?Command\b|Artisan::command\s*\(`)
	scheduleCall  = regexp.MustCompile(`Schedule::|->schedule\s*\(|\$schedule->`)
	envCall       = regexp.MustCompile(`\benv\s*\(`)
	policyCall    = regexp.MustCompile(`Gate::|extends\s+\w*Policy\b|->can\s*\(|->authorize\s*\(`)
	middlewareRef = regexp.MustCompile(`function\s+handle\s*\(`)
)

// packageParts are composer packages with a part of their own: the Laravel Go package, or none.
var packageParts = []struct {
	pkg, part, goPkg, fit, note string
}{
	{"laravel/sanctum", "Sanctum API tokens", "", "none", "Laravel Go has no Sanctum: write a request guard (docs/authentication.md, stateless authentication) that reads the same tokens"},
	{"laravel/passport", "Passport OAuth server", "", "none", "Laravel Go has no OAuth server: keep it in PHP behind the front door, or use a Go OAuth library"},
	{"tymon/jwt-auth", "JWT auth (tymon/jwt-auth)", "", "none", "no JWT guard in Laravel Go: verify the same tokens in a request guard with a Go JWT library"},
	{"firebase/php-jwt", "JWT (firebase/php-jwt)", "", "partial", "Laravel Go has no JWT package: verify and sign the same tokens with github.com/golang-jwt/jwt/v5 (HS256 alone is a few lines of crypto/hmac)"},
	{"livewire/livewire", "Livewire components", "", "none", "Laravel Go has no Livewire: its frontend story is Inertia (go.laravel.com/inertia); rewrite the components or keep them in PHP"},
	{"inertiajs/inertia-laravel", "Inertia", "go.laravel.com/inertia", "good", "the same pages and props, served by Laravel Go"},
	{"laravel/horizon", "Horizon", "", "none", "no queue dashboard in Laravel Go; its workers are go.laravel.com/queue"},
	{"laravel/telescope", "Telescope", "", "none", "no Telescope; Laravel Go traces with OpenTelemetry (go.laravel.com/tracing)"},
	{"laravel/pulse", "Pulse", "", "none", "no Pulse in Laravel Go"},
	{"laravel/nova", "Nova", "", "none", "no Nova in Laravel Go: keep the admin in PHP behind the front door"},
	{"filament/filament", "Filament", "", "none", "no Filament in Laravel Go: keep the admin in PHP behind the front door"},
	{"laravel/cashier", "Cashier", "", "none", "no Cashier in Laravel Go: call the payment provider's Go SDK"},
	{"laravel/scout", "Scout", "go.laravel.com/search", "good", "Meilisearch, Typesense and Turbopuffer engines"},
	{"laravel/socialite", "Socialite", "go.laravel.com/auth", "partial", "social login (docs/social-login.md); check the providers you use"},
	{"laravel/reverb", "Reverb", "go.laravel.com/broadcast", "good", "broadcasting and channels (routes/channels.go)"},
	{"laravel/pennant", "Pennant", "go.laravel.com/feature", "good", "feature flags"},
	{"laravel/fortify", "Fortify", "go.laravel.com/auth", "partial", "sessions, password hashing and verification exist; the Fortify routes are yours to write"},
}

// Parts maps every part of the Laravel app at root to Laravel Go, most at risk first.
func Parts(root string, a *App) []Part {
	var parts []Part
	add := func(part string, files []string, found string, goPkg, fit, note string) {
		if found == "" {
			return
		}
		parts = append(parts, Part{Part: part, Found: found, Where: firstFive(files), Go: goPkg, Fit: fit, Note: note})
	}
	count := func(n int, one, many string) string {
		if n == 0 {
			return ""
		}
		if n == 1 {
			return "1 " + one
		}
		return strconv.Itoa(n) + " " + many
	}
	routes := a.RouteFiles
	add("routes", routes, count(countIn(root, routes, routeCall), "route call", "route calls")+inFiles(len(routes)),
		"go.laravel.com/routing", "good",
		"routes/web.php → routes/web.go (the web group: session, CSRF), routes/api.php → routes/api.go (prefixed /api in both); `{param?}`, `where`, groups, names, resources and fallbacks all exist")
	controllers := phpFiles(root, "app/Http/Controllers", regexp.MustCompile(`function\s+\w+\s*\(`))
	add("controllers", controllers, count(len(controllers), "controller", "controllers"), "go.laravel.com/web", "good",
		"each action becomes a handler `func(*web.Request) *web.Response` in handlers/<resource>")
	middleware := phpFiles(root, "app/Http/Middleware", middlewareRef)
	add("middleware", middleware, count(len(middleware), "middleware class", "middleware classes"), "go.laravel.com/web", "good",
		"a web.Middleware on the route, group or router (route.Middleware); the web and api groups are in bootstrap/app.go")
	requests := phpFiles(root, "app", formRequest)
	add("validation", requests, count(len(requests), "file validates input", "files validate input"), "go.laravel.com/validation", "partial",
		"typed request structs with r.Validate and validation.For; rule names mostly match, the messages and the order of errors are worth a recorded case each; Go's regexp has no look-around or backreferences")
	models := phpFiles(root, "app", eloquentModel)
	add("Eloquent models", models, count(len(models), "model", "models"), "go.laravel.com/model", "partial",
		"a model is a plain struct with json tags; relationships and scopes exist, accessors, mutators and magic attributes become methods and fields; `$hidden` becomes `json:\"-\"`")
	migrations := phpFiles(root, "database/migrations", nil)
	add("migrations", migrations, count(len(migrations), "migration", "migrations"), "go.laravel.com/schema", "partial",
		"migrations are Go functions; until they are rewritten the Laravel Go app can share the database the PHP migrations made (same DATABASE_URL)")
	seeders := append(phpFiles(root, "database/seeders", nil), phpFiles(root, "database/factories", nil)...)
	add("seeders and factories", seeders, count(len(seeders), "file", "files"), "go.laravel.com/factory", "good", "")
	jobs := phpFiles(root, "app/Jobs", nil)
	add("queued jobs", jobs, count(len(jobs), "job", "jobs"), "go.laravel.com/queue", "good", "database, Redis and sync drivers; a job is a struct with a Handle method")
	mail := phpFiles(root, "app/Mail", nil)
	add("mail", mail, count(len(mail), "mailable", "mailables"), "go.laravel.com/mail", "good", "Blade mail templates become html/template views")
	notifications := phpFiles(root, "app/Notifications", nil)
	add("notifications", notifications, count(len(notifications), "notification", "notifications"), "go.laravel.com/notification", "good", "")
	events := append(phpFiles(root, "app/Events", nil), phpFiles(root, "app/Listeners", nil)...)
	add("events and listeners", events, count(len(events), "file", "files"), "go.laravel.com/event", "good", "")
	commands := phpFiles(root, "app/Console", artisanCmd)
	if console := filepath.Join(root, "routes", "console.php"); isFile(console) {
		if data, err := os.ReadFile(console); err == nil && artisanCmd.Match(data) {
			commands = append(commands, "routes/console.php")
		}
	}
	add("artisan commands", commands, count(len(commands), "file defines commands", "files define commands"), "go.laravel.com/console", "good",
		"a laravel.Command (Name, Description, Run) in commands/, listed in commands.All; `php artisan x` becomes `laravel x`")
	scheduled := append(phpFiles(root, "routes", scheduleCall), phpFiles(root, "app/Console", scheduleCall)...)
	add("scheduled tasks", scheduled, count(len(scheduled), "file schedules tasks", "files schedule tasks"), "go.laravel.com/schedule", "good", "commands.Schedule in bootstrap/app.go")
	policies := phpFiles(root, "app", policyCall)
	add("authorization", policies, count(len(policies), "file authorizes", "files authorize"), "go.laravel.com/auth", "good", "auth.Ability policies kept beside the model")
	config := phpFiles(root, "config", nil)
	env := append(append([]string{}, config...), phpFiles(root, "app", envCall)...)
	found := count(countIn(root, env, envCall), "env() read", "env() reads")
	if len(config) > 0 {
		found = strings.TrimPrefix(found+", "+count(len(config), "config file", "config files"), ", ")
	}
	add("config and env", config, found, "go.laravel.com/config", "partial",
		"Laravel Go's settings are a typed config.Config read from the environment and .env; the app's own config/*.php keys become fields of a settings struct of your own")
	views := bladeFiles(root)
	add("Blade views", views, count(len(views), "Blade template", "Blade templates"), "", "none",
		"Laravel Go has no Blade: its views (go.laravel.com/view) are html/template, or Inertia pages; each template is rewritten, and its HTML is a recorded case")
	have := map[string]bool{}
	for _, p := range a.Packages {
		have[p] = true
	}
	for _, p := range packageParts {
		if have[p.pkg] {
			parts = append(parts, Part{Part: p.part, Found: "composer.json requires " + p.pkg, Where: []string{"composer.json"}, Go: p.goPkg, Fit: p.fit, Note: p.note})
		}
	}
	rank := map[string]int{"none": 0, "partial": 1, "good": 2}
	sort.SliceStable(parts, func(i, j int) bool { return rank[parts[i].Fit] < rank[parts[j].Fit] })
	return parts
}

func inFiles(n int) string {
	switch n {
	case 0:
		return ""
	case 1:
		return " in 1 file"
	}
	return " in " + strconv.Itoa(n) + " files"
}

func bladeFiles(root string) []string {
	var out []string
	_ = filepath.WalkDir(filepath.Join(root, "resources", "views"), func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(d.Name(), ".blade.php") {
			if rel, err := filepath.Rel(root, path); err == nil {
				out = append(out, filepath.ToSlash(rel))
			}
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// Covers says a composer package is Laravel's own (laravel/*, illuminate/*, symfony/*): the
// framework map, not the dependency table, says where it goes.
func Covers(pkg string) bool {
	for _, prefix := range []string{"laravel/", "illuminate/", "symfony/"} {
		if strings.HasPrefix(pkg, prefix) {
			return true
		}
	}
	return false
}
