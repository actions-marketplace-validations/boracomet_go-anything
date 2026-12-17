package security

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const maxResponseBytes = 4 << 20 // 4 MiB cap per HTTP response body

// MissingPrereqError marks a missing prerequisite (env var, capture, unreachable server).
// A check hitting this error reports StatusNotChecked, never StatusPass.
type MissingPrereqError struct {
	Reason string
}

func (e *MissingPrereqError) Error() string { return e.Reason }

func isPrereqErr(err error) bool {
	var pe *MissingPrereqError
	return errors.As(err, &pe)
}

var placeholderRE = regexp.MustCompile(`\{\{([A-Za-z0-9_.:-]+)\}\}`)

// targetRunner executes steps and probes against a single loopback base URL,
// holding per-target captures in memory only.
type targetRunner struct {
	name       string
	baseURL    *url.URL
	client     *http.Client
	identities map[string]Identity
	lookupEnv  func(string) (string, bool)
	captures   map[string]string
	canaries   map[string]string
	runNonce   string
}

func newTargetRunner(name string, baseURL *url.URL, timeout time.Duration, identities map[string]Identity, lookupEnv func(string) (string, bool), runNonce string) *targetRunner {
	if lookupEnv == nil {
		lookupEnv = os.LookupEnv
	}
	if runNonce == "" {
		runNonce = newRunNonce()
	}
	return &targetRunner{
		name:       name,
		baseURL:    baseURL,
		client:     NewLoopbackClient(timeout, false),
		identities: identities,
		lookupEnv:  lookupEnv,
		captures:   make(map[string]string),
		canaries:   make(map[string]string),
		runNonce:   runNonce,
	}
}

