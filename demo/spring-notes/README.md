# spring-notes

Spring → Go with the CLI, end to end, in about ten seconds: `analyze --whole-app`, `obligations`,
`app record --http`, `app front-door --spring`, a port of every route on the standard library's
`http.ServeMux`, and `app lift`. How the path works: [docs/spring.md](../../docs/spring.md).

The app is `testdata/fixtures/frontdoor/spring-server`: a Spring Boot 3 app's source (`pom.xml`,
`NoteController` with four routes), which `analyze` and `obligations` read, and
`standin/Original.java`, which is run in place of its jar. The stand-in is a single Java file on the
JDK's own `com.sun.net.httpserver` that answers what the controller answers. **It is not Spring**:
it keeps the demo to a JDK, with no Maven and no download. The port is
`testdata/fixtures/frontdoor/glue/spring-routes-all.go.txt`.

```sh
./check.sh    # needs go and a JDK 17 or newer
```

`check.sh` on 2026-12-07 (macOS arm64, OpenJDK 27.0.1.1) printed:

```
1. Framework: spring 3.3.4 → Go standard library (net/http, encoding/json, database/sql)
2. obligations: 4 routes, enumerated
3. fresh front door: 56/56 cases passed, Fallback rate: 100.0% (56/56)
4. ported front door: 56/56 cases passed, Fallback rate: 0.0% (0/56)
5. lift: 56/56 cases pass against the lifted binary with the original hidden (moved away for the run: standin); 0 cases fell back to the original
```

The 56 cases are the five requests of `inputs.jsonl` and the 51 traps `app record` adds (odd
paths, unknown routes, huge ids). One of them, `GET /api//99`, is why the front door has
`routes/serve.go`: Go's `http.ServeMux` answers it with a 307 to `/api/99` on its own, which the jar
does not.
