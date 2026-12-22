# Migration Skills

`go-anything` ships free, offline, local migration skills embedded in the binary; `go-anything skills` lists them all. Each skill is a focused task guide for coding agents covering what to inspect in the original codebase, Go-specific traps with compilable fixes, the `go-anything` commands that prove parity, and a pre-ship checklist.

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

### Planning and working method

| Skill | When to use |
| --- | --- |
| [`decide-what-to-port`](../skills/decide-what-to-port/SKILL.md) | Choosing units worth moving to Go from a profile and a crossing cost, and naming the cases where a port is the wrong answer. |
| [`fix-mismatches`](../skills/fix-mismatches/SKILL.md) | Turning a red `diff` into a fixed port: groups, one shrunk case, the cause, and no recorded answers pasted in. |
| [`follow-the-original`](../skills/follow-the-original/SKILL.md) | Keeping a port right while the original changes: stale recordings, `map --check`, `app drift` and what to do with each verdict. |
| [`shadow-before-switch`](../skills/shadow-before-switch/SKILL.md) | Running the port beside the original on real calls, with sampling, a journal and an end that was agreed before. |

### Porting guides

| Skill | When to use |
| --- | --- |
| [`port-cancellation`](../skills/port-cancellation/SKILL.md) | Porting timeouts, aborts and client disconnects to contexts: what stops, what must still finish, and who waits. |
| [`port-cli`](../skills/port-cli/SKILL.md) | Porting a command-line tool while keeping flags, exit codes, stdout/stderr separation and stdin behavior identical. |
| [`port-database-layer`](../skills/port-database-layer/SKILL.md) | Porting ORM models, repositories and SQL queries to `database/sql` while preserving `NULL` semantics, transactions and row ordering. |
| [`port-http-service`](../skills/port-http-service/SKILL.md) | Porting an HTTP or REST API service to `net/http` route by route behind a front door. |
| [`port-partial-updates`](../skills/port-partial-updates/SKILL.md) | Preserving omitted, explicit `null` and zero-value semantics in `PATCH` endpoints and partial update Go structs. |
| [`port-protobuf`](../skills/port-protobuf/SKILL.md) | Porting protobuf wire codecs, ProtoJSON serializers and gRPC handlers without breaking field presence or `int64` string encoding. |
| [`port-python-extension`](../skills/port-python-extension/SKILL.md) | Porting a hot Python module or C/Cython extension behind a Go cgo shared library with batching and Python numeric parity. |
| [`port-queue-worker`](../skills/port-queue-worker/SKILL.md) | Porting queue consumers and background job workers while preserving retries, idempotency, dead-lettering and offset commits. |
| [`port-reconnecting-clients`](../skills/port-reconnecting-clients/SKILL.md) | Porting clients that lose their connection and resume from a position without duplicates or silent gaps. |
| [`port-reports`](../skills/port-reports/SKILL.md) | Porting invoices, exports and totals with the same rounding, digit grouping, column order and locale formats. |
| [`port-retries`](../skills/port-retries/SKILL.md) | Porting retry logic with backoff, jitter, `Retry-After`, a retry budget and one idempotency key per operation. |
| [`port-scheduled-jobs`](../skills/port-scheduled-jobs/SKILL.md) | Porting cron jobs, timers and calendar math across IANA time zones and DST transitions. |
| [`port-server-sent-events`](../skills/port-server-sent-events/SKILL.md) | Porting `text/event-stream` endpoints and clients: framing, ids, flushing, deadlines and disconnects. |
| [`port-streams`](../skills/port-streams/SKILL.md) | Porting streaming parsers and chunked decoders handling multi-byte UTF-8 across chunk boundaries and partial writes. |
| [`port-websocket-streams`](../skills/port-websocket-streams/SKILL.md) | Porting WebSocket servers and clients: message order, one writer, slow readers, fragments and close codes. |

### Verification and review guides

