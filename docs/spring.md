# Spring → Go

Move a Spring Boot (MVC, servlet) REST application to idiomatic Go on the standard library
(`net/http`, `encoding/json`, `database/sql`), route by route, with the original jar answering
whatever is not ported yet and every step checked against what the jar recorded. Back to the
[README](../README.md); the general whole-app flow is in [Port a whole app](whole-apps.md), the
Laravel path this one follows is in [Laravel → Laravel Go](laravel.md), and what was run to check
each piece is in [STATUS](STATUS.md).

Scope: Spring Boot 3 MVC REST apps. WebFlux (reactive), server-side views (Thymeleaf, FreeMarker,
JSP), Spring Security and Spring Modulith are found and named, and stay behind the front door in
Java until they are rewritten. The Go side uses no framework and adds no dependency: an
`http.ServeMux` with Go 1.22 patterns. Java units are still bridged one at a time as before (public
static methods through FFM); this path is for the app around them, whose controllers and beans do
not fit a unit bridge.

## The steps

```sh
go-anything analyze --whole-app .
./mvnw -q package -DskipTests          # or ./gradlew bootJar
go-anything app record . --http --inputs requests.jsonl -- java -jar target/<app>.jar --server.port={port}
go-anything obligations . --write
go-anything app front-door . --spring
# port one route, build, replay; again until nothing falls back
(cd go/app && go build -o bin/<binary> .)
go-anything app replay . --build go/app/bin/<binary>
go-anything obligations . --check
go-anything app lift .
```

`demo/real-world/spring-payroll/check.sh` runs all of it on a real Spring Boot 3 app built with
Maven (164 recorded cases, lifted); `demo/spring-notes/check.sh` runs it in about ten seconds with a
JDK-only stand-in for the jar (see below).

### 1. `analyze --whole-app`: what goes where

A repository is a Spring Boot app when its build (`pom.xml`, `build.gradle` or `build.gradle.kts`)
uses `org.springframework.boot` and a class is annotated `@SpringBootApplication`. The version is
the `spring-boot-starter-parent` (or `spring-boot-dependencies`) version, or the Gradle plugin's.
The whole-app plan then has a **Framework** table: each part found, how many, the Go package it goes
to and the fit, the parts with no counterpart first.

| Part | Go | Fit |
| --- | --- | --- |
| controllers and routes (`@RestController`, `@GetMapping`, ...) | `net/http`: a handler per route on an `http.ServeMux` | good |
| JSON bodies (Jackson, `@RequestBody`, `ResponseEntity`) | `encoding/json` | partial: Jackson writes `null` fields and its own date and error formats |
| bean validation (`@Valid`, `@NotBlank`, ...) | plain Go | partial: the checks and Spring's 400 body are written by hand |
| JPA entities, Spring Data repositories | `database/sql` | partial: each derived query becomes the SQL Hibernate runs |
| JDBC (`JdbcTemplate`, `JdbcClient`) | `database/sql` | good |
| `@Transactional` | `db.BeginTx` | partial: propagation and rollback rules by hand |
| error handling (`@ControllerAdvice`, `@ExceptionHandler`, `@ResponseStatus`) | `net/http` | partial: Spring Boot's default error body is a recorded case |
| filters and interceptors | `func(http.Handler) http.Handler` middleware | good |
| `@Scheduled`, `@Async`, events, caching | goroutines, `time.Ticker`, a map with a mutex | partial or good |
| configuration (`@Value`, `@ConfigurationProperties`, `application.properties`/`.yml`) | `os.Getenv` into a settings struct | partial |
| beans and dependency injection | structs wired in `main` | good |
| Spring Security, OAuth2, WebFlux, Thymeleaf/FreeMarker/JSP, Modulith, Data REST, GraphQL | none | **none** |
| Actuator, AMQP, Kafka, Redis, MongoDB, Mail, WebSocket, Spring Cache, Liquibase | a well-known Go package, named in the note | partial |
| Flyway, Lombok | the SQL files stay; plain structs | good |

