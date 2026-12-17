// Package security runs defensive, local parity checks comparing an original
// application build against its Go port on loopback to find where the port is
// weaker. Reports never retain raw HTTP bodies, cookies, or secret tokens.
package security

import "time"

// Schema identifies the JSON report schema version.
const (
	ReportSchema = "go-anything/security@1"
	ListSchema   = "go-anything/security-list@1"
	DemoSchema   = "go-anything/security-demo@1"
	InitSchema   = "go-anything/security-init@1"
)

// StateWarning reminds callers that security checks mutate server state.
const StateWarning = "WARNING: Security checks send mutating requests that change application state. Run only against local loopback builds using a disposable test database, never production."

// CheckID identifies one of the 11 defensive parity checks.
type CheckID string

const (
	CheckAccessControl    CheckID = "access_control"
	CheckSessionLifecycle CheckID = "session_lifecycle"
	CheckCookieAttributes CheckID = "cookie_attributes"
	CheckCORS             CheckID = "cors"
	CheckCacheIsolation   CheckID = "cache_isolation"
	CheckDataDeletion     CheckID = "data_deletion"
	CheckReplayProtection CheckID = "replay_protection"
	CheckRateLimits       CheckID = "rate_limits"
	CheckLogRedaction     CheckID = "log_redaction"
	CheckAuditTrail       CheckID = "audit_trail"
	CheckReleaseIntegrity CheckID = "release_integrity"
)

// AllChecks lists every check in deterministic display and execution order.
var AllChecks = []CheckID{
	CheckAccessControl,
	CheckSessionLifecycle,
	CheckCookieAttributes,
	CheckCORS,
	CheckCacheIsolation,
	CheckDataDeletion,
	CheckReplayProtection,
	CheckRateLimits,
	CheckLogRedaction,
	CheckAuditTrail,
	CheckReleaseIntegrity,
}

// Status is the outcome of a single check or sub-finding.
type Status string

const (
	StatusPass       Status = "pass"
	StatusRegression Status = "regression"
	StatusStricter   Status = "stricter"
	StatusShared     Status = "shared"
	StatusNotChecked Status = "not_checked"
)

// CheckMeta describes a check for `security list` and documentation.
type CheckMeta struct {
	ID            CheckID  `json:"id"`
	Title         string   `json:"title"`
	Summary       string   `json:"summary"`
	Compares      string   `json:"compares"`
	Prerequisites []string `json:"prerequisites"`
	NeedsHTTP     bool     `json:"needs_http"`
}

// Plan is the editable TOML plan executed by `security run`.
type Plan struct {
	Version     int                 `toml:"version" json:"version"`
	Note        string              `toml:"note,omitempty" json:"note,omitempty"`
	TimeoutSecs int                 `toml:"timeout_secs,omitempty" json:"timeout_secs,omitempty"`
	Identities  map[string]Identity `toml:"identities,omitempty" json:"identities,omitempty"`

	AccessControl    *AccessControlConfig    `toml:"access_control,omitempty"`
	SessionLifecycle *SessionLifecycleConfig `toml:"session_lifecycle,omitempty"`
	CookieAttributes *CookieAttributesConfig `toml:"cookie_attributes,omitempty"`
	CORS             *CORSConfig             `toml:"cors,omitempty"`
	CacheIsolation   *CacheIsolationConfig   `toml:"cache_isolation,omitempty"`
	DataDeletion     *DataDeletionConfig     `toml:"data_deletion,omitempty"`
	ReplayProtection *ReplayProtectionConfig `toml:"replay_protection,omitempty"`
	RateLimits       *RateLimitsConfig       `toml:"rate_limits,omitempty"`
	LogRedaction     *LogRedactionConfig     `toml:"log_redaction,omitempty"`
	AuditTrail       *AuditTrailConfig       `toml:"audit_trail,omitempty"`
	ReleaseIntegrity *ReleaseIntegrityConfig `toml:"release_integrity,omitempty"`
}

// Identity describes a named caller whose secret headers come from environment variables.
type Identity struct {
	Headers    map[string]string `toml:"headers,omitempty"`
	HeadersEnv map[string]string `toml:"headers_env,omitempty"`
}

// Capture extracts a dynamic value from a response for subsequent steps on the same target.
// Captured values are kept in memory only and never serialized into reports.
type Capture struct {
	Name   string `toml:"name"`
	JSON   string `toml:"json,omitempty"`
	Header string `toml:"header,omitempty"`
	Cookie string `toml:"cookie,omitempty"`
}

// Step is one HTTP request in a check workflow.
type Step struct {
	Name        string            `toml:"name,omitempty"`
	Method      string            `toml:"method"`
	Path        string            `toml:"path"`
	Identity    string            `toml:"identity,omitempty"`
	Headers     map[string]string `toml:"headers,omitempty"`
	HeadersEnv  map[string]string `toml:"headers_env,omitempty"`
	Body        string            `toml:"body,omitempty"`
	ContentType string            `toml:"content_type,omitempty"`
	Captures    []Capture         `toml:"captures,omitempty"`
}

