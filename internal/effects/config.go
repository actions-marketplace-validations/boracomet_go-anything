// Package effects records what leaves an app besides its output: the HTTP calls it makes, the
// mail it sends and the state it leaves in a database. `app record --effects http,smtp` starts
// local stand-ins (an HTTP sink and an SMTP sink on loopback ports), points the app at them
// through its environment, and stores what reached them with each case as `<case>.effects`;
// `--db-dump` adds the database's state after each case (or request). `app replay` compares
// that text like stdout, so a port that forgets the webhook, the email or the row fails.
//
// rust-anything: src/effects.rs (sinks, config) and src/mime.rs (the mail view).
package effects

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Ext is the extension of a case's effects file.
const Ext = "effects"

// Environment variables the sinks set besides the proxy and SMTP ones (rust-anything:
// RUST_ANYTHING_HTTP_SINK, RUST_ANYTHING_SMTP_SINK).
const (
	HTTPSinkEnv = "GO_ANYTHING_HTTP_SINK"
	SMTPSinkEnv = "GO_ANYTHING_SMTP_SINK"
)

// DumpFailure is the `--db-dump` failure line a case's effects text records, if it does: the
// dump did not run, so the text holds no database state to compare.
func DumpFailure(effects []byte) string {
	for _, l := range strings.Split(string(effects), "\n") {
		if strings.HasPrefix(l, "(db dump failed") {
			return strings.TrimSuffix(l, "\r")
		}
	}
	return ""
}

// HasDump is whether a case's effects text holds a `--db-dump`.
func HasDump(effects []byte) bool {
	for _, l := range strings.Split(string(effects), "\n") {
		if strings.TrimSuffix(l, "\r") == "db" {
			return true
		}
	}
	return false
}

// DumpFailureReason is the reason in a DumpFailure line, without its frame.
func DumpFailureReason(line string) string {
	return strings.TrimSuffix(strings.TrimPrefix(line, "(db dump failed: "), ")")
}

// ResponseRule is a canned answer of the HTTP sink (`--effect-response`).
type ResponseRule struct {
	// Method is an HTTP method token (case-sensitive), or `*` for any.
	Method string `json:"method"`
	// Path is the path pattern (leading `/`), `*` a wildcard.
	Path        string  `json:"path"`
	Status      int     `json:"status"`
	ContentType *string `json:"content_type,omitempty"`
	Body        string  `json:"body,omitempty"`
	BodyBase64  bool    `json:"body_base64,omitempty"`
}

func isHTTPToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		b := s[i]
		if !(b < 0x80 && (unicode.IsLetter(rune(b)) || unicode.IsDigit(rune(b))) || strings.IndexByte("!#$%&'*+-.^_`|~", b) >= 0) {
			return false
		}
	}
	return true
}

func cutSpace(s string) (string, string) {
	i := strings.IndexFunc(s, unicode.IsSpace)
	if i < 0 {
		return s, ""
	}
	return s[:i], strings.TrimLeftFunc(s[i:], unicode.IsSpace)
}