The decisions of the plan ask whether to port to Go route by route, and, for each part with no
counterpart, whether to rewrite it or keep it in Java behind the front door. Spring's own packages
and the stack around it (`org.springframework*`, `jakarta.*`, `com.fasterxml.jackson*`,
`org.hibernate*`, Micrometer, Lombok) are not asked about one by one, and the units blocked only on
`org.springframework` are covered by the framework decision: the framework table says where they go.
`server.servlet.context-path` (and `spring.mvc.servlet.path`), read from the application's
properties, is the prefix of every route; the `${NAME}` environment variables those properties
reference are listed in the configuration part.

### 2. Obligations: what the Spring app offers

`obligations` reads Java with two detectors, closed-world like the others: a form a detector
cannot read is an unenumerated site and leaves the family `partial` or `unknown`, never silent.

- **Routes** (`java-spring-routes`): every method of a `@RestController` or `@Controller` class
  annotated `@GetMapping`, `@PostMapping`, `@PutMapping`, `@PatchMapping`, `@DeleteMapping` or
  `@RequestMapping` (one route per `method`, `ANY` without one), under the class's
  `@RequestMapping` prefix (every path of an array, every prefix of an array). Paths are joined as
  Spring joins them (`api` + `x` is `/api/x`, an empty path is the prefix alone). The detail names
  the handler (`NoteController.show`) and says when `params`, `headers`, `consumes` or `produces`
  narrow it. Sites: a path that is not a string literal (a constant) or has a `${...}` placeholder,
  a `method` that is not a `RequestMethod` constant, a class-level `method`, a mapping in an
  interface or a class that is not a controller (Spring serves it through the controllers that
  implement or extend it, under their prefix), and functional routes (`RouterFunctions`).
- **Environment** (`java-spring-env`): `System.getenv("X")`; and the Spring properties the code
  reads, by the environment variable that sets each one under relaxed binding (`app.db-url` is
  `APP_DBURL`, `my.list[0].name` is `MY_LIST_0_NAME`): `@Value("${...}")` (every placeholder,
  defaults dropped, nested defaults read) and `env.getProperty(...)` /
  `environment.getRequiredProperty(...)`. Sites: a name that is not a literal, `System.getenv()`
  read whole, SpEL (`#{...}`) and `@ConfigurationProperties` (a whole tree bound at once).
  `System.getProperty` reads JVM system properties, not the environment, and is not listed.

Commands, flags and error paths of Java have no detector: they stay open until a person attests
them, as for every language.

### 3. The Spring front door

`app front-door --spring` needs a recorded server (`app record --http`) whose command takes its
port from `{port}` (`--server.port={port}`) or `PORT`. It writes `go/app` as a plain Go server:

