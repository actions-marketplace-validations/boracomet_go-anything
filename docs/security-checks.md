# Security Parity Checks (`go-anything security`)

`go-anything security` runs defensive, local, offline parity checks comparing two builds of your own application — the **original** and the **Go port** — on loopback and reports where the port is weaker.

> **WARNING:** Security checks send mutating HTTP requests that change application state (creating, updating, and deleting records, logging out sessions, triggering rate limits). Run them **only** against local loopback builds backed by a disposable test database, never production.

## Safety Guarantees

1. **Loopback hosts only.** `--original` and `--port` only accept `localhost`, `127.0.0.0/8`, or `[::1]`. Non-loopback hosts, embedded URL credentials, DNS answers resolving off loopback, and HTTP redirects (`3xx Location`) pointing off loopback are refused immediately.
2. **No secrets in plans.** Named identities load secret headers (`Authorization`, `Cookie`, API keys) from environment variables via `headers_env`.
3. **Zero-secret reports.** Text and JSON reports never store response bodies, cookie values, or secret tokens — only HTTP status codes, header/field names, counts, byte lengths, SHA-256 hashes, cookie attribute flags, and log line numbers.
4. **Bounded traffic.** Rate-limit probes are strictly capped (`max_requests`, hard limit 200).

## Commands

```sh
# List all 11 defensive parity checks
go-anything security list [--json]

# Generate editable TOML plan(s) for one check or all 11
go-anything security init <check|all> [--out dir] [--json]

# Run a TOML plan against loopback original and port builds
go-anything security run <plan.toml> \
  --original http://127.0.0.1:8080 \
  --port     http://127.0.0.1:8081 \
  [--strict] [--json]

# Run built-in synthetic original / broken port / fixed port servers
go-anything security demo [check] [--json]
```

The MCP server exposes the same capability as the `security` tool with `action`: `"list"`, `"demo"`, or `"run"`.

## Verdict Semantics

| Status | Meaning | Exit Code |
| --- | --- | --- |
| `pass` | Port matches or preserves the original's security behavior. | `0` |
| `regression` | Port is weaker than the original (prints both sides + concrete Go fix). | `1` |
| `stricter` | Port is stricter than the original. Informational unless `--strict` is set. | `0` (`1` with `--strict`) |
| `shared` | Both original and port share the same weakness. Surfaced with a Go fix. | `0` |
| `not_checked` | Missing prerequisite (unreachable server, unset env var, missing file/dir). Never a pass. | `0` (`passed: false`) |

## The 11 Checks

| Check ID | What It Compares |
| --- | --- |
| `access_control` | Role matrix (`owner`, `teammate`, `outsider`, `anonymous`) with before/after state probes to catch both missing checks and "denied but still written" bugs. |
| `session_lifecycle` | Protected probe before and after logout/expiry to ensure revoked sessions cannot read or mutate state. |
| `cookie_attributes` | `Set-Cookie` flags (`HttpOnly`, `Secure`, `SameSite`, `Path`, `Domain`) without recording cookie values. |
| `cors` | Untrusted origin reflection, credentials with untrusted/wildcard origins, `Origin: null`, and `OPTIONS` preflight headers. |
| `cache_isolation` | `Cache-Control` (`no-store`/`private`), `Vary` (`Authorization`/`Cookie`), and distinct per-identity response hashes. |
| `data_deletion` | Pre-delete and post-delete probes confirming deleted records return `404`/`410` instead of remaining readable. |
| `replay_protection` | Repeated `Idempotency-Key` requests (no duplicate state mutation) and replayed webhook nonces (rejected). |
| `rate_limits` | Bounded burst request index of first `429 Too Many Requests` and presence of a valid `Retry-After` header. |
| `log_redaction` | Sends canary secrets in requests and scans local log files for leaks (reports only canary hash, match count, and `file:line`). |
| `audit_trail` | Before/after audit entry count and required field names (`actor`, `action`, `target`, `timestamp`) via HTTP probe or local log file. |
| `release_integrity` | Local release directory against `SHA256SUMS`: checksum mismatches, missing files, unexpected files, and unsafe permissions (world-writable, setuid/setgid). |