func newRunNonce() string {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return fmt.Sprintf("nonce-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf[:])
}

// stepResult holds raw in-memory metadata from one HTTP call; it is never
// serialized directly into reports.
type stepResult struct {
	Status   int
	Header   http.Header
	Cookies  []CookieAttrSummary
	BodyLen  int
	BodyHash string
	Snapshot ProbeSnapshot
}

func (r *targetRunner) interpolate(input string) (string, error) {
	if !strings.Contains(input, "{{") {
		return input, nil
	}
	var missing []string
	out := placeholderRE.ReplaceAllStringFunc(input, func(match string) string {
		key := match[2 : len(match)-2]
		if key == "run_nonce" {
			return r.runNonce
		}
		if cname, ok := strings.CutPrefix(key, "canary:"); ok {
			if val, exists := r.canaries[cname]; exists && val != "" {
				return val
			}
			missing = append(missing, "canary:"+cname)
			return match
		}
		if val, exists := r.captures[key]; exists {
			return val
		}
		missing = append(missing, key)
		return match
	})
	if len(missing) > 0 {
		sort.Strings(missing)
		return "", &MissingPrereqError{
			Reason: fmt.Sprintf("%s: unresolved placeholder(s): %s", r.name, strings.Join(missing, ", ")),
		}
	}
	return out, nil
}

func (r *targetRunner) resolveIdentityHeaders(identityName string) (http.Header, error) {
	hdr := make(http.Header)
	if identityName == "" || strings.EqualFold(identityName, "anonymous") {
		return hdr, nil
	}
	id, ok := r.identities[identityName]
	if !ok {
		return nil, &MissingPrereqError{
			Reason: fmt.Sprintf("identity %q is not defined in plan [identities.%s]", identityName, identityName),
		}
	}
	for k, v := range id.Headers {
		iv, err := r.interpolate(v)
		if err != nil {
			return nil, err
		}
		hdr.Set(k, iv)
	}
	var missingEnv []string
	for k, envName := range id.HeadersEnv {
		val, ok := r.lookupEnv(envName)
		if !ok || strings.TrimSpace(val) == "" {
			missingEnv = append(missingEnv, envName)
			continue
		}
		hdr.Set(k, val)
	}
	if len(missingEnv) > 0 {
		sort.Strings(missingEnv)
		return nil, &MissingPrereqError{
			Reason: fmt.Sprintf("identity %q requires unset environment variable(s): %s", identityName, strings.Join(missingEnv, ", ")),
		}
	}
	return hdr, nil
}

func (r *targetRunner) buildURL(rawPath string) (*url.URL, error) {
	p, err := r.interpolate(rawPath)
	if err != nil {
		return nil, err
	}
	if p == "" {
		p = "/"
	}
	if !strings.HasPrefix(p, "/") {
		return nil, fmt.Errorf("step path %q must be a relative path starting with '/'", rawPath)
	}
	rel, err := url.Parse(p)
	if err != nil {
		return nil, fmt.Errorf("invalid step path %q: %w", rawPath, err)
	}
	if rel.Scheme != "" || rel.Host != "" {
		return nil, fmt.Errorf("%w: step path must not specify a host", ErrNonLoopback)
	}
	full := *r.baseURL
	basePath := strings.TrimRight(r.baseURL.Path, "/")
	full.Path = basePath + rel.Path
	full.RawPath = ""
	full.RawQuery = rel.RawQuery
	full.Fragment = ""
	return &full, nil
}

// doStep sends one HTTP request, validates no off-loopback redirect occurred,
// extracts any captures into r.captures, and returns a redacted stepResult.
func (r *targetRunner) doStep(ctx context.Context, s Step, extraHeaders map[string]string, jsonFields []string) (*stepResult, error) {
	method := strings.ToUpper(strings.TrimSpace(s.Method))
	if method == "" {
		method = http.MethodGet
	}
	targetURL, err := r.buildURL(s.Path)
	if err != nil {
		return nil, err
	}
	hdr, err := r.resolveIdentityHeaders(s.Identity)
	if err != nil {
		return nil, err
	}
	for k, v := range s.Headers {
		iv, err := r.interpolate(v)
		if err != nil {
			return nil, err
		}
		hdr.Set(k, iv)
	}
	var missingEnv []string
	for k, envName := range s.HeadersEnv {
		val, ok := r.lookupEnv(envName)
		if !ok || strings.TrimSpace(val) == "" {
			missingEnv = append(missingEnv, envName)
			continue
		}
		hdr.Set(k, val)
	}
	if len(missingEnv) > 0 {
		sort.Strings(missingEnv)
		return nil, &MissingPrereqError{
			Reason: fmt.Sprintf("step %q requires unset environment variable(s): %s", s.Path, strings.Join(missingEnv, ", ")),
		}
	}
	for k, v := range extraHeaders {
		hdr.Set(k, v)
	}

	var bodyReader io.Reader
	if s.Body != "" {
		bodyStr, err := r.interpolate(s.Body)
		if err != nil {
			return nil, err
		}
		bodyReader = strings.NewReader(bodyStr)
		if hdr.Get("Content-Type") == "" {
			if s.ContentType != "" {
				hdr.Set("Content-Type", s.ContentType)
			} else {
				trimmed := strings.TrimSpace(bodyStr)
				if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
					hdr.Set("Content-Type", "application/json")
				}
			}
		}
	}

	req, err := http.NewRequestWithContext(ctx, method, targetURL.String(), bodyReader)
	if err != nil {
		return nil, err
	}
	req.Header = hdr

	resp, err := r.client.Do(req)
	if err != nil {
		if errors.Is(err, ErrNonLoopback) {
			return nil, err
		}
		return nil, &MissingPrereqError{
			Reason: fmt.Sprintf("%s server unreachable at %s: %v", r.name, SafeDisplayURL(r.baseURL.String()), err),
		}
	}
	defer resp.Body.Close()

	if err := CheckResponseRedirect(resp, targetURL); err != nil {
		return nil, err
	}

	rawBody, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, &MissingPrereqError{
			Reason: fmt.Sprintf("%s response read error: %v", r.name, err),
		}
	}

	// Process captures in memory before discarding rawBody.
	if len(s.Captures) > 0 {
		if err := r.extractCaptures(s.Captures, resp, rawBody); err != nil {
			return nil, err
		}
	}

	snap := buildProbeSnapshot(resp.StatusCode, resp.Header, rawBody, jsonFields)
	cookies := summarizeCookies(resp.Cookies())

	return &stepResult{
		Status:   resp.StatusCode,
		Header:   resp.Header.Clone(),
		Cookies:  cookies,
		BodyLen:  snap.BodyLen,
		BodyHash: snap.BodyHash,
		Snapshot: snap,
	}, nil
}

