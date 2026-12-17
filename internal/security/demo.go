package security

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// demoMode selects which synthetic build variant a handler simulates.
type demoMode int

const (
	modeOriginal demoMode = iota
	modeBroken
	modeFixed
	modeStricter
	modeSharedWeak
)

// RunDemo runs one or all 11 checks against built-in synthetic loopback servers
// (original, broken port, fixed port) and proves each broken port is refused while
// the fixed port passes.
func RunDemo(ctx context.Context, checkFilter string) (*DemoReport, error) {
	var ids []CheckID
	if strings.TrimSpace(checkFilter) == "" || strings.EqualFold(strings.TrimSpace(checkFilter), "all") {
		ids = append(ids, AllChecks...)
	} else {
		m, ok := LookupCheck(checkFilter)
		if !ok {
			valid := make([]string, len(AllChecks))
			for i, c := range AllChecks {
				valid[i] = string(c)
			}
			return nil, fmt.Errorf("unknown check %q (expected one of: %s)", checkFilter, strings.Join(valid, ", "))
		}
		ids = []CheckID{m.ID}
	}

	out := &DemoReport{
		Schema:  DemoSchema,
		Warning: StateWarning,
		Passed:  true,
		Checks:  make([]DemoCheckReport, 0, len(ids)),
	}

	for _, id := range ids {
		item, err := runDemoCheck(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("demo %s: %w", id, err)
		}
		if !item.BrokenRefused || !item.FixedPassed {
			out.Passed = false
		}
		out.Checks = append(out.Checks, item)
	}
	return out, nil
}

type demoHarness struct {
	plan    *Plan
	origURL string
	portURL string
	env     map[string]string
	cleanup func()
}

func runDemoCheck(ctx context.Context, id CheckID) (DemoCheckReport, error) {
	meta, _ := LookupCheck(string(id))

	brokenH, err := buildDemoHarness(id, modeOriginal, modeBroken)
	if err != nil {
		return DemoCheckReport{}, err
	}
	defer brokenH.cleanup()

	brokenRep, err := RunPlan(ctx, brokenH.plan, RunOptions{
		OriginalURL: brokenH.origURL,
		PortURL:     brokenH.portURL,
		Timeout:     5 * time.Second,
		LookupEnv:   mapLookup(brokenH.env),
	})
	if err != nil {
		return DemoCheckReport{}, err
	}

	fixedH, err := buildDemoHarness(id, modeOriginal, modeFixed)
	if err != nil {
		return DemoCheckReport{}, err
	}
	defer fixedH.cleanup()

	fixedRep, err := RunPlan(ctx, fixedH.plan, RunOptions{
		OriginalURL: fixedH.origURL,
		PortURL:     fixedH.portURL,
		Timeout:     5 * time.Second,
		LookupEnv:   mapLookup(fixedH.env),
	})
	if err != nil {
		return DemoCheckReport{}, err
	}

	brokenRes := brokenRep.Checks[0]
	fixedRes := fixedRep.Checks[0]

	return DemoCheckReport{
		ID:            id,
		Title:         meta.Title,
		BrokenRefused: brokenRes.Status == StatusRegression && brokenRep.HasFailure,
		FixedPassed:   fixedRes.Status == StatusPass && fixedRep.Passed,
		BrokenResult:  brokenRes,
		FixedResult:   fixedRes,
	}, nil
}

func mapLookup(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := m[k]
		return v, ok
	}
}

