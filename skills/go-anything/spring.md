# A Spring Boot app to Go

Use this when the user wants a Spring Boot (MVC, servlet) REST application moved to Go. The Go side
is idiomatic Go on the standard library (`net/http`, `encoding/json`, `database/sql`): no framework,
no new dependency. The jar keeps answering whatever is not ported; every step is checked against
what it recorded. The full reference is `docs/spring.md` in the go-anything repository; a worked
example is `demo/spring-notes` (with a stand-in for the jar: it is not Spring).

Do not bridge Spring controllers or beans as units: `bridge` takes public static methods, and a
Spring app's work happens in instances the container builds. This path moves the app around them.

## 1. Plan and record

```sh
go-anything analyze --whole-app .      # the Framework table: what goes where, what Go lacks
```

Put the decisions of the plan to the user, one at a time: above all each part with no counterpart
(Spring Security, WebFlux, Thymeleaf/JSP, Modulith, ...): rewrite it, or keep it in Java behind the
front door.

Build the jar (`./mvnw package -DskipTests` or `./gradlew bootJar`) and record it as a server. Work
on a copy and a test database. Reset the database before each start and dump it after each
request, so writes are compared too, and normalize Spring Boot's error timestamps:

```sh
go-anything app record . --http --inputs requests.jsonl \
  --db-reset "..." --db-dump "..." --normalize timestamps \
  -- java -jar target/<app>.jar --server.port='{port}'
go-anything app replay .                 # the jar must pass 100%
go-anything obligations . --write        # every route, every environment variable read
```

Requests run in name order against one server start: name them `001-...`, `002-...`.

## 2. The front door

```sh
go-anything app front-door . --spring
```

`go/app` is now a Go server answering 100% of the recorded cases at 100% fallback.
`routes/routes.go` lists, in comments, the routes still to port as the Go patterns they become.

## 3. Port one route at a time

1. Read the controller method, its request and response types (Jackson), its validation, its
   exception handlers and the repository or service it calls.
2. Write the handler (`func(w http.ResponseWriter, r *http.Request)`, `r.PathValue("id")`). Answer
   what the jar answers: status, the headers it sends, the body byte for byte (Jackson writes `null`
   fields; `ResponseEntity.notFound().build()` has no body; Spring Boot's error body is
   `{"timestamp","status","error","path"}`), and the same rows in the database (the SQL Hibernate
   ran: `spring.jpa.show-sql=true`).
3. Register it in `routes/routes.go` (`mux.HandleFunc("GET /api/notes/{id}", ...)`) and delete its
   comment line. A `{id:\d+}` path has its regexp checked in the handler.
4. `(cd go/app && go build -o bin/<binary> .)` and
   `go-anything app replay . --build go/app/bin/<binary>`: every case must pass, and the route must
   leave the "still falling back" list. `--case <name>` reruns one case.

Keep the original's bugs: a 1:1 port answers what the original answers. When every route is
ported, set `routes.Unmatched` (in `Register`) to what the jar answers a request no route takes:
until then those requests, and the ones `http.ServeMux` would redirect on its own (`//x`,
`/tree` → `/tree/`), go to the jar. Do not touch `routes/original.go` or `main.go`: `app lift`
replaces them.

## 4. Lift

```sh
go-anything obligations . --check        # what still blocks the lift
go-anything app lift .
```

Waivers and attestations are the user's to decide: show them what `--check` lists and ask, then run
`obligations waive` or `obligations attest` with their reason (the `main` methods of the Spring app
are exports no case exercises: the Go `main` replaces them). `app lift` refuses while any case fails
or falls back; when it lifts, the binary is replayed with the original's entry point moved away.
Report the fallback rate at each step and what was measured, never more.