func (r *targetRunner) doProbe(ctx context.Context, p Probe) (ProbeSnapshot, error) {
	step := Step{
		Name:       p.Name,
		Method:     p.Method,
		Path:       p.Path,
		Identity:   p.Identity,
		Headers:    p.Headers,
		HeadersEnv: p.HeadersEnv,
	}
	if step.Method == "" {
		step.Method = http.MethodGet
	}
	res, err := r.doStep(ctx, step, nil, p.JSONFields)
	if err != nil {
		return ProbeSnapshot{}, err
	}
	return res.Snapshot, nil
}

func (r *targetRunner) extractCaptures(captures []Capture, resp *http.Response, body []byte) error {
	var parsed any
	parsedOK := false
	if len(bytes.TrimSpace(body)) > 0 {
		if err := json.Unmarshal(body, &parsed); err == nil {
			parsedOK = true
		}
	}
	for _, c := range captures {
		if c.Name == "" {
			continue
		}
		switch {
		case c.JSON != "":
			if !parsedOK {
				return &MissingPrereqError{
					Reason: fmt.Sprintf("%s: capture %q expected JSON body at path %q (status %d)", r.name, c.Name, c.JSON, resp.StatusCode),
				}
			}
			val, ok := jsonPathValue(parsed, c.JSON)
			if !ok {
				return &MissingPrereqError{
					Reason: fmt.Sprintf("%s: capture %q could not find JSON field %q (status %d)", r.name, c.Name, c.JSON, resp.StatusCode),
				}
			}
			r.captures[c.Name] = stringifyJSONScalar(val)
		case c.Header != "":
			val := resp.Header.Get(c.Header)
			if val == "" {
				return &MissingPrereqError{
					Reason: fmt.Sprintf("%s: capture %q missing response header %q (status %d)", r.name, c.Name, c.Header, resp.StatusCode),
				}
			}
			r.captures[c.Name] = val
		case c.Cookie != "":
			found := false
			for _, ck := range resp.Cookies() {
				if ck.Name == c.Cookie {
					r.captures[c.Name] = ck.Value
					found = true
					break
				}
			}
			if !found {
				return &MissingPrereqError{
					Reason: fmt.Sprintf("%s: capture %q missing Set-Cookie %q (status %d)", r.name, c.Name, c.Cookie, resp.StatusCode),
				}
			}
		}
	}
	return nil
}