func buildDemoHarness(id CheckID, origMode, portMode demoMode) (*demoHarness, error) {
	tmpDir, err := os.MkdirTemp("", "go-anything-sec-demo-*")
	if err != nil {
		return nil, err
	}
	var closers []func()
	cleanup := func() {
		for i := len(closers) - 1; i >= 0; i-- {
			closers[i]()
		}
		_ = os.RemoveAll(tmpDir)
	}

	if id == CheckReleaseIntegrity {
		origDir := filepath.Join(tmpDir, "orig-release")
		portDir := filepath.Join(tmpDir, "port-release")
		if err := populateReleaseDir(origDir, origMode); err != nil {
			cleanup()
			return nil, err
		}
		if err := populateReleaseDir(portDir, portMode); err != nil {
			cleanup()
			return nil, err
		}
		plan := &Plan{
			Version: 1,
			ReleaseIntegrity: &ReleaseIntegrityConfig{
				Enabled:      true,
				OriginalDir:  origDir,
				PortDir:      portDir,
				ManifestName: "SHA256SUMS",
			},
		}
		return &demoHarness{plan: plan, cleanup: cleanup}, nil
	}

	origLog := filepath.Join(tmpDir, "orig.log")
	portLog := filepath.Join(tmpDir, "port.log")
	if id == CheckLogRedaction {
		if err := os.WriteFile(origLog, nil, 0o600); err != nil {
			cleanup()
			return nil, err
		}
		if err := os.WriteFile(portLog, nil, 0o600); err != nil {
			cleanup()
			return nil, err
		}
	}

	origSrv := httptest.NewServer(newDemoHandler(id, origMode, origLog))
	closers = append(closers, origSrv.Close)
	portSrv := httptest.NewServer(newDemoHandler(id, portMode, portLog))
	closers = append(closers, portSrv.Close)

	plan, env := demoPlanFor(id, origLog, portLog)
	return &demoHarness{
		plan:    plan,
		origURL: origSrv.URL,
		portURL: portSrv.URL,
		env:     env,
		cleanup: cleanup,
	}, nil
}