// ParseResponseRule reads `[METHOD ]/path=STATUS[ BODY|@FILE]`, loading `@FILE` relative to repo.
func ParseResponseRule(spec, repo string) (ResponseRule, error) {
	first, afterFirst := cutSpace(strings.TrimLeftFunc(spec, unicode.IsSpace))
	method, pathAndStatus, rest := "*", first, afterFirst
	if !strings.HasPrefix(first, "/") {
		method = first
		pathAndStatus, rest = cutSpace(afterFirst)
	}
	if method != "*" && !isHTTPToken(method) {
		return ResponseRule{}, fmt.Errorf("--effect-response `%s`: invalid HTTP method `%s`", spec, method)
	}
	i := strings.LastIndex(pathAndStatus, "=")
	if i < 0 {
		return ResponseRule{}, fmt.Errorf("--effect-response `%s`: give `METHOD /path=STATUS [BODY|@FILE]`", spec)
	}
	path, statusText := pathAndStatus[:i], pathAndStatus[i+1:]
	if !strings.HasPrefix(path, "/") {
		return ResponseRule{}, fmt.Errorf("--effect-response `%s`: path `%s` must start with `/`", spec, path)
	}
	status, err := strconv.ParseUint(statusText, 10, 16)
	if err != nil || status < 200 || status > 599 {
		return ResponseRule{}, fmt.Errorf("--effect-response `%s`: invalid HTTP status `%s` (expected 200-599)", spec, statusText)
	}
	rule := ResponseRule{Method: method, Path: path, Status: int(status)}
	switch {
	case rest == "":
	case strings.HasPrefix(rest, "@"):
		rel := strings.TrimSpace(rest[1:])
		if rel == "" {
			return ResponseRule{}, fmt.Errorf("--effect-response `%s`: missing file path after `@`", spec)
		}
		file := rel
		if !filepath.IsAbs(rel) {
			file = filepath.Join(repo, rel)
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return ResponseRule{}, fmt.Errorf("--effect-response `%s`: cannot read `%s`: %w", spec, file, err)
		}
		ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(file), "."))
		if isUTF8(data) {
			ct := inferContentType(ext, string(data))
			rule.Body, rule.ContentType = string(data), &ct
		} else {
			ct := "application/octet-stream"
			switch ext {
			case "json":
				ct = "application/json"
			case "xml":
				ct = "application/xml"
			case "html", "htm":
				ct = "text/html; charset=utf-8"
			}
			rule.Body, rule.BodyBase64, rule.ContentType = base64.StdEncoding.EncodeToString(data), true, &ct
		}
	default:
		ct := inferContentType("", rest)
		rule.Body, rule.ContentType = rest, &ct
	}
	return rule, nil
}

func inferContentType(ext, text string) string {
	switch ext {
	case "json":
		return "application/json"
	case "xml":
		return "application/xml"
	case "html", "htm":
		return "text/html; charset=utf-8"
	case "txt":
		return "text/plain; charset=utf-8"
	}
	t := strings.TrimLeftFunc(text, unicode.IsSpace)
	if strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[") {
		return "application/json"
	}
	return "text/plain; charset=utf-8"
}

// Config is what `--effects`, `--effect-env`, `--effect-response`, `--db-reset` and `--db-dump`
// asked for, saved with the cases as the `effects` key of go-anything.json.
type Config struct {
	HTTP bool `json:"http,omitempty"`
	SMTP bool `json:"smtp,omitempty"`
	// SMTPParts records mail as decoded headers and MIME parts; without it the raw DATA.
	SMTPParts bool `json:"smtp_parts,omitempty"`
	// Env points the app's own settings at a sink: VAR -> http-url, smtp-host, smtp-port, smtp-url.
	Env map[string]string `json:"env,omitempty"`
	// HTTPResponses are canned answers of the HTTP sink, tried in order; others get `200 {}`.
	HTTPResponses []ResponseRule `json:"http_responses,omitempty"`
	DBReset       *string        `json:"db_reset,omitempty"`
	DBDump        *string        `json:"db_dump,omitempty"`
	// Dumped are SQLite files a CLI's cases write, relative to the folder the case runs in: what
	// DBDump prints is compared instead of their bytes (`app record --dumped`).
	Dumped []string `json:"dumped,omitempty"`
	// NamedDumped: `--dumped` or `--no-dumped` was given (not saved), so Dumped replaces the
	// saved list, an empty one included.
	NamedDumped bool `json:"-"`
	// NamedKinds: `--effects` named the kinds (not saved). `--effect-env` turns a sink on too,
	// but that is inferred, not a request to replace the saved kinds.
	NamedKinds bool `json:"-"`
}

// EnvKinds are the KIND values of `--effect-env VAR=KIND`.
var EnvKinds = []string{"http-url", "smtp-host", "smtp-port", "smtp-url"}