func buildProbeSnapshot(status int, header http.Header, body []byte, jsonFields []string) ProbeSnapshot {
	sum := sha256.Sum256(body)
	snap := ProbeSnapshot{
		Status:   status,
		BodyLen:  len(body),
		BodyHash: "sha256:" + hex.EncodeToString(sum[:]),
	}
	names := make([]string, 0, len(header))
	for k := range header {
		names = append(names, strings.ToLower(k))
	}
	sort.Strings(names)
	snap.HeaderNames = names

	var parsed any
	if len(bytes.TrimSpace(body)) > 0 && json.Unmarshal(body, &parsed) == nil {
		switch v := parsed.(type) {
		case map[string]any:
			fields := make([]string, 0, len(v))
			for k := range v {
				fields = append(fields, k)
			}
			sort.Strings(fields)
			snap.Fields = fields
			if len(jsonFields) > 0 {
				snap.FieldHashes = make(map[string]string, len(jsonFields))
				for _, f := range jsonFields {
					if fv, ok := jsonPathValue(v, f); ok {
						raw, _ := json.Marshal(fv)
						fs := sha256.Sum256(raw)
						snap.FieldHashes[f] = "sha256:" + hex.EncodeToString(fs[:])
					}
				}
			}
			// Inspect common list keys for audit/list probes.
			for _, key := range []string{"events", "entries", "items", "records", "audit", "logs", "data"} {
				if arr, ok := v[key].([]any); ok {
					n := len(arr)
					snap.ItemCount = &n
					snap.ItemFields = extractLastObjectFields(arr)
					break
				}
			}
		case []any:
			n := len(v)
			snap.ItemCount = &n
			snap.ItemFields = extractLastObjectFields(v)
		}
	}
	return snap
}

func extractLastObjectFields(arr []any) []string {
	if len(arr) == 0 {
		return nil
	}
	obj, ok := arr[len(arr)-1].(map[string]any)
	if !ok {
		return nil
	}
	fields := make([]string, 0, len(obj))
	for k := range obj {
		fields = append(fields, k)
	}
	sort.Strings(fields)
	return fields
}

func jsonPathValue(root any, path string) (any, bool) {
	cur := root
	for _, seg := range strings.Split(path, ".") {
		switch node := cur.(type) {
		case map[string]any:
			next, ok := node[seg]
			if !ok {
				return nil, false
			}
			cur = next
		case []any:
			idx, err := strconv.Atoi(seg)
			if err != nil || idx < 0 || idx >= len(node) {
				return nil, false
			}
			cur = node[idx]
		default:
			return nil, false
		}
	}
	return cur, true
}

func stringifyJSONScalar(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	default:
		raw, _ := json.Marshal(x)
		return string(raw)
	}
}

func summarizeCookies(cookies []*http.Cookie) []CookieAttrSummary {
	out := make([]CookieAttrSummary, 0, len(cookies))
	for _, c := range cookies {
		out = append(out, CookieAttrSummary{
			Name:       c.Name,
			HttpOnly:   c.HttpOnly,
			Secure:     c.Secure,
			SameSite:   sameSiteName(c.SameSite),
			Path:       c.Path,
			HasDomain:  c.Domain != "",
			DomainLen:  len(c.Domain),
			HasMaxAge:  c.MaxAge != 0,
			HasExpires: !c.Expires.IsZero(),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func sameSiteName(s http.SameSite) string {
	switch s {
	case http.SameSiteStrictMode:
		return "Strict"
	case http.SameSiteLaxMode:
		return "Lax"
	case http.SameSiteNoneMode:
		return "None"
	default:
		return "Unset"
	}
}

func sameSiteRank(name string) int {
	switch strings.ToLower(name) {
	case "strict":
		return 3
	case "lax":
		return 2
	case "none":
		return 1
	default:
		return 0
	}
}

func snapshotChanged(before, after ProbeSnapshot) bool {
	if before.Status != after.Status {
		return true
	}
	if len(before.FieldHashes) > 0 || len(after.FieldHashes) > 0 {
		if len(before.FieldHashes) != len(after.FieldHashes) {
			return true
		}
		for k, v := range before.FieldHashes {
			if after.FieldHashes[k] != v {
				return true
			}
		}
		return false
	}
	return before.BodyHash != after.BodyHash
}

func shortHash(h string) string {
	h = strings.TrimPrefix(h, "sha256:")
	if len(h) > 12 {
		return h[:12]
	}
	return h
}

func isDeniedStatus(code int) bool {
	return code == http.StatusUnauthorized || code == http.StatusForbidden || code == http.StatusNotFound
}

func isSuccessStatus(code int) bool {
	return code >= 200 && code < 300
}
