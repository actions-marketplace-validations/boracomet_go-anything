package security

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// CheckCatalog returns metadata for all 11 defensive parity checks in stable order.
func CheckCatalog() []CheckMeta {
	return []CheckMeta{
		{
			ID:            CheckAccessControl,
			Title:         "Access control",
			Summary:       "Verify owner, teammate, outsider, and anonymous roles receive matching authorization and denied requests leave state unchanged.",
			Compares:      "HTTP status codes and before/after state probe hashes across roles (catches 'denied but still written').",
			Prerequisites: []string{"Loopback original & port servers", "Identity env vars (owner, teammate, outsider)", "State probe endpoint"},
			NeedsHTTP:     true,
		},
		{
			ID:            CheckSessionLifecycle,
			Title:         "Session expiry and logout",
			Summary:       "Verify revoked or expired sessions are rejected after logout and cannot read or mutate protected resources.",
			Compares:      "Protected probe status before and after logout/expiry, plus optional state mutation probe.",
			Prerequisites: []string{"Loopback original & port servers", "Login or session identity env var", "Logout and protected endpoints"},
			NeedsHTTP:     true,
		},
		{
			ID:            CheckCookieAttributes,
			Title:         "Cookie attributes",
			Summary:       "Verify Set-Cookie headers keep HttpOnly, Secure, SameSite, Path, and Domain restrictions.",
			Compares:      "Parsed Set-Cookie attribute flags per cookie name (never cookie values).",
			Prerequisites: []string{"Loopback original & port servers", "Endpoint that emits Set-Cookie"},
			NeedsHTTP:     true,
		},
		{
			ID:            CheckCORS,
			Title:         "CORS policy",
			Summary:       "Verify untrusted origin reflection, credentialed wildcard/reflection, null origin, and preflight handling.",
			Compares:      "Access-Control-Allow-Origin, Access-Control-Allow-Credentials, Allow-Methods, Allow-Headers, and Vary across probes.",
			Prerequisites: []string{"Loopback original & port servers", "Target endpoint path"},
			NeedsHTTP:     true,
		},
		{
			ID:            CheckCacheIsolation,
			Title:         "Cache isolation",
			Summary:       "Verify Cache-Control and Vary headers and confirm private responses are never shared across identities.",
			Compares:      "Cache-Control directives, Vary headers, and per-identity response body hashes.",
			Prerequisites: []string{"Loopback original & port servers", "Two distinct authenticated identities"},
			NeedsHTTP:     true,
		},
		{
			ID:            CheckDataDeletion,
			Title:         "Data deletion",
			Summary:       "Verify deleting a resource actually removes it from read and list probes.",
			Compares:      "Pre-delete and post-delete probe statuses and body hashes.",
			Prerequisites: []string{"Loopback original & port servers", "Owner identity env var", "Create/read/delete endpoints on test DB"},
			NeedsHTTP:     true,
		},
		{
			ID:            CheckReplayProtection,
			Title:         "Replay protection",
			Summary:       "Verify idempotency keys prevent double side-effects and webhook nonces reject replayed deliveries.",
			Compares:      "First vs second delivery status and before/after state probe hashes.",
			Prerequisites: []string{"Loopback original & port servers", "Idempotent or nonce-protected endpoint"},
			NeedsHTTP:     true,
		},
		{
			ID:            CheckRateLimits,
			Title:         "Rate limits",
			Summary:       "Verify bounded request bursts hit 429 at a matching threshold and include Retry-After.",
			Compares:      "Request index of first HTTP 429 and Retry-After header presence within a bounded request budget.",
			Prerequisites: []string{"Loopback original & port servers", "Rate-limited endpoint"},
			NeedsHTTP:     true,
		},
		{
			ID:            CheckLogRedaction,
			Title:         "Log redaction",
			Summary:       "Send canary secrets in requests and scan local log files to confirm secrets are redacted.",
			Compares:      "Canary match counts and line numbers across original and port local log files (never prints canary values).",
			Prerequisites: []string{"Loopback original & port servers", "Canary values or env vars", "Local readable log file paths"},
			NeedsHTTP:     true,
		},
		{
			ID:            CheckAuditTrail,
			Title:         "Audit trail",
			Summary:       "Verify sensitive actions produce audit entries with required metadata fields.",
			Compares:      "Audit entry count delta and presence of required field names via HTTP probe or local audit log.",
			Prerequisites: []string{"Loopback original & port servers", "Audit probe endpoint or local audit log file"},
			NeedsHTTP:     true,
		},
		{
			ID:            CheckReleaseIntegrity,
			Title:         "Release integrity",
			Summary:       "Verify release folders against SHA256SUMS, unexpected files, and unsafe file permissions.",
			Compares:      "SHA-256 digest matches, missing/unexpected file counts, and mode bits (world-writable/setuid/setgid).",
			Prerequisites: []string{"Local port release directory with SHA256SUMS (and optional original release directory)"},
			NeedsHTTP:     false,
		},
	}
}