| File | What it is |
| --- | --- |
| `go.mod` | the front door's own module, `go 1.25`, no dependency |
| `main.go` | starts the original jar on a port of its own, builds the mux (`routes.Register`), serves it on `PORT` (8080 by default) |
| `routes/routes.go` | yours: `Register(mux)`; the routes still to port are listed as the Go patterns they become (`mux.HandleFunc("GET /api/notes/{id}" ...)`, with the handler and the checks Go's pattern cannot make) |
| `routes/serve.go` | `Matches`, `Handler` and `Unmatched`: the mux served as Spring serves routes (below); it stays after the lift |
| `routes/original.go` | `WithOriginal`: the fallback to the jar |
| `original/` | the HTTP front door's package: starts the original, proxies, counts every fallback |
| `AGENTS.md` | the porting loop for an agent |

From a Spring path to a Go pattern: `{id}` is the same (`r.PathValue("id")`); `{id:\d+}` becomes
`{id}` and its regexp a check for the handler; `{*rest}` and a trailing `**` become `{rest...}`;
`*` becomes a named segment; `ANY` is a pattern without a method. A variable beside literal text in
one segment (`/{name}.pdf`) has no Go pattern: the list says so, and the handler matches it itself.

How a request reaches the original: `WithOriginal` asks the mux which pattern takes the request
(`mux.Handler`). A request no pattern takes goes to the jar as it came in; so does a known path with
a method no pattern has (Go would answer 405 on its own, and the jar may still have that route).
`http.ServeMux` also redirects on its own: `//x` to `/x` (307) and `/tree` to `/tree/` (301), where
Spring answers the path as it is. `routes.Matches` treats such a request as matched by nothing, so it
goes to the jar too. Once every route is ported, set `routes.Unmatched` to what the jar answers the
requests no route takes (Spring Boot's 404 or its error body): from then on nothing falls back.
Each fallback is one line in `GO_ANYTHING_FALLBACK_LOG` and the journal, exactly as with the
`net/http` front door, so a fresh front door replays 100% at 100% fallback.

`app wire` does not apply: the Spring front door has no port modules. Porting a route is a handler
and a line in `routes/routes.go`. `app replay` reports the fallback per route from
`go/OBLIGATIONS.json`, as for Laravel.

### 4. Lift

`app lift` refuses while any recorded case fails or falls back, while `obligations --check` lists
anything, and while code other than the generated `main.go` and `routes/original.go` still reaches
the original (`<module>/original` imported, or `WithOriginal` called). Then, on a copy, it writes the
plain `main.go` (the mux behind `routes.Handler`, no original), removes `original/` and
`routes/original.go`, runs gofmt, `go vet` and `go test`, builds, and replays the lifted binary with
the original's entry point moved away; only when all of that passes does it replace `go/app`.

## What Spring does differently

| Difference | What to do |
| --- | --- |
| Jackson writes `null` for a null field; `encoding/json` with `omitempty` drops it | match the recording: pointer fields without `omitempty` |
| Spring Boot's error body is `{"timestamp","status","error","path"}`; the timestamp changes on every request | answer the same shape, and record with `--normalize timestamps` so the ISO-8601 time is not compared |
| the `Allow` header of a 405 lists the same methods in an order that changes from one start of the jar to the next | record with a normalizer over the list, e.g. `--normalize 'allow-order=\b(?:GET\|HEAD\|POST\|PUT\|PATCH\|DELETE\|OPTIONS)(?:, (?:GET\|HEAD\|POST\|PUT\|PATCH\|DELETE\|OPTIONS))+\b'` (normalizers apply to headers too) |
| Jackson reads a number or boolean into a `String` field as its text, ignores unknown properties, and escapes only `"`, `\` and control characters | read with `json.Decoder.UseNumber` into `any` and convert; write strings yourself or with `SetEscapeHTML(false)` |
| `@ExceptionHandler` returning a `String` writes it in the first type the client accepts (`text/plain;charset=UTF-8` by default) | read `Accept` as the recording shows |
| a 404 or 405 no route takes, and paths such as `//x` or `/x/` that Go's mux would redirect | set `routes.Unmatched` in `Register` to Spring Boot's 404 (with its `Vary` header) and 405 (with `Allow`) |
| `ResponseEntity.notFound().build()` and `void` handlers answer with no body | `w.WriteHeader` with no write |
| path matching: Spring 6 does not match a trailing slash by default; Go's mux redirects | `routes.Matches` keeps Go's redirects out |
| configuration: relaxed binding reads `APP_DBURL` for `app.db-url` | read the same variable names |
| Hibernate's SQL | `spring.jpa.show-sql=true` prints what each repository method runs |

Not handled: Spring Security's filter chain (sessions, CSRF, CORS) is not read; a request it would
refuse is still proxied when no Go route takes it, and a ported route answers without it. WebFlux
routes are read like MVC ones but the reactive stack is out of scope. Messaging listeners and
scheduled tasks are not proxied (only HTTP is). The routes in `go/OBLIGATIONS.json` do not carry the
context path (the front door's list does), so under a context path `app replay` lists the requests
that fall back by request rather than by route.

## The demos

[demo/real-world/spring-payroll](../demo/real-world/spring-payroll/README.md) is the `nonrest`
app of spring-guides/tut-rest (Spring Boot 3.5, Spring MVC, Spring Data JPA on H2): `check.sh`
clones it, builds the jar with Maven, replays the jar's recording (164/164: 39 requests and 125
traps), makes a fresh `--spring` front door (164/164 at 100% fallback), replays the port in
`go/app` (164/164 at 0% fallback), checks the obligations and lifts it (164/164 with the jar
hidden). Its README lists what the port had to match.

`demo/spring-notes/check.sh` runs the whole path on `testdata/fixtures/frontdoor/spring-server`:
a Spring Boot app's source, which `analyze` and `obligations` read, and `standin/Original.java`, a
single Java file on the JDK's own HTTP server that answers what the controller answers and is run in
place of the jar. It is not Spring: it keeps the demo and the tests to a JDK, with no Maven and no
download.
