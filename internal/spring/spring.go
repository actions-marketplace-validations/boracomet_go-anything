// Package spring recognises a Spring Boot application and maps its parts to idiomatic Go on the
// standard library (net/http, encoding/json, database/sql), saying plainly what has no Go
// counterpart. It is read by `analyze --whole-app` and `app front-door --spring`. Spring Boot 3
// MVC (servlet) REST apps are the target; WebFlux, server-side views, Spring Security and Spring
// Modulith stay behind the front door until they are rewritten.
package spring

import (
	"bufio"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/boracomet/go-anything/internal/laravel"
)

// The Go target: the standard library, no framework.
const (
	GoModule = "net/http"
	GoTarget = "Go standard library (net/http, encoding/json, database/sql)"
)

// App is a recognised Spring Boot application.
type App struct {
	// Version is Spring Boot's version as the build declares it (`3.3.4`), "" when the build
	// does not say (a BOM imported from elsewhere).
	Version string `json:"version"`
	// Build is `maven` or `gradle`.
	Build    string   `json:"build"`
	Evidence []string `json:"evidence"`
	// Starters are the Spring Boot starters and other dependencies the build declares, by
	// artifact (`spring-boot-starter-web`).
	Starters []string `json:"starters"`
	// Main is the @SpringBootApplication class's file, relative.
	Main string `json:"main"`
	// ContextPath is server.servlet.context-path (and spring.mvc.servlet.path), the prefix of
	// every route; "" for none.
	ContextPath string `json:"context_path,omitempty"`
	// Reactive is set when the app is built on WebFlux, not the servlet stack.
	Reactive bool `json:"reactive,omitempty"`
}

// Part is one part of a Spring app and where it goes in Go: the same shape as a Laravel app's.
type Part = laravel.Part

var (
	bootPlugin  = regexp.MustCompile(`org\.springframework\.boot`)
	pomParent   = regexp.MustCompile(`(?s)<parent>.*?<artifactId>\s*spring-boot-starter-parent\s*</artifactId>.*?<version>\s*([^<\s]+)\s*</version>.*?</parent>`)
	pomBom      = regexp.MustCompile(`(?s)<artifactId>\s*spring-boot-dependencies\s*</artifactId>\s*<version>\s*([^<\s]+)\s*</version>`)
	gradleBoot  = regexp.MustCompile(`id\s*\(?\s*["']org\.springframework\.boot["']\s*\)?\s*version\s*["']([^"']+)["']`)
	pomArtifact = regexp.MustCompile(`(?s)<dependency>.*?<artifactId>\s*([^<\s]+)\s*</artifactId>.*?</dependency>`)
	gradleDep   = regexp.MustCompile(`["']([\w.\-]+):([\w.\-]+)(?::[^"']*)?["']`)
	bootApp     = regexp.MustCompile(`@SpringBootApplication\b`)
)

// Detect says whether root is a Spring Boot application: its build (pom.xml, build.gradle or
// build.gradle.kts) uses Spring Boot, and a class is annotated @SpringBootApplication. nil when
// it is not.
func Detect(root string) *App {
	app := &App{}
	for _, b := range []struct{ file, kind string }{{"pom.xml", "maven"}, {"build.gradle", "gradle"}, {"build.gradle.kts", "gradle"}} {
		data, err := os.ReadFile(filepath.Join(root, b.file))
		if err != nil || !bootPlugin.Match(data) {
			continue
		}
		app.Build = b.kind
		text := string(data)
		if b.kind == "maven" {
			app.Version = pomBootVersion(root, text, 0)
			for _, m := range pomArtifact.FindAllStringSubmatch(text, -1) {
				app.Starters = append(app.Starters, m[1])
			}
		} else {
			if m := gradleBoot.FindStringSubmatch(text); m != nil {
				app.Version = m[1]
			}
			for _, m := range gradleDep.FindAllStringSubmatch(text, -1) {
				app.Starters = append(app.Starters, m[2])
			}
		}
		ev := b.file + " uses Spring Boot"
		if app.Version != "" {
			ev += " " + app.Version
		}
		app.Evidence = append(app.Evidence, ev)
		break
	}
	if app.Build == "" {
		return nil
	}
	app.Starters = uniq(app.Starters)
	mains := javaFiles(root, bootApp)
	if len(mains) == 0 {
		return nil
	}
	app.Main = mains[0]
	app.Evidence = append(app.Evidence, "@SpringBootApplication in "+app.Main)
	have := map[string]bool{}
	for _, s := range app.Starters {
		have[s] = true
	}
	app.Reactive = have["spring-boot-starter-webflux"] && !have["spring-boot-starter-web"]
	props := Properties(root)
	app.ContextPath = joinContext(props["server.servlet.context-path"], props["spring.mvc.servlet.path"])
	return app
}