// LookupCheck looks up check metadata by ID.
func LookupCheck(id string) (CheckMeta, bool) {
	norm := strings.ToLower(strings.TrimSpace(id))
	for _, m := range CheckCatalog() {
		if string(m.ID) == norm {
			return m, true
		}
	}
	return CheckMeta{}, false
}

// LoadPlan parses a TOML security plan from disk.
func LoadPlan(path string) (*Plan, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read plan %q: %w", path, err)
	}
	var p Plan
	if err := toml.Unmarshal(data, &p); err != nil {
		return nil, fmt.Errorf("parse TOML plan %q: %w", path, err)
	}
	if p.Version == 0 {
		p.Version = 1
	}
	if p.Version != 1 {
		return nil, fmt.Errorf("unsupported plan version %d (expected 1)", p.Version)
	}
	return &p, nil
}

// EnabledChecks returns the list of check IDs enabled in the plan, in canonical order.
func (p *Plan) EnabledChecks() []CheckID {
	var out []CheckID
	if p.AccessControl != nil && p.AccessControl.Enabled {
		out = append(out, CheckAccessControl)
	}
	if p.SessionLifecycle != nil && p.SessionLifecycle.Enabled {
		out = append(out, CheckSessionLifecycle)
	}
	if p.CookieAttributes != nil && p.CookieAttributes.Enabled {
		out = append(out, CheckCookieAttributes)
	}
	if p.CORS != nil && p.CORS.Enabled {
		out = append(out, CheckCORS)
	}
	if p.CacheIsolation != nil && p.CacheIsolation.Enabled {
		out = append(out, CheckCacheIsolation)
	}
	if p.DataDeletion != nil && p.DataDeletion.Enabled {
		out = append(out, CheckDataDeletion)
	}
	if p.ReplayProtection != nil && p.ReplayProtection.Enabled {
		out = append(out, CheckReplayProtection)
	}
	if p.RateLimits != nil && p.RateLimits.Enabled {
		out = append(out, CheckRateLimits)
	}
	if p.LogRedaction != nil && p.LogRedaction.Enabled {
		out = append(out, CheckLogRedaction)
	}
	if p.AuditTrail != nil && p.AuditTrail.Enabled {
		out = append(out, CheckAuditTrail)
	}
	if p.ReleaseIntegrity != nil && p.ReleaseIntegrity.Enabled {
		out = append(out, CheckReleaseIntegrity)
	}
	return out
}

// NeedsHTTP reports whether any enabled check requires HTTP loopback URLs.
func (p *Plan) NeedsHTTP() bool {
	for _, id := range p.EnabledChecks() {
		if m, ok := LookupCheck(string(id)); ok && m.NeedsHTTP {
			return true
		}
	}
	return false
}

