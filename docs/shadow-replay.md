# Replay one dependency call without making it twice

If you call a model or external API twice with the same prompt, it can give two different answers. A difference at the end tells you very little. Record the original call once. Make the port produce the request before it can read that call's reply.

## Overview

`go-anything app shadow-replay` consumes newline-terminated JSONL traces (from `--inputs <file>` or stdin), launches a fresh isolated adapter process per case, verifies every intermediate checkpoint and dependency request produced by the candidate before feeding back the recorded reply, and stops at the first divergence without printing recorded payloads.

```sh
go-anything app shadow-replay --inputs demo.jsonl --expected 2 --build 'python3 -I adapter.py'
```

## Sample a service

1. Choose a small, approved set of requests. Start with synthetic inputs. Only capture data you can safely replay, including responses and intermediate values. Filter before recording. Skip cases where removing sensitive data would change the behavior under test.
2. Create one `appshadow.NewTraceCapture(input)` per selected request. Call `Check` after meaningful steps. Wrap the original dependency in `Call` or call `RecordReply` after receiving the original result. Include status and errors in your encoding. Record any clock, random or external values that affect the result.
3. Return the original response to the caller regardless of the comparison. Use `Submit` with a bounded channel: queue insertion never blocks the caller. Count dropped samples, validation errors and writer failures separately.
4. Have a separate worker drain the queue into a single writer. Pipe complete lines to `app shadow-replay` on stdin or save them in a restricted, short-lived file. Pass the independently counted number of intended cases with `--expected` to catch a missing tail.
5. Replace dependency calls in the port with adapter messages. Stub all writes. Run a trusted adapter in a disposable environment without credentials or access to the capture files. The default sandbox restricts network access on supported systems (macOS `sandbox-exec` and Linux `bwrap`). Use `--externally-isolated` only inside your own equivalent isolation, including on Windows.

This is opt-in instrumentation. The CLI does not intercept outbound calls or route customer traffic. Use [app shadow](whole-apps.md#shadow-live-traffic) for live HTTP comparisons of safe reads.

## Adapter protocol

Send UTF-8 JSON objects with unique keys, one per line, including a final newline. Flush after each frame. The limit is 1 MiB per line including the newline and 1,024 events per trace. Each trace needs at least one dependency call. Encode binary data consistently on both sides.

| Direction | First case |
| --- | --- |
| Runner to adapter | `{"input":" Hello "}` |
| Adapter to runner | `{"check":"normalize","value":"Hello"}` |
| Adapter to runner | `{"call":"model","request":"Hello"}` |
| Runner to adapter | `{"reply":"  Good morning!"}` |
| Adapter to runner | `{"output":"Good morning!"}` |

Each case starts a fresh process. The adapter must exit successfully with no extra stdout. The runner stops at the first mismatch or per-case timeout (`--timeout` in seconds, 1..3600, default 10). Case and event numbers start at one. Step zero denotes a process failure. Byte offsets start at zero. Reports omit recorded values.

## Check a client port

```sh
go-anything app client-check retry > plan.json
# Run each client against the plan using a fake dependency and clock.
go-anything app client-check retry --original original.json --candidate candidate.json
```

The first command emits inputs only. Write a separate JSON array for each implementation, preserving each row's `case` and `input` and adding `observed`. Keep each file within 1 MiB. Both sides must satisfy the policy, even if they agree with each other.

| Suite | What to put in `observed` |
| --- | --- |
| `sse` | Feed the two byte slices at each split and finish the stream. Record `events` as ordered pairs of event type and data. Include empty events and discard unfinished events. |
| `retry` | Record final `status` and `attempts_ms` on a virtual clock. Honor `Retry-After`, exponential backoff without jitter, the attempt cap and deadline. |
| `cancel` | Record `attempts`, `stop_ms`, `reason` (`cancel` or `timeout`), `live_tasks` and `commits`. Cancellation wins ties. Advance past the late response to detect stray writes. |
| `schema` | Record the exact `forwarded` document, including unknown keys and nulls. Return `{"error":"invalid_id"}` for missing or non-string IDs. |
| `credentials` | Record synthetic `markers` per hop, `next_client` and `logged_markers`. Strip credentials across origins, reject HTTPS downgrade and keep logs clean. Never use real tokens. |
| `memory` | Measure consumed `bytes`, maximum live buffer `peak_bytes` and retained chunk count `outstanding`. Consume 4 KiB chunks within 256 KiB and release them all. |
| `transport` | Record `status`, `id` from `X-ID` and `body`, or `{"error":"incomplete"}` for truncation. |

Run `go-anything app client-check transport --local` to exercise the built-in HTTP client against three local loopback responses on the current OS. Collect Linux, macOS and Windows separately for each implementation and concatenate their arrays in case order, 1 through 9.