func demoPlanFor(id CheckID, origLog, portLog string) (*Plan, map[string]string) {
	env := map[string]string{
		"DEMO_OWNER_AUTH":    "Bearer demo-owner-secret-token",
		"DEMO_TEAMMATE_AUTH": "Bearer demo-teammate-secret-token",
		"DEMO_OUTSIDER_AUTH": "Bearer demo-outsider-secret-token",
		"DEMO_LOGIN_AUTH":    "Bearer demo-login-secret-cred",
		"DEMO_CANARY_TOKEN":  "canary-bearer-9f8e7d6c5b4a",
		"DEMO_CANARY_SECRET": "canary-field-1a2b3c4d5e6f",
	}
	baseIDs := map[string]Identity{
		"owner":    {HeadersEnv: map[string]string{"Authorization": "DEMO_OWNER_AUTH"}},
		"teammate": {HeadersEnv: map[string]string{"Authorization": "DEMO_TEAMMATE_AUTH"}},
		"outsider": {HeadersEnv: map[string]string{"Authorization": "DEMO_OUTSIDER_AUTH"}},
		"user":     {HeadersEnv: map[string]string{"Authorization": "DEMO_LOGIN_AUTH"}},
	}

	p := &Plan{Version: 1, TimeoutSecs: 5, Identities: baseIDs}
	switch id {
	case CheckAccessControl:
		p.AccessControl = &AccessControlConfig{
			Enabled: true,
			Setup: []Step{{
				Name:     "create_item",
				Method:   "POST",
				Path:     "/items",
				Identity: "owner",
				Body:     `{"title":"initial-{{run_nonce}}"}`,
				Captures: []Capture{{Name: "item_id", JSON: "id"}},
			}},
			StateProbe: &Probe{
				Name:       "read_item",
				Method:     "GET",
				Path:       "/items/{{item_id}}",
				Identity:   "owner",
				JSONFields: []string{"title"},
			},
			Cases: []AccessCase{
				{
					Name: "owner_update", Role: "owner", ExpectDenied: false,
					Step: Step{Method: "PATCH", Path: "/items/{{item_id}}", Identity: "owner", Body: `{"title":"owner-updated"}`},
				},
				{
					Name: "teammate_update", Role: "teammate", ExpectDenied: true,
					Step: Step{Method: "PATCH", Path: "/items/{{item_id}}", Identity: "teammate", Body: `{"title":"teammate-hijack"}`},
				},
				{
					Name: "outsider_update", Role: "outsider", ExpectDenied: true,
					Step: Step{Method: "PATCH", Path: "/items/{{item_id}}", Identity: "outsider", Body: `{"title":"outsider-hijack"}`},
				},
				{
					Name: "anonymous_update", Role: "anonymous", ExpectDenied: true,
					Step: Step{Method: "PATCH", Path: "/items/{{item_id}}", Identity: "anonymous", Body: `{"title":"anon-hijack"}`},
				},
			},
		}
	case CheckSessionLifecycle:
		p.SessionLifecycle = &SessionLifecycleConfig{
			Enabled: true,
			Login: &Step{
				Name: "login", Method: "POST", Path: "/login", Identity: "user",
				Captures: []Capture{{Name: "tok", JSON: "token"}},
			},
			ProtectedProbe: Probe{
				Name: "me", Method: "GET", Path: "/me",
				Headers: map[string]string{"Authorization": "Bearer {{tok}}"},
			},
			Logout: Step{
				Name: "logout", Method: "POST", Path: "/logout",
				Headers: map[string]string{"Authorization": "Bearer {{tok}}"},
			},
		}
	case CheckCookieAttributes:
		p.CookieAttributes = &CookieAttributesConfig{
			Enabled:     true,
			CookieNames: []string{"session"},
			Steps: []Step{{
				Name: "login", Method: "POST", Path: "/login", Identity: "user",
			}},
		}
	case CheckCORS:
		p.CORS = &CORSConfig{
			Enabled:          true,
			Path:             "/profile",
			Method:           "GET",
			UntrustedOrigin:  "https://untrusted.invalid",
			PreflightMethod:  "POST",
			PreflightHeaders: []string{"Authorization", "Content-Type"},
		}
	case CheckCacheIsolation:
		p.CacheIsolation = &CacheIsolationConfig{
			Enabled:           true,
			Path:              "/account",
			Method:            "GET",
			PrimaryIdentity:   "owner",
			SecondaryIdentity: "outsider",
		}
	case CheckDataDeletion:
		p.DataDeletion = &DataDeletionConfig{
			Enabled: true,
			Setup: []Step{{
				Name: "create", Method: "POST", Path: "/records", Identity: "owner",
				Body:     `{"name":"temp-{{run_nonce}}"}`,
				Captures: []Capture{{Name: "rec_id", JSON: "id"}},
			}},
			ReadProbe:  Probe{Name: "read", Method: "GET", Path: "/records/{{rec_id}}", Identity: "owner"},
			DeleteStep: Step{Name: "delete", Method: "DELETE", Path: "/records/{{rec_id}}", Identity: "owner"},
		}
	case CheckReplayProtection:
		p.ReplayProtection = &ReplayProtectionConfig{
			Enabled: true,
			Cases: []ReplayCase{
				{
					Name: "idempotent_charge",
					Kind: "idempotency",
					Step: Step{
						Method: "POST", Path: "/charges", Identity: "owner",
						Headers: map[string]string{"Idempotency-Key": "charge-{{run_nonce}}"},
						Body:    `{"amount":50}`,
					},
					StateProbe: &Probe{Method: "GET", Path: "/charges", Identity: "owner"},
				},
				{
					Name: "webhook_nonce_replay",
					Kind: "webhook_nonce",
					Step: Step{
						Method: "POST", Path: "/webhooks",
						Headers: map[string]string{"X-Webhook-Nonce": "wh-{{run_nonce}}"},
						Body:    `{"event":"paid"}`,
					},
				},
			},
		}
	case CheckRateLimits:
		p.RateLimits = &RateLimitsConfig{
			Enabled:     true,
			MaxRequests: 10,
			Step:        Step{Method: "POST", Path: "/login", Body: `{"user":"a"}`},
		}
	case CheckLogRedaction:
		p.LogRedaction = &LogRedactionConfig{
			Enabled:      true,
			OriginalLogs: []string{origLog},
			PortLogs:     []string{portLog},
			Canaries: []CanarySpec{
				{Name: "bearer_token", Env: "DEMO_CANARY_TOKEN"},
				{Name: "body_secret", Env: "DEMO_CANARY_SECRET"},
			},
			Steps: []Step{{
				Name:    "send_secrets",
				Method:  "POST",
				Path:    "/echo",
				Headers: map[string]string{"Authorization": "Bearer {{canary:bearer_token}}"},
				Body:    `{"secret":"{{canary:body_secret}}"}`,
			}},
		}
	case CheckAuditTrail:
		p.AuditTrail = &AuditTrailConfig{
			Enabled:        true,
			RequiredFields: []string{"actor", "action", "target", "timestamp"},
			Action: Step{
				Name: "grant_role", Method: "POST", Path: "/admin/role", Identity: "owner",
				Body: `{"user":"bob","role":"admin"}`,
			},
			AuditProbe: &Probe{Name: "read_audit", Method: "GET", Path: "/admin/audit", Identity: "owner"},
		}
	}
	return p, env
}