// Probe reads server state before and after a step to detect silent mutations.
type Probe struct {
	Name       string            `toml:"name,omitempty"`
	Method     string            `toml:"method,omitempty"`
	Path       string            `toml:"path"`
	Identity   string            `toml:"identity,omitempty"`
	Headers    map[string]string `toml:"headers,omitempty"`
	HeadersEnv map[string]string `toml:"headers_env,omitempty"`
	JSONFields []string          `toml:"json_fields,omitempty"`
}

// AccessCase tests one role against an action while verifying state stays unchanged on denial.
type AccessCase struct {
	Name         string `toml:"name"`
	Role         string `toml:"role"` // owner, teammate, outsider, anonymous, or custom identity name
	Step         Step   `toml:"step"`
	StateProbe   *Probe `toml:"state_probe,omitempty"`
	ExpectDenied bool   `toml:"expect_denied,omitempty"`
}

// AccessControlConfig configures the access_control check.
type AccessControlConfig struct {
	Enabled    bool         `toml:"enabled"`
	Setup      []Step       `toml:"setup,omitempty"`
	StateProbe *Probe       `toml:"state_probe,omitempty"`
	Cases      []AccessCase `toml:"cases"`
}

// SessionLifecycleConfig configures the session_lifecycle check.
type SessionLifecycleConfig struct {
	Enabled        bool   `toml:"enabled"`
	Login          *Step  `toml:"login,omitempty"`
	ProtectedProbe Probe  `toml:"protected_probe"`
	Logout         Step   `toml:"logout"`
	PostAction     *Step  `toml:"post_action,omitempty"`
	StateProbe     *Probe `toml:"state_probe,omitempty"`
	WaitMillis     int    `toml:"wait_ms,omitempty"`
}

// CookieAttributesConfig configures the cookie_attributes check.
type CookieAttributesConfig struct {
	Enabled     bool     `toml:"enabled"`
	Steps       []Step   `toml:"steps"`
	CookieNames []string `toml:"cookie_names,omitempty"`
}

// CORSConfig configures the cors check.
type CORSConfig struct {
	Enabled          bool     `toml:"enabled"`
	Path             string   `toml:"path"`
	Method           string   `toml:"method,omitempty"`
	Identity         string   `toml:"identity,omitempty"`
	UntrustedOrigin  string   `toml:"untrusted_origin,omitempty"`
	TrustedOrigin    string   `toml:"trusted_origin,omitempty"`
	PreflightMethod  string   `toml:"preflight_method,omitempty"`
	PreflightHeaders []string `toml:"preflight_headers,omitempty"`
}

// CacheIsolationConfig configures the cache_isolation check.
type CacheIsolationConfig struct {
	Enabled           bool   `toml:"enabled"`
	Path              string `toml:"path"`
	Method            string `toml:"method,omitempty"`
	PrimaryIdentity   string `toml:"primary_identity"`
	SecondaryIdentity string `toml:"secondary_identity"`
	AnonymousCheck    bool   `toml:"anonymous_check,omitempty"`
}

// DataDeletionConfig configures the data_deletion check.
type DataDeletionConfig struct {
	Enabled     bool    `toml:"enabled"`
	Setup       []Step  `toml:"setup,omitempty"`
	ReadProbe   Probe   `toml:"read_probe"`
	DeleteStep  Step    `toml:"delete_step"`
	ExtraProbes []Probe `toml:"extra_probes,omitempty"`
}

// ReplayCase tests idempotency key or webhook nonce replay handling.
type ReplayCase struct {
	Name       string `toml:"name"`
	Kind       string `toml:"kind"` // "idempotency" or "webhook_nonce"
	Step       Step   `toml:"step"`
	StateProbe *Probe `toml:"state_probe,omitempty"`
}

// ReplayProtectionConfig configures the replay_protection check.
type ReplayProtectionConfig struct {
	Enabled bool         `toml:"enabled"`
	Setup   []Step       `toml:"setup,omitempty"`
	Cases   []ReplayCase `toml:"cases"`
}

// RateLimitsConfig configures the rate_limits check.
type RateLimitsConfig struct {
	Enabled            bool `toml:"enabled"`
	Step               Step `toml:"step"`
	MaxRequests        int  `toml:"max_requests,omitempty"`
	ThresholdTolerance int  `toml:"threshold_tolerance,omitempty"`
}

// CanarySpec names a canary secret sent during log_redaction checks.
type CanarySpec struct {
	Name  string `toml:"name"`
	Env   string `toml:"env,omitempty"`
	Value string `toml:"value,omitempty"` // non-production synthetic canary for local tests
}

// LogRedactionConfig configures the log_redaction check.
type LogRedactionConfig struct {
	Enabled      bool         `toml:"enabled"`
	Steps        []Step       `toml:"steps"`
	Canaries     []CanarySpec `toml:"canaries"`
	OriginalLogs []string     `toml:"original_logs"`
	PortLogs     []string     `toml:"port_logs"`
}

