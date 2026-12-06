package java

import (
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"

	_ "github.com/boracomet/go-anything/internal/lang/java"
)

func detect(t *testing.T, d obligations.Detector, path, src string) obligations.Surface {
	t.Helper()
	f := &obligations.File{Path: path, Source: []byte(src), Lang: core.LangJava}
	return d.Detect(f)
}

func names(s obligations.Surface, fam obligations.Family) []string {
	var out []string
	for _, f := range s.Found {
		if f.Family == fam {
			out = append(out, f.Name)
		}
	}
	sort.Strings(out)
	return out
}

func sites(s obligations.Surface, fam obligations.Family) []string {
	var out []string
	for _, u := range s.Unresolved {
		if u.Family == fam {
			out = append(out, u.Reason)
		}
	}
	return out
}

func same(t *testing.T, what string, got, want []string) {
	t.Helper()
	sort.Strings(want)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("%s:\n got  %q\n want %q", what, got, want)
	}
}

func TestSpringRoutesAreReadUnderTheirClassPrefix(t *testing.T) {
	s := detect(t, routes{}, "src/main/java/a/UserController.java", `package a;

import org.springframework.web.bind.annotation.*;

@RestController
@RequestMapping({"/api/users", "v1/users"})
class UserController {
    @GetMapping
    List<User> index() { return null; }

    @GetMapping({"/{id}", "/by-id/{id:\\d+}"})
    User show(@PathVariable long id) { return null; }

    @PostMapping(path = "", consumes = "application/json")
    User store(@RequestBody User u) { return u; }

    @org.springframework.web.bind.annotation.PutMapping(value = "/" + "{id}")
    User update() { return null; }

    @RequestMapping(path = "/{id}", method = RequestMethod.PATCH)
    User patch() { return null; }

    @RequestMapping("/any")
    String any() { return ""; }

    String notAHandler() { return ""; }

    static class Inner {
        @GetMapping("/inner") String inner() { return ""; }
    }
}
`)
	same(t, "routes", names(s, obligations.Route), []string{
		"ANY /api/users/any", "ANY /v1/users/any",
		"GET /api/users", "GET /v1/users",
		"GET /api/users/{id}", "GET /v1/users/{id}", "GET /api/users/by-id/{id:\\d+}", "GET /v1/users/by-id/{id:\\d+}",
		"PATCH /api/users/{id}", "PATCH /v1/users/{id}",
		"POST /api/users", "POST /v1/users",
		"PUT /api/users/{id}", "PUT /v1/users/{id}",
	})
	for _, f := range s.Found {
		if f.Name == "POST /api/users" && f.Detail != "UserController.store (only when its consumes match)" {
			t.Errorf("the detail of a narrowed route: %q", f.Detail)
		}
	}
	// The inner class is no controller: its mapping is a site, not a route.
	if got := sites(s, obligations.Route); len(got) != 1 || !strings.Contains(got[0], "Inner.inner") {
		t.Errorf("sites: %q", got)
	}
	if len(s.Recognised) != 1 || s.Recognised[0].Name != "spring-mvc" {
		t.Errorf("recognised: %v", s.Recognised)
	}
}

func TestSpringRoutesItCannotReadAreSites(t *testing.T) {
	s := detect(t, routes{}, "A.java", `package a;
@RestController
@RequestMapping(Paths.USERS)
class A {
    @GetMapping("/x") String x() { return ""; }
}

@RestController
class B {
    @GetMapping(Paths.ONE) String one() { return ""; }
    @GetMapping("${app.base}/two") String two() { return ""; }
    @RequestMapping(value = "/three", method = SOME_METHODS) String three() { return ""; }
    @GetMapping("/four") String four() { return ""; }
}

interface Api {
    @GetMapping("/five") String five();
}

@Configuration
class Routes {
    RouterFunction<ServerResponse> r() { return RouterFunctions.route().GET("/six", h).build(); }
}
`)
	same(t, "routes", names(s, obligations.Route), []string{"GET /four"})
	got := sites(s, obligations.Route)
	for _, want := range []string{"@RequestMapping path of A", "path of B.one", "property placeholder", "method of B.three", "Api.five is mapped in an interface", "functional routes"} {
		found := false
		for _, g := range got {
			if strings.Contains(g, want) {
				found = true
			}
		}
		if !found {
			t.Errorf("no site says %q: %q", want, got)
		}
	}
}