// IsEmpty: nothing is recorded.
func (c *Config) IsEmpty() bool {
	return !c.HTTP && !c.SMTP && c.DBDump == nil && len(c.Dumped) == 0
}

// Serial: cases share a database, so they run one at a time.
func (c *Config) Serial() bool { return c != nil && (c.DBReset != nil || c.DBDump != nil) }

func (c *Config) keep() bool { return !c.IsEmpty() || c.DBReset != nil }

// FromArgs builds the configuration the flags ask for; nil when they ask for none.
func FromArgs(kinds, env, responses []string, repo, dbReset, dbDump string) (*Config, error) {
	c := &Config{}
	raw := false
	for _, k := range kinds {
		for _, kind := range strings.Split(k, ",") {
			kind = strings.TrimSpace(kind)
			c.NamedKinds = c.NamedKinds || kind != ""
			switch kind {
			case "http":
				c.HTTP = true
			case "smtp":
				c.SMTP = true
			case "smtp-raw":
				c.SMTP, raw = true, true
			case "":
			default:
				return nil, fmt.Errorf("unknown effect `%s`: use http, smtp or smtp-raw", kind)
			}
		}
	}
	for _, pair := range env {
		v, kind, ok := strings.Cut(pair, "=")
		if !ok {
			return nil, fmt.Errorf("--effect-env `%s`: give VAR=KIND", pair)
		}
		if !slices.Contains(EnvKinds, kind) {
			return nil, fmt.Errorf("--effect-env `%s`: KIND is one of %s", pair, strings.Join(EnvKinds, ", "))
		}
		if strings.HasPrefix(kind, "http") {
			c.HTTP = true
		} else {
			c.SMTP = true
		}
		if c.Env == nil {
			c.Env = map[string]string{}
		}
		c.Env[v] = kind
	}
	for _, spec := range responses {
		rule, err := ParseResponseRule(spec, repo)
		if err != nil {
			return nil, err
		}
		c.HTTPResponses = append(c.HTTPResponses, rule)
		c.HTTP = true
	}
	c.SMTPParts = c.SMTP && !raw
	if dbReset != "" {
		c.DBReset = &dbReset
	}
	if dbDump != "" {
		c.DBDump = &dbDump
	}
	if !c.keep() {
		return nil, nil
	}
	return c, nil
}

// WithDumped adds what `--dumped` (its paths) or `--no-dumped` (none) asks for to the flags'
// configuration, which may be nil.
func WithDumped(given *Config, paths []string) *Config {
	c := &Config{}
	if given != nil {
		*c = *given
	}
	c.Dumped, c.NamedDumped = paths, true
	return c
}

// Merge merges field by field: a flag replaces only what it names, so recording again with one
// effect flag keeps the others saved before.
func Merge(saved, given *Config) *Config {
	if saved == nil || given == nil {
		one := saved
		if one == nil {
			one = given
		}
		if one == nil || !one.keep() {
			return nil
		}
		return one
	}
	out := *saved
	out.Env = map[string]string{}
	for k, v := range saved.Env {
		out.Env[k] = v
	}
	if given.NamedKinds {
		out.HTTP, out.SMTP, out.SMTPParts = given.HTTP, given.SMTP, given.SMTPParts
	} else {
		if given.SMTP && !saved.SMTP {
			out.SMTPParts = given.SMTPParts
		}
		out.HTTP = out.HTTP || given.HTTP
		out.SMTP = out.SMTP || given.SMTP
	}
	for k, v := range given.Env {
		out.Env[k] = v
	}
	if len(out.Env) == 0 {
		out.Env = nil
	}
	if len(given.HTTPResponses) > 0 {
		out.HTTPResponses = given.HTTPResponses
	}
	if given.DBReset != nil {
		out.DBReset = given.DBReset
	}
	if given.DBDump != nil {
		out.DBDump = given.DBDump
	}
	if given.NamedDumped {
		out.Dumped = given.Dumped
	}
	out.NamedKinds, out.NamedDumped = false, false
	if !out.keep() {
		return nil
	}
	return &out
}