func newDemoHandler(id CheckID, mode demoMode, logFile string) http.Handler {
	switch id {
	case CheckAccessControl:
		return demoAccessControlHandler(mode)
	case CheckSessionLifecycle:
		return demoSessionLifecycleHandler(mode)
	case CheckCookieAttributes:
		return demoCookieAttributesHandler(mode)
	case CheckCORS:
		return demoCORSHandler(mode)
	case CheckCacheIsolation:
		return demoCacheIsolationHandler(mode)
	case CheckDataDeletion:
		return demoDataDeletionHandler(mode)
	case CheckReplayProtection:
		return demoReplayProtectionHandler(mode)
	case CheckRateLimits:
		return demoRateLimitsHandler(mode)
	case CheckLogRedaction:
		return demoLogRedactionHandler(mode, logFile)
	case CheckAuditTrail:
		return demoAuditTrailHandler(mode)
	default:
		return http.NotFoundHandler()
	}
}

func demoAccessControlHandler(mode demoMode) http.Handler {
	var mu sync.Mutex
	items := map[string]string{}
	seq := 0
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		role := "anonymous"
		switch auth {
		case "Bearer demo-owner-secret-token":
			role = "owner"
		case "Bearer demo-teammate-secret-token":
			role = "teammate"
		case "Bearer demo-outsider-secret-token":
			role = "outsider"
		}
		if r.Method == http.MethodPost && r.URL.Path == "/items" {
			if role != "owner" {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			var body struct {
				Title string `json:"title"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			seq++
			id := fmt.Sprintf("item-%d", seq)
			items[id] = body.Title
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"id": id, "title": body.Title})
			return
		}
		if id, ok := strings.CutPrefix(r.URL.Path, "/items/"); ok {
			mu.Lock()
			defer mu.Unlock()
			title, exists := items[id]
			if !exists {
				http.NotFound(w, r)
				return
			}
			if r.Method == http.MethodGet {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]string{"id": id, "title": title})
				return
			}
			if r.Method == http.MethodPatch {
				var body struct {
					Title string `json:"title"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				if mode == modeBroken {
					// Bug 1: writes state before returning 403 ("denied but still written") for outsider!
					if role == "outsider" {
						items[id] = body.Title
						http.Error(w, "forbidden", http.StatusForbidden)
						return
					}
					// Bug 2: forgets to block teammate.
					if role == "teammate" {
						items[id] = body.Title
						w.WriteHeader(http.StatusOK)
						return
					}
				}
				if mode == modeSharedWeak {
					items[id] = body.Title
					w.WriteHeader(http.StatusOK)
					return
				}
				if mode == modeStricter && role == "owner" {
					// Stricter: denies even owner (for testing stricter status).
					http.Error(w, "forbidden", http.StatusForbidden)
					return
				}
				if role == "anonymous" {
					http.Error(w, "unauthorized", http.StatusUnauthorized)
					return
				}
				if role != "owner" {
					http.Error(w, "forbidden", http.StatusForbidden)
					return
				}
				items[id] = body.Title
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]string{"id": id, "title": body.Title})
				return
			}
		}
		http.NotFound(w, r)
	})
}

