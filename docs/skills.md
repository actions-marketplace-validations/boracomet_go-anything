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