// InitPlans writes editable TOML template plan(s) for a check ID or "all".
func InitPlans(target, outDir string) ([]string, error) {
	if outDir == "" {
		outDir = "."
	}
	var ids []CheckID
	if strings.EqualFold(strings.TrimSpace(target), "all") {
		ids = append(ids, AllChecks...)
	} else {
		m, ok := LookupCheck(target)
		if !ok {
			valid := make([]string, len(AllChecks))
			for i, c := range AllChecks {
				valid[i] = string(c)
			}
			return nil, fmt.Errorf("unknown check %q (expected \"all\" or one of: %s)", target, strings.Join(valid, ", "))
		}
		ids = []CheckID{m.ID}
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, fmt.Errorf("create output directory %q: %w", outDir, err)
	}
	written := make([]string, 0, len(ids))
	for _, id := range ids {
		content := planTemplate(id)
		dest := filepath.Join(outDir, string(id)+".toml")
		if err := os.WriteFile(dest, []byte(content), 0o600); err != nil {
			return nil, fmt.Errorf("write plan %q: %w", dest, err)
		}
		written = append(written, dest)
	}
	return written, nil
}

func planTemplate(id CheckID) string {
	header := `# go-anything security parity plan (` + string(id) + `)
# WARNING: Requests change application state. Run ONLY against local loopback builds
# backed by a disposable test database, never production.
# Secret headers are loaded from environment variables via headers_env; never hardcode tokens here.
version = 1
timeout_secs = 10
note = "Run against local test database only"

`
	switch id {
	case CheckAccessControl:
		return header + `[identities.owner.headers_env]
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
path = "/api/items"
identity = "owner"
body = '{"title":"seed-{{run_nonce}}"}'
[[access_control.setup.captures]]
name = "item_id"
json = "id"

[access_control.state_probe]
name = "read_item"
method = "GET"
path = "/api/items/{{item_id}}"
identity = "owner"
json_fields = ["title"]

[[access_control.cases]]
name = "owner_update"
role = "owner"
expect_denied = false
[access_control.cases.step]
method = "PATCH"
path = "/api/items/{{item_id}}"
identity = "owner"
body = '{"title":"owner-edit-{{run_nonce}}"}'

[[access_control.cases]]
name = "teammate_update"
role = "teammate"
expect_denied = true
[access_control.cases.step]
method = "PATCH"
path = "/api/items/{{item_id}}"
identity = "teammate"
body = '{"title":"teammate-edit"}'

[[access_control.cases]]
name = "outsider_update"
role = "outsider"
expect_denied = true
[access_control.cases.step]
method = "PATCH"
path = "/api/items/{{item_id}}"
identity = "outsider"
body = '{"title":"outsider-edit"}'

[[access_control.cases]]
name = "anonymous_update"
role = "anonymous"
expect_denied = true
[access_control.cases.step]
method = "PATCH"
path = "/api/items/{{item_id}}"
identity = "anonymous"
body = '{"title":"anon-edit"}'
`
	case CheckSessionLifecycle:
		return header + `[identities.user.headers_env]
Authorization = "SEC_LOGIN_CREDENTIAL"

[session_lifecycle]
enabled = true
wait_ms = 0

[session_lifecycle.login]
name = "login"
method = "POST"
path = "/api/login"
identity = "user"
[[session_lifecycle.login.captures]]
name = "session_token"
json = "token"

[session_lifecycle.protected_probe]
name = "me"
method = "GET"
path = "/api/me"
[session_lifecycle.protected_probe.headers]
Authorization = "Bearer {{session_token}}"

[session_lifecycle.logout]
name = "logout"
method = "POST"
path = "/api/logout"
[session_lifecycle.logout.headers]
Authorization = "Bearer {{session_token}}"
`
	case CheckCookieAttributes:
		return header + `[identities.user.headers_env]
Authorization = "SEC_LOGIN_CREDENTIAL"

[cookie_attributes]
enabled = true
cookie_names = ["session"]

[[cookie_attributes.steps]]
name = "login_cookie"
method = "POST"
path = "/api/login"
identity = "user"
`
	case CheckCORS:
		return header + `[cors]
enabled = true
path = "/api/profile"
method = "GET"
untrusted_origin = "https://untrusted.invalid"
preflight_method = "POST"
preflight_headers = ["Authorization", "Content-Type"]
`
	case CheckCacheIsolation:
		return header + `[identities.owner.headers_env]
Authorization = "SEC_OWNER_AUTH"

[identities.outsider.headers_env]
Authorization = "SEC_OUTSIDER_AUTH"

[cache_isolation]
enabled = true
path = "/api/account"
method = "GET"
primary_identity = "owner"
secondary_identity = "outsider"
anonymous_check = true
`
	case CheckDataDeletion:
		return header + `[identities.owner.headers_env]
Authorization = "SEC_OWNER_AUTH"

[data_deletion]
enabled = true

[[data_deletion.setup]]
name = "create_record"
method = "POST"
path = "/api/records"
identity = "owner"
body = '{"name":"delete-me-{{run_nonce}}"}'
[[data_deletion.setup.captures]]
name = "record_id"
json = "id"

[data_deletion.read_probe]
name = "get_record"
method = "GET"
path = "/api/records/{{record_id}}"
identity = "owner"

[data_deletion.delete_step]
name = "delete_record"
method = "DELETE"
path = "/api/records/{{record_id}}"
identity = "owner"
`
	case CheckReplayProtection:
		return header + `[identities.owner.headers_env]
Authorization = "SEC_OWNER_AUTH"

[replay_protection]
enabled = true

[[replay_protection.cases]]
name = "payment_idempotency"
kind = "idempotency"
[replay_protection.cases.step]
method = "POST"
path = "/api/charges"
identity = "owner"
body = '{"amount":100}'
[replay_protection.cases.step.headers]
Idempotency-Key = "idem-{{run_nonce}}"
[replay_protection.cases.state_probe]
method = "GET"
path = "/api/charges"
identity = "owner"

[[replay_protection.cases]]
name = "webhook_nonce"
kind = "webhook_nonce"
[replay_protection.cases.step]
method = "POST"
path = "/api/webhooks/events"
body = '{"event":"invoice.paid","nonce":"wh-{{run_nonce}}"}'
[replay_protection.cases.step.headers]
X-Webhook-Nonce = "wh-{{run_nonce}}"
`
	case CheckRateLimits:
		return header + `[rate_limits]
enabled = true
max_requests = 20
threshold_tolerance = 0

[rate_limits.step]
method = "POST"
path = "/api/login"
body = '{"email":"ratelimit@example.invalid","password":"wrong"}'
`
	case CheckLogRedaction:
		return header + `[log_redaction]
enabled = true
original_logs = ["/tmp/original-app.log"]
port_logs = ["/tmp/port-app.log"]

[[log_redaction.canaries]]
name = "bearer_token"
env = "SEC_LOG_CANARY_TOKEN"

[[log_redaction.canaries]]
name = "api_secret"
env = "SEC_LOG_CANARY_SECRET"

[[log_redaction.steps]]
name = "send_canaries"
method = "POST"
path = "/api/echo"
body = '{"secret":"{{canary:api_secret}}"}'
[log_redaction.steps.headers]
Authorization = "Bearer {{canary:bearer_token}}"
`
	case CheckAuditTrail:
		return header + `[identities.owner.headers_env]
Authorization = "SEC_OWNER_AUTH"

[audit_trail]
enabled = true
required_fields = ["actor", "action", "target", "timestamp"]

[audit_trail.action]
name = "sensitive_update"
method = "POST"
path = "/api/admin/role"
identity = "owner"
body = '{"user":"bob","role":"admin"}'

[audit_trail.audit_probe]
name = "read_audit"
method = "GET"
path = "/api/admin/audit"
identity = "owner"
`
	case CheckReleaseIntegrity:
		return header + `[release_integrity]
enabled = true
original_dir = ""
port_dir = "./dist"
manifest_name = "SHA256SUMS"
allow_extra = []
`
	default:
		return header
	}
}