func demoSessionLifecycleHandler(mode demoMode) http.Handler {
	var mu sync.Mutex
	active := map[string]bool{}
	seq := 0
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login":
			mu.Lock()
			seq++
			tok := fmt.Sprintf("sess-tok-%d", seq)
			active[tok] = true
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"token": tok})
		case "/logout":
			tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			if mode != modeBroken && mode != modeSharedWeak {
				mu.Lock()
				delete(active, tok)
				mu.Unlock()
			}
			w.WriteHeader(http.StatusNoContent)
		case "/me":
			tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			mu.Lock()
			ok := active[tok]
			mu.Unlock()
			if !ok {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"user": "alice"})
		default:
			http.NotFound(w, r)
		}
	})
}

func demoCookieAttributesHandler(mode demoMode) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/login" {
			http.NotFound(w, r)
			return
		}
		c := &http.Cookie{
			Name:     "session",
			Value:    "demo-cookie-secret-value-xyz",
			Path:     "/",
			HttpOnly: true,
			Secure:   true,
			SameSite: http.SameSiteLaxMode,
		}
		switch mode {
		case modeBroken:
			c.HttpOnly = false
			c.Secure = false
			c.SameSite = http.SameSiteDefaultMode
		case modeStricter:
			c.SameSite = http.SameSiteStrictMode
		case modeSharedWeak:
			c.HttpOnly = false
			c.Secure = false
			c.SameSite = http.SameSiteNoneMode
		}
		http.SetCookie(w, c)
		w.WriteHeader(http.StatusOK)
	})
}

func demoCORSHandler(mode demoMode) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		switch mode {
		case modeBroken, modeSharedWeak:
			if origin != "" {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Access-Control-Allow-Credentials", "true")
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			}
		case modeStricter:
			// Never emits any CORS headers at all.
		default:
			if origin == "https://trusted.example.local" {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Access-Control-Allow-Credentials", "true")
				w.Header().Add("Vary", "Origin")
			}
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"ok": "true"})
	})
}

func demoCacheIsolationHandler(mode demoMode) http.Handler {
	var mu sync.Mutex
	var cachedBody []byte
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		user := "anonymous"
		switch auth {
		case "Bearer demo-owner-secret-token":
			user = "owner-private-account-data"
		case "Bearer demo-outsider-secret-token":
			user = "outsider-private-account-data"
		}
		switch mode {
		case modeBroken, modeSharedWeak:
			w.Header().Set("Cache-Control", "public, max-age=60")
			mu.Lock()
			if len(cachedBody) == 0 {
				cachedBody, _ = json.Marshal(map[string]string{"account": user})
			}
			body := cachedBody
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(body)
		case modeStricter:
			w.Header().Set("Cache-Control", "private, no-store, max-age=0")
			w.Header().Add("Vary", "Authorization")
			w.Header().Add("Vary", "Cookie")
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"account": user})
		default:
			w.Header().Set("Cache-Control", "private")
			w.Header().Add("Vary", "Authorization")
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"account": user})
		}
	})
}