## Plan Format (TOML)

Plans combine:
- **`[identities.<name>]`**: `headers` for non-secret headers and `headers_env` mapping header names to environment variable names.
- **Steps**: `method`, `path`, `identity`, `headers`, `headers_env`, `body`, and `captures` (extracting dynamic IDs or tokens per target from JSON dot-paths, headers, or `Set-Cookie` into `{{name}}` placeholders kept in memory only).
- **State probes**: read-only probes executed before and after a step, hashed into `ProbeSnapshot` (`status`, `body_len`, `body_hash`, `fields`, `field_hashes`) so silent mutations under `403` are caught without storing raw bodies.
- **`{{run_nonce}}`**: automatic per-run random hex token for fresh resource names, idempotency keys, and webhook nonces.

## Worked Example: Catching "Denied But Still Written" in `access_control`

### 1. Generate a plan template

```sh
go-anything security init access_control --out ./sec-plans
```

Edit `./sec-plans/access_control.toml` to match your endpoints:

```toml
version = 1
timeout_secs = 10
note = "Run against local test database only"

[identities.owner.headers_env]
Authorization = "SEC_OWNER_AUTH"

[identities.teammate.headers_env]
Authorization = "SEC_TEAMMATE_AUTH"

[identities.outsider.headers_env]
Authorization = "SEC_OUTSIDER_AUTH"

[access_control]
enabled = true

[[access_control.setup]]
name = "create_item"
method = "POST"
path = "/items"
identity = "owner"
body = '{"title":"seed-{{run_nonce}}"}'
[[access_control.setup.captures]]
name = "item_id"
json = "id"

[access_control.state_probe]
name = "read_item"
method = "GET"
path = "/items/{{item_id}}"
identity = "owner"
json_fields = ["title"]

[[access_control.cases]]
name = "outsider_update"
role = "outsider"
expect_denied = true
[access_control.cases.step]
method = "PATCH"
path = "/items/{{item_id}}"
identity = "outsider"
body = '{"title":"outsider-edit"}'
```

### 2. Export test credentials and run against loopback builds

```sh
export SEC_OWNER_AUTH="Bearer test-owner-token"
export SEC_TEAMMATE_AUTH="Bearer test-teammate-token"
export SEC_OUTSIDER_AUTH="Bearer test-outsider-token"

go-anything security run ./sec-plans/access_control.toml \
  --original http://127.0.0.1:8080 \
  --port     http://127.0.0.1:8081
```

### 3. Read the regression output

If the Go port accidentally updates the record before returning `403 Forbidden`:

```text
[REGRESSION] access_control (Access control): outsider_update (outsider): port returned 403 (denied) but state probe changed (denied but still written)
  - [REGRESSION] outsider_update: outsider_update (outsider): port returned 403 (denied) but state probe changed (denied but still written)
    original: status=403 len=10 state_changed=false probe_hash=8f2a1c90e1ab->8f2a1c90e1ab
    port:     status=403 len=10 state_changed=true probe_hash=8f2a1c90e1ab->3c91d4a7b210
  Go fix:
    Enforce authentication and resource ownership before mutating state, and return early on denial:
      if user == nil {
          http.Error(w, "unauthorized", http.StatusUnauthorized)
          return
      }
      if item.OwnerID != user.ID {
          http.Error(w, "forbidden", http.StatusForbidden)
          return
      }
      // Only write to the store after authorization succeeds.
```

The command exits with status `1`. It also does when a check could not run (`NOT_CHECKED`).

### 4. Apply the Go fix and re-run

Move the ownership check ahead of the store write in your Go handler, restart the port on `127.0.0.1:8081`, and re-run:

```sh
go-anything security run ./sec-plans/access_control.toml \
  --original http://127.0.0.1:8080 \
  --port     http://127.0.0.1:8081
```

Result: `[PASS] access_control (Access control): all 1 case(s) match original security behavior` (exit `0`).

### 5. Verify built-in synthetic checks anytime

```sh
go-anything security demo
```

This runs all 11 checks against built-in loopback synthetic original, broken port, and fixed port servers, proving every check catches its planted weakness and passes once fixed.