// AuditTrailConfig configures the audit_trail check.
type AuditTrailConfig struct {
	Enabled         bool     `toml:"enabled"`
	Setup           []Step   `toml:"setup,omitempty"`
	Action          Step     `toml:"action"`
	AuditProbe      *Probe   `toml:"audit_probe,omitempty"`
	OriginalLogFile string   `toml:"original_log_file,omitempty"`
	PortLogFile     string   `toml:"port_log_file,omitempty"`
	RequiredFields  []string `toml:"required_fields,omitempty"`
}

// ReleaseIntegrityConfig configures the release_integrity check.
type ReleaseIntegrityConfig struct {
	Enabled      bool     `toml:"enabled"`
	OriginalDir  string   `toml:"original_dir,omitempty"`
	PortDir      string   `toml:"port_dir"`
	ManifestName string   `toml:"manifest_name,omitempty"`
	AllowExtra   []string `toml:"allow_extra,omitempty"`
}

// ProbeSnapshot is a redacted structural fingerprint of an HTTP response.
// It never contains response bodies, cookies, or header values.
type ProbeSnapshot struct {
	Status      int               `json:"status"`
	BodyLen     int               `json:"body_len"`
	BodyHash    string            `json:"body_hash"`
	Fields      []string          `json:"fields,omitempty"`
	FieldHashes map[string]string `json:"field_hashes,omitempty"`
	ItemCount   *int              `json:"item_count,omitempty"`
	ItemFields  []string          `json:"item_fields,omitempty"`
	HeaderNames []string          `json:"header_names,omitempty"`
}

// CookieAttrSummary describes a cookie's security attributes without its value.
type CookieAttrSummary struct {
	Name       string `json:"name"`
	HttpOnly   bool   `json:"http_only"`
	Secure     bool   `json:"secure"`
	SameSite   string `json:"same_site"`
	Path       string `json:"path,omitempty"`
	HasDomain  bool   `json:"has_domain"`
	DomainLen  int    `json:"domain_len,omitempty"`
	HasMaxAge  bool   `json:"has_max_age"`
	HasExpires bool   `json:"has_expires"`
}

// Finding records one specific comparison within a check.
type Finding struct {
	Check    CheckID `json:"check"`
	Case     string  `json:"case"`
	Status   Status  `json:"status"`
	Summary  string  `json:"summary"`
	Original string  `json:"original"`
	Port     string  `json:"port"`
	GoFix    string  `json:"go_fix,omitempty"`
}

// CheckResult is the aggregate outcome of one check.
type CheckResult struct {
	ID       CheckID   `json:"id"`
	Title    string    `json:"title"`
	Status   Status    `json:"status"`
	Summary  string    `json:"summary"`
	Original string    `json:"original,omitempty"`
	Port     string    `json:"port,omitempty"`
	GoFix    string    `json:"go_fix,omitempty"`
	Findings []Finding `json:"findings,omitempty"`
}

// Summary counts outcomes across all checks in a report.
type Summary struct {
	Total      int `json:"total"`
	Pass       int `json:"pass"`
	Regression int `json:"regression"`
	Stricter   int `json:"stricter"`
	Shared     int `json:"shared"`
	NotChecked int `json:"not_checked"`
}

// Report is the top-level output of `security run`.
type Report struct {
	Schema      string        `json:"schema"`
	Warning     string        `json:"warning"`
	Strict      bool          `json:"strict"`
	OriginalURL string        `json:"original_url,omitempty"`
	PortURL     string        `json:"port_url,omitempty"`
	Passed      bool          `json:"passed"`
	HasFailure  bool          `json:"has_failure"`
	Summary     Summary       `json:"summary"`
	Checks      []CheckResult `json:"checks"`
}

// RunOptions controls execution of RunPlan.
type RunOptions struct {
	OriginalURL string
	PortURL     string
	Strict      bool
	Timeout     time.Duration
	LookupEnv   func(string) (string, bool)
}

// ListReport is the JSON output of `security list`.
type ListReport struct {
	Schema  string      `json:"schema"`
	Warning string      `json:"warning"`
	Checks  []CheckMeta `json:"checks"`
}

// InitReport is the JSON output of `security init`.
type InitReport struct {
	Schema  string   `json:"schema"`
	Warning string   `json:"warning"`
	OutDir  string   `json:"out_dir"`
	Files   []string `json:"files"`
}

// DemoCheckReport captures broken vs fixed outcomes for one synthetic check.
type DemoCheckReport struct {
	ID            CheckID     `json:"id"`
	Title         string      `json:"title"`
	BrokenRefused bool        `json:"broken_refused"`
	FixedPassed   bool        `json:"fixed_passed"`
	BrokenResult  CheckResult `json:"broken_result"`
	FixedResult   CheckResult `json:"fixed_result"`
}

// DemoReport is the JSON output of `security demo`.
type DemoReport struct {
	Schema  string            `json:"schema"`
	Warning string            `json:"warning"`
	Passed  bool              `json:"passed"`
	Checks  []DemoCheckReport `json:"checks"`
}