var pomRelative = regexp.MustCompile(`(?s)<parent>.*?<relativePath\s*(?:/>|>\s*([^<\s]*)\s*</relativePath>).*?</parent>`)

// pomBootVersion is the Spring Boot version a pom declares: its spring-boot-starter-parent, an
// imported spring-boot-dependencies, or, for a module of a multi-module build, its parent pom's
// (`<relativePath>`, ../pom.xml by default), up to three levels.
func pomBootVersion(dir, text string, depth int) string {
	if m := pomParent.FindStringSubmatch(text); m != nil {
		return m[1]
	}
	if m := pomBom.FindStringSubmatch(text); m != nil {
		return m[1]
	}
	if depth >= 3 || !strings.Contains(text, "<parent>") {
		return ""
	}
	rel := "../pom.xml"
	if m := pomRelative.FindStringSubmatch(text); m != nil {
		if m[1] == "" {
			return ""
		}
		rel = m[1]
	}
	path := filepath.Join(dir, filepath.FromSlash(rel))
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		path = filepath.Join(path, "pom.xml")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return pomBootVersion(filepath.Dir(path), string(data), depth+1)
}

func joinContext(parts ...string) string {
	out := ""
	for _, p := range parts {
		p = strings.Trim(strings.TrimSpace(p), "/")
		if p != "" {
			out += "/" + p
		}
	}
	return out
}

// Properties are the keys and values of the application's own configuration:
// src/main/resources/application.properties and the flat keys of application.yml (or .yaml).
// A later file does not override an earlier key.
func Properties(root string) map[string]string {
	out := map[string]string{}
	res := filepath.Join(root, "src", "main", "resources")
	if data, err := os.ReadFile(filepath.Join(res, "application.properties")); err == nil {
		sc := bufio.NewScanner(strings.NewReader(string(data)))
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") {
				continue
			}
			i := strings.IndexAny(line, "=:")
			if i < 0 {
				continue
			}
			k, v := strings.TrimSpace(line[:i]), strings.TrimSpace(line[i+1:])
			if _, ok := out[k]; !ok {
				out[k] = v
			}
		}
	}
	for _, name := range []string{"application.yml", "application.yaml"} {
		data, err := os.ReadFile(filepath.Join(res, name))
		if err != nil {
			continue
		}
		for k, v := range flatYAML(string(data)) {
			if _, ok := out[k]; !ok {
				out[k] = v
			}
		}
	}
	return out
}

// flatYAML reads the nested `key: value` maps of a Spring application.yml into dotted keys. It
// is no YAML parser: lists, anchors and multi-line values are skipped, and only the first
// document is read.
func flatYAML(text string) map[string]string {
	out := map[string]string{}
	type level struct {
		indent int
		key    string
	}
	var stack []level
	for _, raw := range strings.Split(text, "\n") {
		if strings.TrimSpace(raw) == "---" {
			break
		}
		line := strings.TrimRight(raw, " \t\r")
		trimmed := strings.TrimLeft(line, " ")
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "-") {
			continue
		}
		indent := len(line) - len(trimmed)
		k, v, ok := strings.Cut(trimmed, ":")
		if !ok {
			continue
		}
		for len(stack) > 0 && stack[len(stack)-1].indent >= indent {
			stack = stack[:len(stack)-1]
		}
		k = strings.Trim(strings.TrimSpace(k), `"'`)
		full := k
		if len(stack) > 0 {
			full = stack[len(stack)-1].key + "." + k
		}
		v = strings.TrimSpace(v)
		if i := strings.Index(v, " #"); i >= 0 {
			v = strings.TrimSpace(v[:i])
		}
		if v == "" {
			stack = append(stack, level{indent, full})
			continue
		}
		out[full] = strings.Trim(v, `"'`)
	}
	return out
}