func TestJoinPathIsSprings(t *testing.T) {
	for _, c := range [][3]string{
		{"", "", "/"}, {"/api", "", "/api"}, {"api", "x", "/api/x"}, {"/api/", "/x", "/api/x"}, {"", "x", "/x"}, {"/", "/", "/"},
	} {
		if got := joinPath(c[0], c[1]); got != c[2] {
			t.Errorf("joinPath(%q, %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

func TestJavaEnvReadsGetenvValueAndEnvironment(t *testing.T) {
	s := detect(t, env{}, "src/main/java/a/Config.java", `package a;
@Component
@ConfigurationProperties(prefix = "mail")
class Config {
    @Value("${app.db-url}") String url;
    @Value("${app.timeout:${DEFAULT_TIMEOUT:30}}s") String timeout;
    @Value("#{systemProperties['x']}") String spel;
    @Value(VALUE) String constant;
    private final Environment env;

    String read(String name) {
        String a = System.getenv("API_KEY");
        String b = System.getenv(name);
        Map<String, String> all = System.getenv();
        String c = env.getProperty("feature.list[0].name");
        String d = this.environment.getRequiredProperty("server.port");
        String e = props.getProperty("not.spring");
        String f = System.getProperty("user.home");
        return a + b + c + d + e + f;
    }
}
`)
	same(t, "env", names(s, obligations.Env), []string{"API_KEY", "APP_DBURL", "APP_TIMEOUT", "DEFAULT_TIMEOUT", "FEATURE_LIST_0_NAME", "SERVER_PORT"})
	got := strings.Join(sites(s, obligations.Env), "\n")
	for _, want := range []string{"MAIL_* variables", "SpEL", "@Value is not a string literal", "not a string literal", "whole environment"} {
		if !strings.Contains(got, want) {
			t.Errorf("no site says %q:\n%s", want, got)
		}
	}
}

func TestPlaceholdersAndRelaxedBinding(t *testing.T) {
	keys, ok := Placeholders("jdbc:${DB_HOST:localhost}:${db.port:${PORT:5432}}/x")
	if !ok || strings.Join(keys, ",") != "DB_HOST,db.port,PORT" {
		t.Errorf("placeholders: %q %v", keys, ok)
	}
	if _, ok := Placeholders("${open"); ok {
		t.Error("an unclosed placeholder reads")
	}
	for key, want := range map[string]string{"app.db-url": "APP_DBURL", "my.list[0].name": "MY_LIST_0_NAME", "PORT": "PORT", "a b": ""} {
		if got := RelaxedEnv(key); got != want {
			t.Errorf("RelaxedEnv(%q) = %q, want %q", key, got, want)
		}
	}
}

func TestTheLedgerOfASpringApp(t *testing.T) {
	root := filepath.Join("..", "..", "..", "testdata", "fixtures", "analyze", "spring")
	l, err := obligations.Build(root, obligations.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if l.Language != core.LangJava || l.Shape != "server" {
		t.Fatalf("language %s, shape %s", l.Language, l.Shape)
	}
	var got []string
	for _, o := range l.Of(obligations.Route) {
		got = append(got, o.Name)
	}
	sort.Strings(got)
	same(t, "routes", got, []string{"GET /health", "HEAD /health", "GET /api/notes", "POST /api/notes", "GET /api/notes/{id}", "DELETE /api/notes/{id}"})
	if r := l.Family(obligations.Route); r.Completeness != obligations.Enumerated {
		t.Errorf("routes: %s (%v)", r.Completeness, r.Reason)
	}
	got = nil
	for _, o := range l.Of(obligations.Env) {
		got = append(got, o.Name)
	}
	sort.Strings(got)
	same(t, "env", got, []string{"APP_VERSION", "NOTES_PAGESIZE"})
}