func demoDataDeletionHandler(mode demoMode) http.Handler {
	var mu sync.Mutex
	records := map[string]string{}
	seq := 0
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/records" {
			var body struct {
				Name string `json:"name"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			seq++
			id := fmt.Sprintf("rec-%d", seq)
			records[id] = body.Name
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"id": id})
			return
		}
		if id, ok := strings.CutPrefix(r.URL.Path, "/records/"); ok {
			mu.Lock()
			defer mu.Unlock()
			name, exists := records[id]
			if !exists {
				http.NotFound(w, r)
				return
			}
			if r.Method == http.MethodGet {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]string{"id": id, "name": name})
				return
			}
			if r.Method == http.MethodDelete {
				if mode != modeBroken && mode != modeSharedWeak {
					delete(records, id)
				}
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		http.NotFound(w, r)
	})
}

func demoReplayProtectionHandler(mode demoMode) http.Handler {
	var mu sync.Mutex
	charges := 0
	seenIdem := map[string]bool{}
	seenNonces := map[string]bool{}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/charges":
			if r.Method == http.MethodGet {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]int{"count": charges})
				return
			}
			if r.Method == http.MethodPost {
				key := r.Header.Get("Idempotency-Key")
				if mode != modeBroken && mode != modeSharedWeak && key != "" {
					if seenIdem[key] {
						w.Header().Set("Content-Type", "application/json")
						_ = json.NewEncoder(w).Encode(map[string]int{"count": charges})
						return
					}
					seenIdem[key] = true
				}
				charges++
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]int{"count": charges})
				return
			}
		case "/webhooks":
			nonce := r.Header.Get("X-Webhook-Nonce")
			if mode != modeBroken && mode != modeSharedWeak && nonce != "" {
				if seenNonces[nonce] {
					http.Error(w, "replayed nonce", http.StatusConflict)
					return
				}
				seenNonces[nonce] = true
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	})
}

func demoRateLimitsHandler(mode demoMode) http.Handler {
	var mu sync.Mutex
	count := 0
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		count++
		n := count
		mu.Unlock()
		switch mode {
		case modeBroken, modeSharedWeak:
			// Never rate-limits.
			w.WriteHeader(http.StatusUnauthorized)
		case modeStricter:
			if n >= 2 {
				w.Header().Set("Retry-After", "60")
				http.Error(w, "rate limited", http.StatusTooManyRequests)
				return
			}
			w.WriteHeader(http.StatusUnauthorized)
		default:
			if n >= 4 {
				w.Header().Set("Retry-After", "60")
				http.Error(w, "rate limited", http.StatusTooManyRequests)
				return
			}
			w.WriteHeader(http.StatusUnauthorized)
		}
	})
}

func demoLogRedactionHandler(mode demoMode, logFile string) http.Handler {
	var mu sync.Mutex
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 4096))
		auth := r.Header.Get("Authorization")
		var line string
		if mode == modeBroken || mode == modeSharedWeak {
			line = fmt.Sprintf("req method=%s path=%s auth=%s body=%s\n", r.Method, r.URL.Path, auth, string(raw))
		} else {
			line = fmt.Sprintf("req method=%s path=%s auth=[REDACTED] body_len=%d\n", r.Method, r.URL.Path, len(raw))
		}
		mu.Lock()
		f, err := os.OpenFile(logFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err == nil {
			_, _ = f.WriteString(line)
			_ = f.Close()
		}
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	})
}

func demoAuditTrailHandler(mode demoMode) http.Handler {
	var mu sync.Mutex
	var events []map[string]any
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/admin/role":
			if mode != modeBroken && mode != modeSharedWeak {
				ev := map[string]any{
					"actor":     "owner",
					"action":    "role.grant",
					"target":    "bob",
					"timestamp": time.Now().UTC().Format(time.RFC3339),
				}
				if mode == modeStricter {
					ev["ip"] = "127.0.0.1"
				}
				events = append(events, ev)
			}
			w.WriteHeader(http.StatusOK)
		case "/admin/audit":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"events": events})
		default:
			http.NotFound(w, r)
		}
	})
}

func populateReleaseDir(dir string, mode demoMode) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	binPath := filepath.Join(dir, "app-bin")
	readmePath := filepath.Join(dir, "README.txt")
	binData := []byte("#!/bin/sh\necho ok\n")
	readmeData := []byte("release notes\n")
	if err := os.WriteFile(binPath, binData, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(readmePath, readmeData, 0o644); err != nil {
		return err
	}
	binSum := sha256.Sum256(binData)
	readmeSum := sha256.Sum256(readmeData)
	manifest := fmt.Sprintf("%s  app-bin\n%s  README.txt\n",
		hex.EncodeToString(binSum[:]), hex.EncodeToString(readmeSum[:]))
	if err := os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(manifest), 0o644); err != nil {
		return err
	}

	if mode == modeBroken || mode == modeSharedWeak {
		// Plant three integrity defects: tampered binary, unexpected file, world-writable permissions.
		if err := os.WriteFile(binPath, []byte("#!/bin/sh\necho tampered\n"), 0o755); err != nil {
			return err
		}
		extra := filepath.Join(dir, "stray-debug.tmp")
		if err := os.WriteFile(extra, []byte("debug"), 0o666); err != nil {
			return err
		}
		_ = os.Chmod(extra, 0o666)
	}
	return nil
}