// EnvReferences are the environment variables the application's configuration references:
// the `${NAME}` placeholders of its properties whose key is an environment variable's spelling
// (upper case), sorted.
func EnvReferences(root string) []string {
	var out []string
	for _, v := range Properties(root) {
		for _, m := range placeholder.FindAllStringSubmatch(v, -1) {
			out = append(out, m[1])
		}
	}
	return uniq(out)
}

var placeholder = regexp.MustCompile(`\$\{([A-Z][A-Z0-9_]*)(?::[^}]*)?\}`)

func uniq(list []string) []string {
	sort.Strings(list)
	var out []string
	for i, s := range list {
		if i == 0 || s != list[i-1] {
			out = append(out, s)
		}
	}
	return out
}

// javaFiles are the .java files under src/main (every source root when the build has
// subprojects), relative with slashes and sorted, whose text matches want when want is not nil.
func javaFiles(root string, want *regexp.Regexp) []string {
	var out []string
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path == root {
				return nil
			}
			rel, _ := filepath.Rel(root, path)
			rel = filepath.ToSlash(rel)
			inSources := strings.Contains("/"+rel, "/src/")
			switch name := d.Name(); {
			case name == "node_modules" || strings.HasPrefix(name, "."):
				return filepath.SkipDir
			case rel == "go":
				// go-anything's own folder.
				return filepath.SkipDir
			case !inSources && (name == "target" || name == "build" || name == "out" || name == "bin"):
				// Build output, not a package that happens to be named so.
				return filepath.SkipDir
			case name == "test" && filepath.Base(filepath.Dir(path)) == "src":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".java") {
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
	controller    = regexp.MustCompile(`@(?:Rest)?Controller\b`)
	mapping       = regexp.MustCompile(`@(?:Request|Get|Post|Put|Patch|Delete)Mapping\b`)
	requestBody   = regexp.MustCompile(`@RequestBody\b|ResponseEntity<|@ResponseBody\b`)
	validation    = regexp.MustCompile(`@(?:Valid|Validated|NotNull|NotBlank|NotEmpty|Size|Min|Max|Email|Pattern|Positive|Negative|Past|Future)\b`)
	entity        = regexp.MustCompile(`@(?:Entity|Table|Embeddable|MappedSuperclass)\b`)
	repository    = regexp.MustCompile(`extends\s+(?:Jpa|Crud|PagingAndSorting|ListCrud|ListPagingAndSorting)?Repository\s*<|@Repository\b`)
	jdbc          = regexp.MustCompile(`\b(?:JdbcTemplate|NamedParameterJdbcTemplate|JdbcClient)\b`)
	adviceRe      = regexp.MustCompile(`@(?:Rest)?ControllerAdvice\b|@ExceptionHandler\b|@ResponseStatus\b|ResponseStatusException\b`)
	filterRe      = regexp.MustCompile(`extends\s+OncePerRequestFilter\b|implements\s+(?:[\w.]+\s*,\s*)*(?:jakarta\.servlet\.)?(?:Filter|HandlerInterceptor|WebMvcConfigurer)\b`)
	scheduledRe   = regexp.MustCompile(`@Scheduled\b`)
	asyncRe       = regexp.MustCompile(`@Async\b`)
	cacheRe       = regexp.MustCompile(`@(?:Cacheable|CacheEvict|CachePut|EnableCaching)\b`)
	configRe      = regexp.MustCompile(`@Value\s*\(|@ConfigurationProperties\b|Environment\b`)
	beansRe       = regexp.MustCompile(`@(?:Service|Component|Repository|Configuration|Bean)\b`)
	eventsRe      = regexp.MustCompile(`@(?:EventListener|TransactionalEventListener)\b|ApplicationEventPublisher\b`)
	transactional = regexp.MustCompile(`@Transactional\b`)
)

// starterParts are the build's dependencies with a part of their own: where it goes in Go.
var starterParts = []struct {
	artifact, part, goPkg, fit, note string
}{
	{"spring-boot-starter-security", "Spring Security", "", "none", "no Go counterpart: keep authentication behind the front door, then rewrite it as net/http middleware that checks the same sessions or tokens, proved by recorded cases for every 401 and 403"},
	{"spring-boot-starter-oauth2-resource-server", "OAuth2 resource server", "", "none", "verify the same JWTs in net/http middleware with a Go JOSE library (github.com/golang-jwt/jwt/v5 or github.com/go-jose/go-jose/v4); the standard library has none"},
	{"spring-boot-starter-oauth2-client", "OAuth2 login", "", "none", "golang.org/x/oauth2 does the protocol; the login flow and its session are yours to write"},
	{"spring-boot-starter-webflux", "WebFlux (reactive)", "", "none", "the reactive stack is out of scope: its routes stay in Java behind the front door; a goroutine per request is Go's model"},
	{"spring-boot-starter-thymeleaf", "Thymeleaf views", "html/template", "none", "no Thymeleaf in Go: each template is rewritten for html/template, and its HTML is a recorded case"},
	{"spring-boot-starter-freemarker", "FreeMarker views", "html/template", "none", "each template is rewritten for html/template"},
	{"spring-boot-starter-mustache", "Mustache views", "html/template", "partial", "html/template, or a Go Mustache library that reads the same templates"},
	{"tomcat-embed-jasper", "JSP views", "", "none", "no JSP in Go: keep the pages behind the front door or rewrite them for html/template"},
	{"spring-modulith-starter-core", "Spring Modulith", "", "none", "module boundaries become Go packages; the event publication registry has no counterpart"},
	{"spring-boot-starter-data-rest", "Spring Data REST", "", "none", "every repository is an HTTP API Spring generates: write those handlers, one recorded case per route"},
	{"spring-boot-starter-actuator", "Actuator", "net/http", "partial", "write the endpoints the app is probed on (/actuator/health answers {\"status\":\"UP\"}); metrics go to expvar or a Prometheus client"},
	{"spring-boot-starter-amqp", "RabbitMQ (AMQP)", "", "partial", "github.com/rabbitmq/amqp091-go; listeners become goroutines"},
	{"spring-kafka", "Kafka", "", "partial", "a Go Kafka client (github.com/twmb/franz-go, github.com/segmentio/kafka-go); listeners become goroutines"},
	{"spring-boot-starter-data-redis", "Redis", "", "partial", "github.com/redis/go-redis/v9"},
	{"spring-boot-starter-data-mongodb", "MongoDB", "", "partial", "go.mongodb.org/mongo-driver/v2: repositories become functions over a collection"},
	{"spring-boot-starter-mail", "Mail", "net/smtp", "partial", "net/smtp sends; templates become text/template or html/template"},
	{"spring-boot-starter-websocket", "WebSocket", "", "partial", "no WebSocket in the standard library: github.com/coder/websocket; STOMP has no counterpart"},
	{"spring-boot-starter-graphql", "GraphQL", "", "none", "a Go GraphQL server (github.com/99designs/gqlgen) with the same schema"},
	{"h2", "H2 database", "", "partial", "an embedded database: in memory (the default URL) its rows live and die with the process, so the Go app keeps them in memory too, or opens SQLite (modernc.org/sqlite) or the same H2 server over TCP; check the ids Hibernate's sequences hand out"},
	{"hsqldb", "HSQLDB database", "", "partial", "an embedded database: in memory, the Go app keeps the rows in memory too, or opens SQLite"},
	{"flyway-core", "Flyway migrations", "", "good", "the SQL files stay: run them with the Flyway CLI, or a Go migrator that reads the same files (github.com/pressly/goose)"},
	{"liquibase-core", "Liquibase migrations", "", "partial", "the changelogs stay and run with the Liquibase CLI until they are rewritten as SQL"},
	{"lombok", "Lombok", "", "good", "Go structs need none of it: getters, builders and constructors become fields and literals"},
	{"spring-boot-starter-cache", "Spring Cache", "", "partial", "a map with a mutex, or a Go cache library; the eviction rules are yours to write"},
}

// Parts maps every part of the Spring app at root to Go, most at risk first.
func Parts(root string, a *App) []Part {
	var parts []Part
	files := javaFiles(root, nil)
	matching := func(re *regexp.Regexp) []string {
		var out []string
		for _, f := range files {
			if data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f))); err == nil && re.Match(data) {
				out = append(out, f)
			}
		}
		return out
	}
	add := func(part string, where []string, found string, goPkg, fit, note string) {
		if found == "" {
			return
		}
		parts = append(parts, Part{Part: part, Found: found, Where: firstFive(where), Go: goPkg, Fit: fit, Note: note})
	}
	count := func(n int, one, many string) string {
		switch n {
		case 0:
			return ""
		case 1:
			return "1 " + one
		}
		return strconv.Itoa(n) + " " + many
	}
	controllers := matching(controller)
	routes := count(countIn(root, controllers, mapping), "mapping", "mappings")
	if routes != "" {
		routes += " in " + count(len(controllers), "controller", "controllers")
	}
	note := "a handler per route on an http.ServeMux (Go 1.22 patterns: `GET /api/notes/{id}`, r.PathValue(\"id\")); `{id}` is the same, `{id:\\d+}` is checked in the handler, `{*rest}` becomes `{rest...}`"
	if a.ContextPath != "" {
		note += "; every route is under the context path " + a.ContextPath
	}
	add("controllers and routes", controllers, routes, "net/http", "good", note)
	bodies := matching(requestBody)
	add("JSON bodies (Jackson)", bodies, count(len(bodies), "file reads or writes JSON", "files read or write JSON"), "encoding/json", "partial",
		"structs with json tags; Jackson writes null fields, ISO-8601 dates and its own error bodies where encoding/json does not: each shape is a recorded case")
	valid := matching(validation)
	add("bean validation", valid, count(len(valid), "file validates", "files validate"), "", "partial",
		"no validation in the standard library: write the checks, and answer a failed one with the 400 body Spring sends (recorded)")
	entities := matching(entity)
	add("JPA entities", entities, count(len(entities), "entity", "entities"), "database/sql", "partial",
		"plain structs scanned from rows; relationships, lazy loading and dirty checking become explicit queries; the Go app shares the database the Java app uses until the lift")
	repos := matching(repository)
	add("Spring Data repositories", repos, count(len(repos), "repository", "repositories"), "database/sql", "partial",
		"each derived query (findByEmail, ...) becomes the SQL Hibernate runs for it (spring.jpa.show-sql prints it); the driver is the database's (github.com/jackc/pgx/v5/stdlib for PostgreSQL)")
	jdbcs := matching(jdbc)
	add("JDBC", jdbcs, count(len(jdbcs), "file uses JDBC", "files use JDBC"), "database/sql", "good", "the same SQL through database/sql")
	tx := matching(transactional)
	add("transactions", tx, count(len(tx), "file is @Transactional", "files are @Transactional"), "database/sql", "partial",
		"db.BeginTx around the same work; Spring's propagation and rollback-on-RuntimeException rules are written by hand")
	advice := matching(adviceRe)
	add("error handling", advice, count(len(advice), "file maps exceptions to responses", "files map exceptions to responses"), "net/http", "partial",
		"handlers return the status and body each exception produced; Spring Boot's default error body ({\"timestamp\",\"status\",\"error\",\"path\"}) is a recorded case")
	filters := matching(filterRe)
	add("filters and interceptors", filters, count(len(filters), "filter or interceptor", "filters and interceptors"), "net/http", "good", "func(http.Handler) http.Handler middleware around the mux")
	sched := matching(scheduledRe)
	add("scheduled tasks", sched, count(len(sched), "file schedules work", "files schedule work"), "time", "partial", "a goroutine with a time.Ticker; cron expressions need a cron library (github.com/robfig/cron/v3)")
	async := matching(asyncRe)
	add("@Async", async, count(len(async), "file runs work asynchronously", "files run work asynchronously"), "", "good", "a goroutine (and a sync.WaitGroup or errgroup where the caller waits)")
	events := matching(eventsRe)
	add("application events", events, count(len(events), "file publishes or listens", "files publish or listen"), "", "partial", "a function call or a channel; @TransactionalEventListener's after-commit timing is yours to keep")
	caches := matching(cacheRe)
	add("caching", caches, count(len(caches), "file caches", "files cache"), "", "partial", "a map with a mutex, or a Go cache library")
	config := matching(configRe)
	props := Properties(root)
	found := count(len(config), "file reads configuration", "files read configuration")
	if refs := EnvReferences(root); len(refs) > 0 {
		found = strings.TrimPrefix(found+", ", ", ") + "application properties reference " + strings.Join(refs, ", ")
	} else if len(props) > 0 && found == "" {
		found = count(len(props), "application property", "application properties")
	}
	add("configuration", config, found, "os", "partial",
		"a settings struct filled from os.Getenv at start: under relaxed binding app.db-url is APP_DBURL; application.properties defaults become the struct's defaults")
	beans := matching(beansRe)
	add("beans and dependency injection", beans, count(len(beans), "bean class", "bean classes"), "", "good", "structs built and wired in main (constructor injection becomes constructor functions); no container")
	have := map[string]bool{}
	for _, s := range a.Starters {
		have[s] = true
	}
	if templates := templateFiles(root); len(templates) > 0 && !have["spring-boot-starter-thymeleaf"] && !have["spring-boot-starter-freemarker"] && !have["spring-boot-starter-mustache"] {
		add("server-side views", templates, count(len(templates), "template", "templates"), "html/template", "none", "each template is rewritten for html/template, and its HTML is a recorded case")
	}
	for _, p := range starterParts {
		if have[p.artifact] {
			parts = append(parts, Part{Part: p.part, Found: "the build declares " + p.artifact, Where: []string{buildFile(a)}, Go: p.goPkg, Fit: p.fit, Note: p.note})
		}
	}
	rank := map[string]int{"none": 0, "partial": 1, "good": 2}
	sort.SliceStable(parts, func(i, j int) bool { return rank[parts[i].Fit] < rank[parts[j].Fit] })
	return parts
}

func buildFile(a *App) string {
	if a.Build == "maven" {
		return "pom.xml"
	}
	return "build.gradle"
}

func templateFiles(root string) []string {
	var out []string
	dir := filepath.Join(root, "src", "main", "resources", "templates")
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if rel, err := filepath.Rel(root, path); err == nil {
				out = append(out, filepath.ToSlash(rel))
			}
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// Covers says a dependency is part of the Spring stack (Spring itself, Jakarta EE, Jackson,
// Hibernate, Micrometer): the framework map, not the dependency table, says where it goes. name
// is a Maven coordinate (`org.springframework.boot:spring-boot-starter-web`) or a package the
// code imports (`org.springframework`, `jakarta.validation`).
func Covers(name string) bool {
	for _, prefix := range []string{"org.springframework", "jakarta.", "javax.persistence", "javax.validation", "javax.servlet",
		"com.fasterxml.jackson", "org.hibernate", "io.micrometer", "org.projectlombok", "lombok", "spring-"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}
