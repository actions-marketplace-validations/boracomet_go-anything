# spring-payroll

The `nonrest` app of [spring-guides/tut-rest](https://github.com/spring-guides/tut-rest)
(Apache-2.0, commit `a8f1453`, Spring Boot 3.5.16: Spring MVC, Spring Data JPA, H2), moved to the
Go standard library (`net/http`) with `app front-door --spring`, checked against the running jar
at each step, then lifted. It is the guide's payroll service: `EmployeeController`'s five mappings
on `/employees` and `/employees/{id}`, an `@ControllerAdvice` that turns a missing employee into a
404, and two employees `LoadDatabase` saves at start-up. How the path works:
[docs/spring.md](../../../docs/spring.md).

| Folder or file | What it is |
| --- | --- |
| `go/app` | the Go app as it stands before the lift: `routes/routes.go` (the five routes), `routes/employees.go` (the handlers and an in-memory store that answers as the H2 table did), `routes/errors.go` (Spring Boot's error body, its 404 and 405), and the front door's `main.go`, `routes/serve.go`, `routes/original.go` and `original/` |
| `go/app-cases` | what `app record --http` recorded from the jar: the 39 requests of `inputs.jsonl` and 125 traps, in order, on one running server |
| `go/OBLIGATIONS.json`, `go/DECISIONS.md`, `go/obligations-decisions.toml` | the obligations ledger, and the waiver (the `main` entry point) and attestation the lift needed |
| `inputs.jsonl` | the 39 requests given to `app record --inputs`: CRUD, ids that are not numbers or do not fit a `Long`, bad JSON, the wrong content type, an id in a POST body, PATCH, `//employees`, a trailing slash, a query, HEAD |
| `check.sh` | the whole demo from a fresh clone |
| `LICENSE-tut-rest` | the guide's Apache-2.0 licence: the port is derived from its code |

The Java app is not copied here: `check.sh` clones it, builds `nonrest` with the guide's Maven
wrapper, and copies this `go/` folder into `nonrest/`.

## The results

`check.sh` on 2026-12-07 (macOS 27 arm64, Apple M2 Pro, OpenJDK 27.0.1.1, Go 1.27.4, a fresh clone)
printed (the work folder's path left out):

```
spring-payroll demo at a8f1453f62c54e99c7b2dc51ff935d67bb8489c9:
  1. Spring jar: 164/164 cases passed
  2. fresh Spring front door: 164/164 cases passed, Fallback rate: 100.0% (164/164)
  3. ported front door: 164/164 cases passed, Fallback rate: 0.0% (0/164)
  4. obligations: Standing of the original's obligations (Java): nothing blocks `app lift`.
  5. lift: 164/164 cases pass against the lifted binary with the original hidden (moved away for the run: target); 0 cases fell back to the original
```

Each case compares the status, the headers that matter and the body. The cases run in order on
one server, so the state carries over: the ids `POST` and `PUT` hand out (3, 4, …), the rows a
`PUT` changed and a `DELETE` removed, the list after each.

The recording uses two normalizers, saved in `go/app-cases/go-anything.json`: `timestamps`, for
the `timestamp` of Spring Boot's error body, and `allow-order`, a regular expression over a list
of methods, because the jar's `Allow` header on a 405 lists the same methods in a different order
from one start to the next.

## What the port had to match

Read from the recording, not from the Java code; each line is a recorded case.

- **JSON**: `application/json` with no charset; properties in getter order (`id`, `name`, `role`);
  `null` written for a missing name or role; `<`, `>` and non-ASCII text written as they are
  (Jackson escapes only `"`, `\` and control characters).
- **Reading the body**: unknown properties ignored; a number or boolean given for `name` or `role`
  taken as its text (`{"name": 7, "role": true}` saves `"7"` and `"true"`); an empty or malformed
  body a 400; a body that is not `application/json` (or `application/*+json`) a 415 with
  `Accept: application/json, application/*+json`.
- **`{id}`**: read as `Long.parseLong` reads it: `-9223372036854775808` and
  `9223372036854775807` are ids (404 when there is no such row), `9223372036854775808`, `abc`
  and `%C4%B0stanbul` are a 400.
- **The missing employee**: `EmployeeNotFoundAdvice` answers 404 with the text
  `Could not find employee N`, as `text/plain;charset=UTF-8`, or as the first type the client
  accepts (`Accept: application/json` gets the same text as `application/json`).
- **Saving**: `PUT` on an id with no row saves the body as a new employee with the next id; a
  `POST` whose body carries an `id` with no row is a 500 (Hibernate refuses to merge it) and
  takes no id from the sequence; `DELETE` answers 200 with no body, whether or not the row was
  there.
- **Everything else**: Spring Boot's error body
  (`{"timestamp", "status", "error", "path"}`, the path as it was requested); a 405 with `Allow`
  on `/employees` and `/employees/{id}`; a 404 with `Vary: Origin, Access-Control-Request-Method,
  Access-Control-Request-Headers` elsewhere, `//employees` and `/employees/` included, which
  Spring answers where Go's `ServeMux` would redirect. `routes/serve.go` hands those to
  `routes.Unmatched`, which `Register` sets.

## What the demo found in go-anything

A path that starts with `//` (`//employees`, and the trap cases `//%C4%B0stanbul` and the like) was
sent by `app record` and `app replay` as the absolute form `GET http://%C4%B0stanbul`, another
request, while the front door's proxy sent it as it was; the jar answered the two differently, and
the fresh front door failed 7 cases. `app record` and `app replay` now send such a path byte for
byte (`internal/apphttp`, with a test), and the recording above was made after the fix.

## Licences

tut-rest's code is Apache-2.0 (`LICENSE-tut-rest`, its `LICENSE.code.txt`); its guide text is
under its own licence and nothing of it is copied here. The Go port in `go/app/routes` is derived
from the guide's `nonrest` code and is offered under the same Apache-2.0 terms; the rest of this
folder is go-anything's (MIT). The employees' names in the recording are the guide's sample data.