| Skill | When to use |
| --- | --- |
| [`review-language-pitfalls`](../skills/review-language-pitfalls/SKILL.md) | Checking a port against what the source language and Go spell the same and mean differently, per language. |
| [`review-migration`](../skills/review-migration/SKILL.md) | Auditing a Go port or whole-app migration with `map`, `log`, `gate`, `rules`, `obligations` and `app drift` before cut-over. |
| [`verify-aliasing`](../skills/verify-aliasing/SKILL.md) | Finding slices, maps and buffers that are shared by accident, or copied where the caller expected a change. |
| [`verify-benchmarks`](../skills/verify-benchmarks/SKILL.md) | Measuring honest end-to-end speedup including bridge overhead while avoiding dead-code elimination and stale results. |
| [`verify-child-processes`](../skills/verify-child-processes/SKILL.md) | Verifying external command execution without shell injection, pipe deadlocks, misclassified exit codes or orphaned subprocesses. |
| [`verify-concurrency`](../skills/verify-concurrency/SKILL.md) | Catching data races, stale out-of-order results and leaked goroutines on `context.Context` cancellation. |
| [`verify-credential-scope`](../skills/verify-credential-scope/SKILL.md) | Proving that tokens, cookies and certificates go only where the original sent them, across redirects, logs and pools. |
| [`verify-fallback`](../skills/verify-fallback/SKILL.md) | Proving that the Go port actually ran instead of silently falling back to the original runtime. |
| [`verify-file-state`](../skills/verify-file-state/SKILL.md) | Verifying atomic file saves, case-insensitive path safety and forward-compatible schema upgrades. |
| [`verify-http-transport`](../skills/verify-http-transport/SKILL.md) | Comparing what goes over the wire: header case, automatic gzip, HTTP/2, keep-alive, proxies and cut-off bodies. |
| [`verify-json-ids`](../skills/verify-json-ids/SKILL.md) | Preventing silent IEEE-754 precision loss on 64-bit integer IDs over `2^53` across JSON, JS and Go boundaries. |
| [`verify-recording`](../skills/verify-recording/SKILL.md) | Finding what a green `diff` did not check, with `cases`, `coverage` and `mutate`, and adding the inputs. |
| [`verify-schema-evolution`](../skills/verify-schema-evolution/SKILL.md) | Checking that old readers keep unknown fields and do not guess at enum values they do not know. |
| [`verify-stream-memory`](../skills/verify-stream-memory/SKILL.md) | Proving that a long stream runs in a fixed amount of memory, with bounded queues and a heap profile. |

### Apps and desktop software

| Skill | When to use |
| --- | --- |
| [`verify-session-restore`](../skills/verify-session-restore/SKILL.md) | Bringing windows, tabs and drafts back after a restart or crash, from files that may be cut in half. |
| [`verify-profile-isolation`](../skills/verify-profile-isolation/SKILL.md) | Keeping profiles and workspaces apart: folders, caches, locks and the environment of child processes. |
| [`verify-idle-work`](../skills/verify-idle-work/SKILL.md) | Finding polling, timer wakeups and goroutines that cost CPU while nothing happens. |
| [`verify-native-install`](../skills/verify-native-install/SKILL.md) | Installing and starting the Go library or binary on every system: architecture, libc, signing, fallback. |
| [`port-plugin-contracts`](../skills/port-plugin-contracts/SKILL.md) | Porting a host for plugins: versions, optional hooks, callbacks and errors across the boundary. |
| [`port-command-routing`](../skills/port-command-routing/SKILL.md) | Porting subcommands, aliases, abbreviations and shortcuts with the same precedence and errors. |

### Agents, queues and files

| Skill | When to use |
| --- | --- |
| [`port-agent-tools`](../skills/port-agent-tools/SKILL.md) | Porting the tools of an AI agent: streamed arguments, approval, and retries that do not repeat an effect. |
| [`port-kafka-consumer`](../skills/port-kafka-consumer/SKILL.md) | Porting a Kafka consumer: committed offsets, rebalances, poison messages and replays after a crash. |
| [`verify-async-writes`](../skills/verify-async-writes/SKILL.md) | Verifying background writes: order, flush, `fsync`, backpressure and errors that arrive late. |
| [`verify-file-identity`](../skills/verify-file-identity/SKILL.md) | Deciding whether two paths are one file: renames, symlinks, inodes, letter case and watchers. |
| [`verify-cache-locale`](../skills/verify-cache-locale/SKILL.md) | Verifying caches and locales: ETag, `Vary`, time zones, sorting and upper case by language. |

### Text and editors

| Skill | When to use |
| --- | --- |
| [`verify-text-positions`](../skills/verify-text-positions/SKILL.md) | Converting offsets and columns between UTF-16, UTF-8, runes and graphemes, for editors and LSP. |
| [`port-editor-behavior`](../skills/port-editor-behavior/SKILL.md) | Porting an editor's core: several edits at once, selections, undo groups, line endings and composition. |

### Audio, video and images

| Skill | When to use |
| --- | --- |
| [`verify-audio-cuts`](../skills/verify-audio-cuts/SKILL.md) | Verifying cuts and crossfades sample by sample: positions, rounding, gains and channel order. |
| [`verify-video-seeking`](../skills/verify-video-seeking/SKILL.md) | Verifying seeks and cuts by keyframe: time bases, B-frames and the off-by-one frame. |
| [`verify-buffer-reuse`](../skills/verify-buffer-reuse/SKILL.md) | Verifying reused frames and buffers: `sync.Pool`, shared slices, row stride and stale pixels. |
| [`verify-thumbnail-cache`](../skills/verify-thumbnail-cache/SKILL.md) | Verifying the cache of rendered previews: its key, and the old picture after an edit. |
| [`port-parallel-exports`](../skills/port-parallel-exports/SKILL.md) | Porting batch exports: result order, limits, repeatable output, temporary files and cancelled runs. |
| [`port-track-selection`](../skills/port-track-selection/SKILL.md) | Porting the choice of audio and subtitle tracks: language tags, flags and fallbacks. |
