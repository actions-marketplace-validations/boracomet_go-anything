# Migration Skills

`go-anything` ships 16 free, offline, local migration skills embedded in the binary. Each skill is a focused task guide for coding agents covering what to inspect in the original codebase, Go-specific traps with compilable fixes, the `go-anything` commands that prove parity, and a pre-ship checklist.

## Using skills

```sh
# List all embedded migration skills
go-anything skills

# Read one skill
go-anything skills show port-partial-updates

# Install all skills (or named ones) into your detected coding agents
go-anything skills install
go-anything skills install port-http-service verify-json-ids --agent claude

# Preview without writing, or write to a custom directory
go-anything skills install --dry-run
go-anything skills install --dir ./agent-skills

# Overwrite locally edited skill files explicitly
go-anything skills install --force
```

Coding agents connected to `go-anything mcp` can also query them directly with the `skills` MCP tool (`action: "list"` or `action: "get"` with `name`).

## Available skills

### Porting guides

| Skill | When to use |
| --- | --- |
| [`port-cli`](../skills/port-cli/SKILL.md) | Porting a command-line tool while keeping flags, exit codes, stdout/stderr separation and stdin behavior identical. |
| [`port-database-layer`](../skills/port-database-layer/SKILL.md) | Porting ORM models, repositories and SQL queries to `database/sql` while preserving `NULL` semantics, transactions and row ordering. |
| [`port-http-service`](../skills/port-http-service/SKILL.md) | Porting an HTTP or REST API service to `net/http` route by route behind a front door. |
| [`port-partial-updates`](../skills/port-partial-updates/SKILL.md) | Preserving omitted, explicit `null` and zero-value semantics in `PATCH` endpoints and partial update Go structs. |
| [`port-protobuf`](../skills/port-protobuf/SKILL.md) | Porting protobuf wire codecs, ProtoJSON serializers and gRPC handlers without breaking field presence or `int64` string encoding. |
| [`port-python-extension`](../skills/port-python-extension/SKILL.md) | Porting a hot Python module or C/Cython extension behind a Go cgo shared library with batching and Python numeric parity. |
| [`port-queue-worker`](../skills/port-queue-worker/SKILL.md) | Porting queue consumers and background job workers while preserving retries, idempotency, dead-lettering and offset commits. |
| [`port-scheduled-jobs`](../skills/port-scheduled-jobs/SKILL.md) | Porting cron jobs, timers and calendar math across IANA time zones and DST transitions. |
| [`port-streams`](../skills/port-streams/SKILL.md) | Porting streaming parsers and chunked decoders handling multi-byte UTF-8 across chunk boundaries and partial writes. |

### Verification and review guides

| Skill | When to use |
| --- | --- |
| [`review-migration`](../skills/review-migration/SKILL.md) | Auditing a Go port or whole-app migration with `map`, `log`, `gate`, `rules`, `obligations` and `app drift` before cut-over. |
| [`verify-benchmarks`](../skills/verify-benchmarks/SKILL.md) | Measuring honest end-to-end speedup including bridge overhead while avoiding dead-code elimination and stale results. |
| [`verify-child-processes`](../skills/verify-child-processes/SKILL.md) | Verifying external command execution without shell injection, pipe deadlocks, misclassified exit codes or orphaned subprocesses. |
| [`verify-concurrency`](../skills/verify-concurrency/SKILL.md) | Catching data races, stale out-of-order results and leaked goroutines on `context.Context` cancellation. |
| [`verify-fallback`](../skills/verify-fallback/SKILL.md) | Proving that the Go port actually ran instead of silently falling back to the original runtime. |
| [`verify-file-state`](../skills/verify-file-state/SKILL.md) | Verifying atomic file saves, case-insensitive path safety and forward-compatible schema upgrades. |
| [`verify-json-ids`](../skills/verify-json-ids/SKILL.md) | Preventing silent IEEE-754 precision loss on 64-bit integer IDs over `2^53` across JSON, JS and Go boundaries. |
