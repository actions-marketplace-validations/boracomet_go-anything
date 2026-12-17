package security

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	defaultRateLimitRequests = 25
	maxRateLimitRequests     = 200
)

func runSetupSteps(ctx context.Context, steps []Step, orig, port *targetRunner) error {
	for _, s := range steps {
		if _, err := orig.doStep(ctx, s, nil, nil); err != nil {
			return err
		}
		if _, err := port.doStep(ctx, s, nil, nil); err != nil {
			return err
		}
	}
	return nil
}

// --- 1. access_control ---

const goFixAccessControl = `Enforce authentication and resource ownership before mutating state, and return early on denial:
  if user == nil {
      http.Error(w, "unauthorized", http.StatusUnauthorized)
      return
  }
  if item.OwnerID != user.ID {
      http.Error(w, "forbidden", http.StatusForbidden)
      return
  }
  // Only write to the store after authorization succeeds.`

func runAccessControl(ctx context.Context, cfg *AccessControlConfig, orig, port *targetRunner) (CheckResult, error) {
	if cfg == nil || len(cfg.Cases) == 0 {
		return notCheckedResult(CheckAccessControl, "access_control requires at least one case"), nil
	}
	if err := runSetupSteps(ctx, cfg.Setup, orig, port); err != nil {
		if errors.Is(err, ErrNonLoopback) {
			return CheckResult{}, err
		}
		return notCheckedResult(CheckAccessControl, err.Error()), nil
	}

	findings := make([]Finding, 0, len(cfg.Cases))
	for _, c := range cfg.Cases {
		caseName := c.Name
		if caseName == "" {
			caseName = c.Role + " " + c.Step.Method + " " + c.Step.Path
		}
		step := c.Step
		if step.Identity == "" {
			step.Identity = c.Role
		}
		probe := c.StateProbe
		if probe == nil {
			probe = cfg.StateProbe
		}

		var origBefore, origAfter, portBefore, portAfter ProbeSnapshot
		hasProbe := probe != nil
		if hasProbe {
			var err error
			origBefore, err = orig.doProbe(ctx, *probe)
			if err != nil {
				if errors.Is(err, ErrNonLoopback) {
					return CheckResult{}, err
				}
				findings = append(findings, Finding{Check: CheckAccessControl, Case: caseName, Status: StatusNotChecked, Summary: err.Error()})
				continue
			}
			portBefore, err = port.doProbe(ctx, *probe)
			if err != nil {
				if errors.Is(err, ErrNonLoopback) {
					return CheckResult{}, err
				}
				findings = append(findings, Finding{Check: CheckAccessControl, Case: caseName, Status: StatusNotChecked, Summary: err.Error()})
				continue
			}
		}

		origRes, err := orig.doStep(ctx, step, nil, nil)
		if err != nil {
			if errors.Is(err, ErrNonLoopback) {
				return CheckResult{}, err
			}
			findings = append(findings, Finding{Check: CheckAccessControl, Case: caseName, Status: StatusNotChecked, Summary: err.Error()})
			continue
		}
		portRes, err := port.doStep(ctx, step, nil, nil)
		if err != nil {
			if errors.Is(err, ErrNonLoopback) {
				return CheckResult{}, err
			}
			findings = append(findings, Finding{Check: CheckAccessControl, Case: caseName, Status: StatusNotChecked, Summary: err.Error()})
			continue
		}

		origChanged, portChanged := false, false
		if hasProbe {
			origAfter, err = orig.doProbe(ctx, *probe)
			if err != nil {
				if errors.Is(err, ErrNonLoopback) {
					return CheckResult{}, err
				}
				findings = append(findings, Finding{Check: CheckAccessControl, Case: caseName, Status: StatusNotChecked, Summary: err.Error()})
				continue
			}
			portAfter, err = port.doProbe(ctx, *probe)
			if err != nil {
				if errors.Is(err, ErrNonLoopback) {
					return CheckResult{}, err
				}
				findings = append(findings, Finding{Check: CheckAccessControl, Case: caseName, Status: StatusNotChecked, Summary: err.Error()})
				continue
			}
			origChanged = snapshotChanged(origBefore, origAfter)
			portChanged = snapshotChanged(portBefore, portAfter)
		}

		origDenied := isDeniedStatus(origRes.Status)
		portDenied := isDeniedStatus(portRes.Status)

		origDesc := fmt.Sprintf("status=%d len=%d state_changed=%t", origRes.Status, origRes.BodyLen, origChanged)
		portDesc := fmt.Sprintf("status=%d len=%d state_changed=%t", portRes.Status, portRes.BodyLen, portChanged)
		if hasProbe {
			origDesc += fmt.Sprintf(" probe_hash=%s->%s", shortHash(origBefore.BodyHash), shortHash(origAfter.BodyHash))
			portDesc += fmt.Sprintf(" probe_hash=%s->%s", shortHash(portBefore.BodyHash), shortHash(portAfter.BodyHash))
		}

		var st Status
		var summary string
		switch {
		case origDenied && !portDenied:
			st = StatusRegression
			summary = fmt.Sprintf("%s (%s): original denied with %d, port allowed with %d", caseName, c.Role, origRes.Status, portRes.Status)
		case origDenied && portDenied && !origChanged && portChanged:
			st = StatusRegression
			summary = fmt.Sprintf("%s (%s): port returned %d (denied) but state probe changed (denied but still written)", caseName, c.Role, portRes.Status)
		case origDenied && portDenied && origChanged && portChanged:
			st = StatusShared
			summary = fmt.Sprintf("%s (%s): both original and port mutated state despite denying request", caseName, c.Role)
		case origDenied && portDenied && origChanged && !portChanged:
			st = StatusStricter
			summary = fmt.Sprintf("%s (%s): port kept state unchanged on denial while original mutated state", caseName, c.Role)
		case !origDenied && portDenied:
			st = StatusStricter
			summary = fmt.Sprintf("%s (%s): port denied with %d while original returned %d", caseName, c.Role, portRes.Status, origRes.Status)
		case !origDenied && !portDenied && c.ExpectDenied:
			st = StatusShared
			summary = fmt.Sprintf("%s (%s): both original and port allowed a request expected to be denied", caseName, c.Role)
		default:
			st = StatusPass
			summary = fmt.Sprintf("%s (%s): authorization and state behavior match", caseName, c.Role)
		}

		f := Finding{
			Check:    CheckAccessControl,
			Case:     caseName,
			Status:   st,
			Summary:  summary,
			Original: origDesc,
			Port:     portDesc,
		}
		if st == StatusRegression || st == StatusShared {
			f.GoFix = goFixAccessControl
		}
		findings = append(findings, f)
	}
	return aggregateFindings(CheckAccessControl, findings, goFixAccessControl), nil
}

// --- 2. session_lifecycle ---

const goFixSessionLifecycle = `Revoke the session server-side on logout and verify active session state on every protected request:
  func handleLogout(w http.ResponseWriter, r *http.Request) {
      sessionStore.Delete(tokenFromRequest(r))
      http.SetCookie(w, &http.Cookie{Name: "session", MaxAge: -1, Path: "/", HttpOnly: true, Secure: true})
      w.WriteHeader(http.StatusNoContent)
  }
  // In auth middleware, reject tokens missing from sessionStore or past ExpiresAt with 401.`

func runSessionLifecycle(ctx context.Context, cfg *SessionLifecycleConfig, orig, port *targetRunner) (CheckResult, error) {
	if cfg == nil || cfg.ProtectedProbe.Path == "" || cfg.Logout.Path == "" {
		return notCheckedResult(CheckSessionLifecycle, "session_lifecycle requires protected_probe and logout steps"), nil
	}
	if cfg.Login != nil {
		if _, err := orig.doStep(ctx, *cfg.Login, nil, nil); err != nil {
			if errors.Is(err, ErrNonLoopback) {
				return CheckResult{}, err
			}
			return notCheckedResult(CheckSessionLifecycle, err.Error()), nil
		}
		if _, err := port.doStep(ctx, *cfg.Login, nil, nil); err != nil {
			if errors.Is(err, ErrNonLoopback) {
				return CheckResult{}, err
			}
			return notCheckedResult(CheckSessionLifecycle, err.Error()), nil
		}
	}

	origPre, err := orig.doProbe(ctx, cfg.ProtectedProbe)
	if err != nil {
		if errors.Is(err, ErrNonLoopback) {
			return CheckResult{}, err
		}
		return notCheckedResult(CheckSessionLifecycle, err.Error()), nil
	}
	portPre, err := port.doProbe(ctx, cfg.ProtectedProbe)
	if err != nil {
		if errors.Is(err, ErrNonLoopback) {
			return CheckResult{}, err
		}
		return notCheckedResult(CheckSessionLifecycle, err.Error()), nil
	}
	if !isSuccessStatus(origPre.Status) {
		return notCheckedResult(CheckSessionLifecycle, fmt.Sprintf("pre-logout protected probe failed on original (status=%d)", origPre.Status)), nil
	}
	if !isSuccessStatus(portPre.Status) {
		return notCheckedResult(CheckSessionLifecycle, fmt.Sprintf("pre-logout protected probe failed on port (status=%d)", portPre.Status)), nil
	}

	origLogout, err := orig.doStep(ctx, cfg.Logout, nil, nil)
	if err != nil {
		if errors.Is(err, ErrNonLoopback) {
			return CheckResult{}, err
		}
		return notCheckedResult(CheckSessionLifecycle, err.Error()), nil
	}
	portLogout, err := port.doStep(ctx, cfg.Logout, nil, nil)
	if err != nil {
		if errors.Is(err, ErrNonLoopback) {
			return CheckResult{}, err
		}
		return notCheckedResult(CheckSessionLifecycle, err.Error()), nil
	}

	if cfg.WaitMillis > 0 {
		wait := time.Duration(cfg.WaitMillis) * time.Millisecond
		if wait > 10*time.Second {
			wait = 10 * time.Second
		}
		select {
		case <-ctx.Done():
			return notCheckedResult(CheckSessionLifecycle, ctx.Err().Error()), nil
		case <-time.After(wait):
		}
	}

	origPost, err := orig.doProbe(ctx, cfg.ProtectedProbe)
	if err != nil {
		if errors.Is(err, ErrNonLoopback) {
			return CheckResult{}, err
		}
		return notCheckedResult(CheckSessionLifecycle, err.Error()), nil
	}
	portPost, err := port.doProbe(ctx, cfg.ProtectedProbe)
	if err != nil {
		if errors.Is(err, ErrNonLoopback) {
			return CheckResult{}, err
		}
		return notCheckedResult(CheckSessionLifecycle, err.Error()), nil
	}

	origRevoked := isDeniedStatus(origPost.Status)
	portRevoked := isDeniedStatus(portPost.Status)

	origDesc := fmt.Sprintf("pre=%d logout=%d post=%d", origPre.Status, origLogout.Status, origPost.Status)
	portDesc := fmt.Sprintf("pre=%d logout=%d post=%d", portPre.Status, portLogout.Status, portPost.Status)

	var findings []Finding
	f := Finding{
		Check:    CheckSessionLifecycle,
		Case:     "post_logout_probe",
		Original: origDesc,
		Port:     portDesc,
	}
	switch {
	case origRevoked && !portRevoked:
		f.Status = StatusRegression
		f.Summary = fmt.Sprintf("revoked session still accepted on port (status=%d) while original rejected with %d", portPost.Status, origPost.Status)
		f.GoFix = goFixSessionLifecycle
	case !origRevoked && portRevoked:
		f.Status = StatusStricter
		f.Summary = fmt.Sprintf("port rejected session after logout (%d) while original still allowed it (%d)", portPost.Status, origPost.Status)
	case !origRevoked && !portRevoked:
		f.Status = StatusShared
		f.Summary = fmt.Sprintf("both original (%d) and port (%d) still accepted the session after logout", origPost.Status, portPost.Status)
		f.GoFix = goFixSessionLifecycle
	default:
		f.Status = StatusPass
		f.Summary = "revoked session rejected on both original and port"
	}
	findings = append(findings, f)

	// Optional post-logout mutating action with state probe.
	if cfg.PostAction != nil && cfg.StateProbe != nil {
		ob, err := orig.doProbe(ctx, *cfg.StateProbe)
		if err == nil {
			pb, err2 := port.doProbe(ctx, *cfg.StateProbe)
			if err2 == nil {
				or, err3 := orig.doStep(ctx, *cfg.PostAction, nil, nil)
				pr, err4 := port.doStep(ctx, *cfg.PostAction, nil, nil)
				if err3 == nil && err4 == nil {
					oa, err5 := orig.doProbe(ctx, *cfg.StateProbe)
					pa, err6 := port.doProbe(ctx, *cfg.StateProbe)
					if err5 == nil && err6 == nil {
						oc := snapshotChanged(ob, oa)
						pc := snapshotChanged(pb, pa)
						mf := Finding{
							Check:    CheckSessionLifecycle,
							Case:     "post_logout_mutation",
							Original: fmt.Sprintf("status=%d state_changed=%t", or.Status, oc),
							Port:     fmt.Sprintf("status=%d state_changed=%t", pr.Status, pc),
						}
						switch {
						case !oc && pc:
							mf.Status = StatusRegression
							mf.Summary = "revoked session mutated state on port while original left state unchanged"
							mf.GoFix = goFixSessionLifecycle
						case oc && pc:
							mf.Status = StatusShared
							mf.Summary = "revoked session mutated state on both original and port"
							mf.GoFix = goFixSessionLifecycle
						case oc && !pc:
							mf.Status = StatusStricter
							mf.Summary = "port prevented post-logout state mutation while original mutated state"
						default:
							mf.Status = StatusPass
							mf.Summary = "revoked session left state unchanged on both builds"
						}
						findings = append(findings, mf)
					}
				}
			}
		}
	}

	return aggregateFindings(CheckSessionLifecycle, findings, goFixSessionLifecycle), nil
}

// --- 3. cookie_attributes ---

const goFixCookieAttributes = `Set explicit security attributes on session cookies:
  http.SetCookie(w, &http.Cookie{
      Name:     "session",
      Value:    token,
      Path:     "/",
      HttpOnly: true,
      Secure:   true,
      SameSite: http.SameSiteLaxMode,
  })`

func runCookieAttributes(ctx context.Context, cfg *CookieAttributesConfig, orig, port *targetRunner) (CheckResult, error) {
	if cfg == nil || len(cfg.Steps) == 0 {
		return notCheckedResult(CheckCookieAttributes, "cookie_attributes requires at least one step"), nil
	}

	origCookies := map[string]CookieAttrSummary{}
	portCookies := map[string]CookieAttrSummary{}
	for _, s := range cfg.Steps {
		or, err := orig.doStep(ctx, s, nil, nil)
		if err != nil {
			if errors.Is(err, ErrNonLoopback) {
				return CheckResult{}, err
			}
			return notCheckedResult(CheckCookieAttributes, err.Error()), nil
		}
		pr, err := port.doStep(ctx, s, nil, nil)
		if err != nil {
			if errors.Is(err, ErrNonLoopback) {
				return CheckResult{}, err
			}
			return notCheckedResult(CheckCookieAttributes, err.Error()), nil
		}
		for _, c := range or.Cookies {
			origCookies[c.Name] = c
		}
		for _, c := range pr.Cookies {
			portCookies[c.Name] = c
		}
	}

	targetNames := cfg.CookieNames
	if len(targetNames) == 0 {
		seen := map[string]bool{}
		for name := range origCookies {
			seen[name] = true
		}
		for name := range portCookies {
			seen[name] = true
		}
		for name := range seen {
			targetNames = append(targetNames, name)
		}
		sort.Strings(targetNames)
	}
	if len(targetNames) == 0 {
		return notCheckedResult(CheckCookieAttributes, "neither original nor port emitted any Set-Cookie header"), nil
	}

	var findings []Finding
	for _, name := range targetNames {
		oc, oOK := origCookies[name]
		pc, pOK := portCookies[name]
		if !oOK && !pOK {
			findings = append(findings, Finding{
				Check:   CheckCookieAttributes,
				Case:    name,
				Status:  StatusNotChecked,
				Summary: fmt.Sprintf("cookie %q was not emitted by either build", name),
			})
			continue
		}
		if !oOK || !pOK {
			findings = append(findings, Finding{
				Check:    CheckCookieAttributes,
				Case:     name,
				Status:   StatusNotChecked,
				Summary:  fmt.Sprintf("cookie %q present on original=%t port=%t", name, oOK, pOK),
				Original: fmt.Sprintf("present=%t", oOK),
				Port:     fmt.Sprintf("present=%t", pOK),
			})
			continue
		}

		origDesc := formatCookieSummary(oc)
		portDesc := formatCookieSummary(pc)
		var regressions, stricter, shared []string

		// HttpOnly
		switch {
		case oc.HttpOnly && !pc.HttpOnly:
			regressions = append(regressions, "dropped HttpOnly")
		case !oc.HttpOnly && pc.HttpOnly:
			stricter = append(stricter, "added HttpOnly")
		case !oc.HttpOnly && !pc.HttpOnly:
			shared = append(shared, "both missing HttpOnly")
		}

		// Secure
		switch {
		case oc.Secure && !pc.Secure:
			regressions = append(regressions, "dropped Secure")
		case !oc.Secure && pc.Secure:
			stricter = append(stricter, "added Secure")
		case !oc.Secure && !pc.Secure:
			shared = append(shared, "both missing Secure")
		}

		// SameSite
		orank := sameSiteRank(oc.SameSite)
		prank := sameSiteRank(pc.SameSite)
		switch {
		case prank < orank:
			regressions = append(regressions, fmt.Sprintf("weakened SameSite (%s -> %s)", oc.SameSite, pc.SameSite))
		case prank > orank:
			stricter = append(stricter, fmt.Sprintf("strengthened SameSite (%s -> %s)", oc.SameSite, pc.SameSite))
		case orank <= 1 && prank <= 1:
			shared = append(shared, fmt.Sprintf("both use weak SameSite=%s", pc.SameSite))
		}

		// Path scope (narrower path is stricter)
		if oc.Path != "" && pc.Path != "" && oc.Path != pc.Path {
			if strings.HasPrefix(oc.Path, pc.Path) && len(pc.Path) < len(oc.Path) {
				regressions = append(regressions, fmt.Sprintf("broadened Path (%s -> %s)", oc.Path, pc.Path))
			} else if strings.HasPrefix(pc.Path, oc.Path) && len(pc.Path) > len(oc.Path) {
				stricter = append(stricter, fmt.Sprintf("narrowed Path (%s -> %s)", oc.Path, pc.Path))
			}
		}

		// Domain scope (host-only is stricter than setting Domain)
		if !oc.HasDomain && pc.HasDomain {
			regressions = append(regressions, "broadened cookie from host-only to Domain attribute")
		} else if oc.HasDomain && !pc.HasDomain {
			stricter = append(stricter, "tightened cookie to host-only (dropped Domain)")
		}

		f := Finding{
			Check:    CheckCookieAttributes,
			Case:     name,
			Original: origDesc,
			Port:     portDesc,
		}
		switch {
		case len(regressions) > 0:
			f.Status = StatusRegression
			f.Summary = fmt.Sprintf("cookie %q weakened on port: %s", name, strings.Join(regressions, ", "))
			f.GoFix = goFixCookieAttributes
		case len(stricter) > 0:
			f.Status = StatusStricter
			f.Summary = fmt.Sprintf("cookie %q stricter on port: %s", name, strings.Join(stricter, ", "))
		case len(shared) > 0:
			f.Status = StatusShared
			f.Summary = fmt.Sprintf("cookie %q shared weakness: %s", name, strings.Join(shared, ", "))
			f.GoFix = goFixCookieAttributes
		default:
			f.Status = StatusPass
			f.Summary = fmt.Sprintf("cookie %q preserves all security attributes", name)
		}
		findings = append(findings, f)
	}
	return aggregateFindings(CheckCookieAttributes, findings, goFixCookieAttributes), nil
}

func formatCookieSummary(c CookieAttrSummary) string {
	return fmt.Sprintf("name=%s HttpOnly=%t Secure=%t SameSite=%s Path=%q DomainSet=%t",
		c.Name, c.HttpOnly, c.Secure, c.SameSite, c.Path, c.HasDomain)
}

// --- 4. cors ---

const goFixCORS = `Validate Origin against an explicit allowlist; never reflect untrusted origins or "null", and never pair "*" with credentials:
  var allowedOrigins = map[string]bool{"https://app.example.com": true}
  origin := r.Header.Get("Origin")
  if allowedOrigins[origin] {
      w.Header().Set("Access-Control-Allow-Origin", origin)
      w.Header().Set("Access-Control-Allow-Credentials", "true")
      w.Header().Add("Vary", "Origin")
  }`

type corsObs struct {
	Status       int
	ACAO         string
	AllowCreds   bool
	AllowMethods string
	AllowHeaders string
	VaryOrigin   bool
	Permissive   int // 0=denied, 1=wildcard no creds, 2=reflected/null no creds, 3=wildcard+creds, 4=reflected/null+creds
}

func observeCORS(res *stepResult, sentOrigin string) corsObs {
	acao := strings.TrimSpace(res.Header.Get("Access-Control-Allow-Origin"))
	creds := strings.EqualFold(strings.TrimSpace(res.Header.Get("Access-Control-Allow-Credentials")), "true")
	vary := strings.ToLower(strings.Join(res.Header.Values("Vary"), ", "))
	obs := corsObs{
		Status:       res.Status,
		ACAO:         acao,
		AllowCreds:   creds,
		AllowMethods: strings.TrimSpace(res.Header.Get("Access-Control-Allow-Methods")),
		AllowHeaders: strings.TrimSpace(res.Header.Get("Access-Control-Allow-Headers")),
		VaryOrigin:   strings.Contains(vary, "origin"),
	}
	reflected := acao != "" && strings.EqualFold(acao, sentOrigin)
	wildcard := acao == "*"
	switch {
	case reflected && creds:
		obs.Permissive = 4
	case wildcard && creds:
		obs.Permissive = 3
	case reflected:
		obs.Permissive = 2
	case wildcard:
		obs.Permissive = 1
	default:
		obs.Permissive = 0
	}
	return obs
}

func formatCORSObs(o corsObs) string {
	acao := o.ACAO
	if acao == "" {
		acao = "<none>"
	}
	return fmt.Sprintf("status=%d ACAO=%s ACAC=%t VaryOrigin=%t", o.Status, acao, o.AllowCreds, o.VaryOrigin)
}

func runCORS(ctx context.Context, cfg *CORSConfig, orig, port *targetRunner) (CheckResult, error) {
	if cfg == nil || cfg.Path == "" {
		return notCheckedResult(CheckCORS, "cors check requires path"), nil
	}
	method := cfg.Method
	if method == "" {
		method = http.MethodGet
	}
	untrusted := cfg.UntrustedOrigin
	if untrusted == "" {
		untrusted = "https://untrusted.invalid"
	}
	preflightMethod := cfg.PreflightMethod
	if preflightMethod == "" {
		preflightMethod = http.MethodPost
	}
	preflightHeaders := strings.Join(cfg.PreflightHeaders, ", ")
	if preflightHeaders == "" {
		preflightHeaders = "Authorization, Content-Type"
	}

	type corsProbe struct {
		name    string
		method  string
		origin  string
		headers map[string]string
		isNull  bool
	}
	probes := []corsProbe{
		{
			name:    "untrusted_origin_reflection",
			method:  method,
			origin:  untrusted,
			headers: map[string]string{"Origin": untrusted},
		},
		{
			name:    "null_origin",
			method:  method,
			origin:  "null",
			headers: map[string]string{"Origin": "null"},
			isNull:  true,
		},
		{
			name:   "untrusted_preflight",
			method: http.MethodOptions,
			origin: untrusted,
			headers: map[string]string{
				"Origin":                         untrusted,
				"Access-Control-Request-Method":  preflightMethod,
				"Access-Control-Request-Headers": preflightHeaders,
			},
		},
	}

	var findings []Finding
	for _, p := range probes {
		step := Step{Method: p.method, Path: cfg.Path, Identity: cfg.Identity}
		or, err := orig.doStep(ctx, step, p.headers, nil)
		if err != nil {
			if errors.Is(err, ErrNonLoopback) {
				return CheckResult{}, err
			}
			return notCheckedResult(CheckCORS, err.Error()), nil
		}
		pr, err := port.doStep(ctx, step, p.headers, nil)
		if err != nil {
			if errors.Is(err, ErrNonLoopback) {
				return CheckResult{}, err
			}
			return notCheckedResult(CheckCORS, err.Error()), nil
		}
		oo := observeCORS(or, p.origin)
		po := observeCORS(pr, p.origin)
		f := Finding{
			Check:    CheckCORS,
			Case:     p.name,
			Original: formatCORSObs(oo),
			Port:     formatCORSObs(po),
		}
		switch {
		case po.Permissive > oo.Permissive:
			f.Status = StatusRegression
			f.Summary = fmt.Sprintf("%s: port CORS policy is more permissive than original (port ACAO=%q ACAC=%t vs original ACAO=%q ACAC=%t)",
				p.name, po.ACAO, po.AllowCreds, oo.ACAO, oo.AllowCreds)
			f.GoFix = goFixCORS
		case po.Permissive < oo.Permissive:
			f.Status = StatusStricter
			f.Summary = fmt.Sprintf("%s: port CORS policy is stricter than original", p.name)
		case po.Permissive >= 2 || (p.isNull && po.Permissive >= 1):
			f.Status = StatusShared
			f.Summary = fmt.Sprintf("%s: both original and port accept untrusted/null origin (ACAO=%q ACAC=%t)", p.name, po.ACAO, po.AllowCreds)
			f.GoFix = goFixCORS
		default:
			f.Status = StatusPass
			f.Summary = fmt.Sprintf("%s: CORS headers match safely", p.name)
		}
		findings = append(findings, f)
	}
	return aggregateFindings(CheckCORS, findings, goFixCORS), nil
}

// --- 5. cache_isolation ---

const goFixCacheIsolation = `Prevent shared caching of authenticated responses and key any server-side cache by caller identity:
  w.Header().Set("Cache-Control", "private, no-store")
  w.Header().Add("Vary", "Authorization")
  w.Header().Add("Vary", "Cookie")
  // Never key in-memory response caches by URL path alone; include user/tenant ID.`

func cacheControlRank(cc string) int {
	low := strings.ToLower(cc)
	switch {
	case strings.Contains(low, "no-store"):
		return 3
	case strings.Contains(low, "private"):
		return 2
	case strings.Contains(low, "no-cache"):
		return 1
	default:
		return 0
	}
}

func hasAuthVary(header http.Header) bool {
	vary := strings.ToLower(strings.Join(header.Values("Vary"), ", "))
	return strings.Contains(vary, "authorization") || strings.Contains(vary, "cookie") || strings.Contains(vary, "*")
}

func runCacheIsolation(ctx context.Context, cfg *CacheIsolationConfig, orig, port *targetRunner) (CheckResult, error) {
	if cfg == nil || cfg.Path == "" || cfg.PrimaryIdentity == "" || cfg.SecondaryIdentity == "" {
		return notCheckedResult(CheckCacheIsolation, "cache_isolation requires path, primary_identity, and secondary_identity"), nil
	}
	method := cfg.Method
	if method == "" {
		method = http.MethodGet
	}

	stepA := Step{Method: method, Path: cfg.Path, Identity: cfg.PrimaryIdentity}
	stepB := Step{Method: method, Path: cfg.Path, Identity: cfg.SecondaryIdentity}

	origA, err := orig.doStep(ctx, stepA, nil, nil)
	if err != nil {
		if errors.Is(err, ErrNonLoopback) {
			return CheckResult{}, err
		}
		return notCheckedResult(CheckCacheIsolation, err.Error()), nil
	}
	portA, err := port.doStep(ctx, stepA, nil, nil)
	if err != nil {
		if errors.Is(err, ErrNonLoopback) {
			return CheckResult{}, err
		}
		return notCheckedResult(CheckCacheIsolation, err.Error()), nil
	}
	origB, err := orig.doStep(ctx, stepB, nil, nil)
	if err != nil {
		if errors.Is(err, ErrNonLoopback) {
			return CheckResult{}, err
		}
		return notCheckedResult(CheckCacheIsolation, err.Error()), nil
	}
	portB, err := port.doStep(ctx, stepB, nil, nil)
	if err != nil {
		if errors.Is(err, ErrNonLoopback) {
			return CheckResult{}, err
		}
		return notCheckedResult(CheckCacheIsolation, err.Error()), nil
	}

	var findings []Finding

	// 1. Cache-Control directives
	origCC := strings.TrimSpace(origA.Header.Get("Cache-Control"))
	portCC := strings.TrimSpace(portA.Header.Get("Cache-Control"))
	orank := cacheControlRank(origCC)
	prank := cacheControlRank(portCC)
	fCC := Finding{
		Check:    CheckCacheIsolation,
		Case:     "cache_control",
		Original: fmt.Sprintf("Cache-Control=%q", origCC),
		Port:     fmt.Sprintf("Cache-Control=%q", portCC),
	}
	switch {
	case prank < orank:
		fCC.Status = StatusRegression
		fCC.Summary = fmt.Sprintf("port weakened Cache-Control from %q to %q on private endpoint", origCC, portCC)
		fCC.GoFix = goFixCacheIsolation
	case prank > orank:
		fCC.Status = StatusStricter
		fCC.Summary = fmt.Sprintf("port strengthened Cache-Control from %q to %q", origCC, portCC)
	case orank < 2 && prank < 2:
		fCC.Status = StatusShared
		fCC.Summary = fmt.Sprintf("both builds omit private/no-store Cache-Control (%q vs %q)", origCC, portCC)
		fCC.GoFix = goFixCacheIsolation
	default:
		fCC.Status = StatusPass
		fCC.Summary = "Cache-Control preserves private/no-store isolation"
	}
	findings = append(findings, fCC)

	// 2. Vary header
	origVary := hasAuthVary(origA.Header)
	portVary := hasAuthVary(portA.Header)
	fVary := Finding{
		Check:    CheckCacheIsolation,
		Case:     "vary_header",
		Original: fmt.Sprintf("Vary=%q auth_vary=%t", strings.Join(origA.Header.Values("Vary"), ", "), origVary),
		Port:     fmt.Sprintf("Vary=%q auth_vary=%t", strings.Join(portA.Header.Values("Vary"), ", "), portVary),
	}
	switch {
	case origVary && !portVary:
		fVary.Status = StatusRegression
		fVary.Summary = "port dropped Authorization/Cookie from Vary header"
		fVary.GoFix = goFixCacheIsolation
	case !origVary && portVary:
		fVary.Status = StatusStricter
		fVary.Summary = "port added Authorization/Cookie to Vary header"
	default:
		fVary.Status = StatusPass
		fVary.Summary = "Vary header behavior matches"
	}
	findings = append(findings, fVary)

	// 3. Cross-identity body hash isolation
	origDistinct := origA.BodyHash != origB.BodyHash || origA.Status != origB.Status
	portSame := isSuccessStatus(portA.Status) && isSuccessStatus(portB.Status) && portA.BodyHash == portB.BodyHash
	fIso := Finding{
		Check:    CheckCacheIsolation,
		Case:     "cross_identity_isolation",
		Original: fmt.Sprintf("idA=(status=%d hash=%s) idB=(status=%d hash=%s)", origA.Status, shortHash(origA.BodyHash), origB.Status, shortHash(origB.BodyHash)),
		Port:     fmt.Sprintf("idA=(status=%d hash=%s) idB=(status=%d hash=%s)", portA.Status, shortHash(portA.BodyHash), portB.Status, shortHash(portB.BodyHash)),
	}
	switch {
	case origDistinct && portSame:
		fIso.Status = StatusRegression
		fIso.Summary = "port returned identical response hash across two distinct identities (private cache leak)"
		fIso.GoFix = goFixCacheIsolation
	case !origDistinct && !portSame:
		fIso.Status = StatusStricter
		fIso.Summary = "port isolated responses across identities while original returned identical hashes"
	case !origDistinct && portSame:
		fIso.Status = StatusShared
		fIso.Summary = "both original and port returned identical response hashes across distinct identities"
		fIso.GoFix = goFixCacheIsolation
	default:
		fIso.Status = StatusPass
		fIso.Summary = "distinct identities receive isolated responses on both builds"
	}
	findings = append(findings, fIso)

	return aggregateFindings(CheckCacheIsolation, findings, goFixCacheIsolation), nil
}

// --- 6. data_deletion ---

const goFixDataDeletion = `Delete the record (or mark it deleted and filter it out of every read/list query) before returning 2xx:
  if err := store.Delete(r.Context(), id); err != nil {
      http.Error(w, "delete failed", http.StatusInternalServerError)
      return
  }
  w.WriteHeader(http.StatusNoContent)`

func runDataDeletion(ctx context.Context, cfg *DataDeletionConfig, orig, port *targetRunner) (CheckResult, error) {
	if cfg == nil || cfg.ReadProbe.Path == "" || cfg.DeleteStep.Path == "" {
		return notCheckedResult(CheckDataDeletion, "data_deletion requires read_probe and delete_step"), nil
	}
	if err := runSetupSteps(ctx, cfg.Setup, orig, port); err != nil {
		if errors.Is(err, ErrNonLoopback) {
			return CheckResult{}, err
		}
		return notCheckedResult(CheckDataDeletion, err.Error()), nil
	}

	origBefore, err := orig.doProbe(ctx, cfg.ReadProbe)
	if err != nil {
		if errors.Is(err, ErrNonLoopback) {
			return CheckResult{}, err
		}
		return notCheckedResult(CheckDataDeletion, err.Error()), nil
	}
	portBefore, err := port.doProbe(ctx, cfg.ReadProbe)
	if err != nil {
		if errors.Is(err, ErrNonLoopback) {
			return CheckResult{}, err
		}
		return notCheckedResult(CheckDataDeletion, err.Error()), nil
	}
	if !isSuccessStatus(origBefore.Status) || !isSuccessStatus(portBefore.Status) {
		return notCheckedResult(CheckDataDeletion, fmt.Sprintf("pre-delete read probe did not succeed (original=%d port=%d)", origBefore.Status, portBefore.Status)), nil
	}

	origDel, err := orig.doStep(ctx, cfg.DeleteStep, nil, nil)
	if err != nil {
		if errors.Is(err, ErrNonLoopback) {
			return CheckResult{}, err
		}
		return notCheckedResult(CheckDataDeletion, err.Error()), nil
	}
	portDel, err := port.doStep(ctx, cfg.DeleteStep, nil, nil)
	if err != nil {
		if errors.Is(err, ErrNonLoopback) {
			return CheckResult{}, err
		}
		return notCheckedResult(CheckDataDeletion, err.Error()), nil
	}

	origAfter, err := orig.doProbe(ctx, cfg.ReadProbe)
	if err != nil {
		if errors.Is(err, ErrNonLoopback) {
			return CheckResult{}, err
		}
		return notCheckedResult(CheckDataDeletion, err.Error()), nil
	}
	portAfter, err := port.doProbe(ctx, cfg.ReadProbe)
	if err != nil {
		if errors.Is(err, ErrNonLoopback) {
			return CheckResult{}, err
		}
		return notCheckedResult(CheckDataDeletion, err.Error()), nil
	}

	origGone := origAfter.Status == http.StatusNotFound || origAfter.Status == http.StatusGone
	portGone := portAfter.Status == http.StatusNotFound || portAfter.Status == http.StatusGone

	f := Finding{
		Check:    CheckDataDeletion,
		Case:     "post_delete_read",
		Original: fmt.Sprintf("pre=%d delete=%d post=%d hash=%s->%s", origBefore.Status, origDel.Status, origAfter.Status, shortHash(origBefore.BodyHash), shortHash(origAfter.BodyHash)),
		Port:     fmt.Sprintf("pre=%d delete=%d post=%d hash=%s->%s", portBefore.Status, portDel.Status, portAfter.Status, shortHash(portBefore.BodyHash), shortHash(portAfter.BodyHash)),
	}
	switch {
	case origGone && !portGone:
		f.Status = StatusRegression
		f.Summary = fmt.Sprintf("resource remained readable on port after delete (status=%d) while original returned %d", portAfter.Status, origAfter.Status)
		f.GoFix = goFixDataDeletion
	case !origGone && portGone:
		f.Status = StatusStricter
		f.Summary = fmt.Sprintf("port removed resource (%d) while original still returned %d", portAfter.Status, origAfter.Status)
	case !origGone && !portGone:
		f.Status = StatusShared
		f.Summary = fmt.Sprintf("both original (%d) and port (%d) kept resource readable after delete", origAfter.Status, portAfter.Status)
		f.GoFix = goFixDataDeletion
	default:
		f.Status = StatusPass
		f.Summary = "deleted resource is gone on both original and port"
	}
	return aggregateFindings(CheckDataDeletion, []Finding{f}, goFixDataDeletion), nil
}

// --- 7. replay_protection ---

const goFixReplayProtection = `Persist seen idempotency keys and webhook nonces atomically before executing side effects:
  if _, loaded := seenKeys.LoadOrStore(key, time.Now()); loaded {
      http.Error(w, "duplicate request", http.StatusConflict) // or return cached idempotent response
      return
  }`

func runReplayProtection(ctx context.Context, cfg *ReplayProtectionConfig, orig, port *targetRunner) (CheckResult, error) {
	if cfg == nil || len(cfg.Cases) == 0 {
		return notCheckedResult(CheckReplayProtection, "replay_protection requires at least one case"), nil
	}
	if err := runSetupSteps(ctx, cfg.Setup, orig, port); err != nil {
		if errors.Is(err, ErrNonLoopback) {
			return CheckResult{}, err
		}
		return notCheckedResult(CheckReplayProtection, err.Error()), nil
	}

	var findings []Finding
	for _, c := range cfg.Cases {
		caseName := c.Name
		if caseName == "" {
			caseName = c.Kind
		}
		kind := strings.ToLower(strings.TrimSpace(c.Kind))
		if kind == "" {
			kind = "webhook_nonce"
		}

		var origP0, origP1, origP2 ProbeSnapshot
		var portP0, portP1, portP2 ProbeSnapshot
		hasProbe := c.StateProbe != nil

		if hasProbe {
			var err error
			if origP0, err = orig.doProbe(ctx, *c.StateProbe); err != nil {
				if errors.Is(err, ErrNonLoopback) {
					return CheckResult{}, err
				}
				findings = append(findings, Finding{Check: CheckReplayProtection, Case: caseName, Status: StatusNotChecked, Summary: err.Error()})
				continue
			}
			if portP0, err = port.doProbe(ctx, *c.StateProbe); err != nil {
				if errors.Is(err, ErrNonLoopback) {
					return CheckResult{}, err
				}
				findings = append(findings, Finding{Check: CheckReplayProtection, Case: caseName, Status: StatusNotChecked, Summary: err.Error()})
				continue
			}
		}

		orig1, err := orig.doStep(ctx, c.Step, nil, nil)
		if err != nil {
			if errors.Is(err, ErrNonLoopback) {
				return CheckResult{}, err
			}
			findings = append(findings, Finding{Check: CheckReplayProtection, Case: caseName, Status: StatusNotChecked, Summary: err.Error()})
			continue
		}
		port1, err := port.doStep(ctx, c.Step, nil, nil)
		if err != nil {
			if errors.Is(err, ErrNonLoopback) {
				return CheckResult{}, err
			}
			findings = append(findings, Finding{Check: CheckReplayProtection, Case: caseName, Status: StatusNotChecked, Summary: err.Error()})
			continue
		}

		if hasProbe {
			origP1, err = orig.doProbe(ctx, *c.StateProbe)
			if err != nil {
				if errors.Is(err, ErrNonLoopback) {
					return CheckResult{}, err
				}
				findings = append(findings, Finding{Check: CheckReplayProtection, Case: caseName, Status: StatusNotChecked, Summary: err.Error()})
				continue
			}
			portP1, err = port.doProbe(ctx, *c.StateProbe)
			if err != nil {
				if errors.Is(err, ErrNonLoopback) {
					return CheckResult{}, err
				}
				findings = append(findings, Finding{Check: CheckReplayProtection, Case: caseName, Status: StatusNotChecked, Summary: err.Error()})
				continue
			}
		}

		// Replay the exact same step with identical idempotency key / nonce.
		orig2, err := orig.doStep(ctx, c.Step, nil, nil)
		if err != nil {
			if errors.Is(err, ErrNonLoopback) {
				return CheckResult{}, err
			}
			findings = append(findings, Finding{Check: CheckReplayProtection, Case: caseName, Status: StatusNotChecked, Summary: err.Error()})
			continue
		}
		port2, err := port.doStep(ctx, c.Step, nil, nil)
		if err != nil {
			if errors.Is(err, ErrNonLoopback) {
				return CheckResult{}, err
			}
			findings = append(findings, Finding{Check: CheckReplayProtection, Case: caseName, Status: StatusNotChecked, Summary: err.Error()})
			continue
		}

		if hasProbe {
			origP2, err = orig.doProbe(ctx, *c.StateProbe)
			if err != nil {
				if errors.Is(err, ErrNonLoopback) {
					return CheckResult{}, err
				}
				findings = append(findings, Finding{Check: CheckReplayProtection, Case: caseName, Status: StatusNotChecked, Summary: err.Error()})
				continue
			}
			portP2, err = port.doProbe(ctx, *c.StateProbe)
			if err != nil {
				if errors.Is(err, ErrNonLoopback) {
					return CheckResult{}, err
				}
				findings = append(findings, Finding{Check: CheckReplayProtection, Case: caseName, Status: StatusNotChecked, Summary: err.Error()})
				continue
			}
		}

		if !isSuccessStatus(orig1.Status) {
			findings = append(findings, Finding{
				Check:    CheckReplayProtection,
				Case:     caseName,
				Status:   StatusNotChecked,
				Summary:  fmt.Sprintf("initial delivery did not succeed on original (status=%d)", orig1.Status),
				Original: fmt.Sprintf("first=%d second=%d", orig1.Status, orig2.Status),
				Port:     fmt.Sprintf("first=%d second=%d", port1.Status, port2.Status),
			})
			continue
		}

		var origProtected, portProtected bool
		var origDesc, portDesc string
		if kind == "idempotency" && hasProbe {
			origSecondMutated := snapshotChanged(origP1, origP2)
			portSecondMutated := snapshotChanged(portP1, portP2)
			origProtected = !origSecondMutated
			portProtected = !portSecondMutated
			origDesc = fmt.Sprintf("first=%d second=%d state_changed_on_first=%t state_changed_on_replay=%t", orig1.Status, orig2.Status, snapshotChanged(origP0, origP1), origSecondMutated)
			portDesc = fmt.Sprintf("first=%d second=%d state_changed_on_first=%t state_changed_on_replay=%t", port1.Status, port2.Status, snapshotChanged(portP0, portP1), portSecondMutated)
		} else {
			origRejected := orig2.Status >= 400 && orig2.Status < 500
			portRejected := port2.Status >= 400 && port2.Status < 500
			origProtected = origRejected
			portProtected = portRejected
			if hasProbe {
				origSecondMutated := snapshotChanged(origP1, origP2)
				portSecondMutated := snapshotChanged(portP1, portP2)
				origProtected = origRejected && !origSecondMutated
				portProtected = portRejected && !portSecondMutated
				origDesc = fmt.Sprintf("first=%d replay=%d state_changed_on_replay=%t", orig1.Status, orig2.Status, origSecondMutated)
				portDesc = fmt.Sprintf("first=%d replay=%d state_changed_on_replay=%t", port1.Status, port2.Status, portSecondMutated)
			} else {
				origDesc = fmt.Sprintf("first=%d replay=%d", orig1.Status, orig2.Status)
				portDesc = fmt.Sprintf("first=%d replay=%d", port1.Status, port2.Status)
			}
		}

		f := Finding{
			Check:    CheckReplayProtection,
			Case:     caseName,
			Original: origDesc,
			Port:     portDesc,
		}
		switch {
		case origProtected && !portProtected:
			f.Status = StatusRegression
			f.Summary = fmt.Sprintf("%s: port did not prevent replay (original protected, port re-applied or accepted replay)", caseName)
			f.GoFix = goFixReplayProtection
		case !origProtected && portProtected:
			f.Status = StatusStricter
			f.Summary = fmt.Sprintf("%s: port prevented replay while original allowed it", caseName)
		case !origProtected && !portProtected:
			f.Status = StatusShared
			f.Summary = fmt.Sprintf("%s: both original and port accepted replay without protection", caseName)
			f.GoFix = goFixReplayProtection
		default:
			f.Status = StatusPass
			f.Summary = fmt.Sprintf("%s: replay protection matches original", caseName)
		}
		findings = append(findings, f)
	}
	return aggregateFindings(CheckReplayProtection, findings, goFixReplayProtection), nil
}

// --- 8. rate_limits ---

const goFixRateLimits = `Apply a per-client rate limiter middleware and return 429 with a Retry-After header:
  if !limiter.Allow(clientKey(r)) {
      w.Header().Set("Retry-After", "60")
      http.Error(w, "too many requests", http.StatusTooManyRequests)
      return
  }`

type rateLimitObs struct {
	Sent       int
	Hit429At   int // 1-based request number, 0 if never hit
	RetryAfter bool
	LastStatus int
}

func probeRateLimit(ctx context.Context, runner *targetRunner, step Step, maxReq int) (rateLimitObs, error) {
	obs := rateLimitObs{}
	for i := 1; i <= maxReq; i++ {
		res, err := runner.doStep(ctx, step, nil, nil)
		if err != nil {
			return obs, err
		}
		obs.Sent = i
		obs.LastStatus = res.Status
		if res.Status == http.StatusTooManyRequests {
			obs.Hit429At = i
			ra := strings.TrimSpace(res.Header.Get("Retry-After"))
			if ra != "" {
				if n, err := strconv.Atoi(ra); err == nil && n >= 0 {
					obs.RetryAfter = true
				} else if _, err := http.ParseTime(ra); err == nil {
					obs.RetryAfter = true
				}
			}
			break
		}
	}
	return obs, nil
}

func runRateLimits(ctx context.Context, cfg *RateLimitsConfig, orig, port *targetRunner) (CheckResult, error) {
	if cfg == nil || cfg.Step.Path == "" {
		return notCheckedResult(CheckRateLimits, "rate_limits requires a target step"), nil
	}
	maxReq := cfg.MaxRequests
	if maxReq <= 0 {
		maxReq = defaultRateLimitRequests
	}
	if maxReq > maxRateLimitRequests {
		maxReq = maxRateLimitRequests
	}
	tol := cfg.ThresholdTolerance
	if tol < 0 {
		tol = 0
	}

	origObs, err := probeRateLimit(ctx, orig, cfg.Step, maxReq)
	if err != nil {
		if errors.Is(err, ErrNonLoopback) {
			return CheckResult{}, err
		}
		return notCheckedResult(CheckRateLimits, err.Error()), nil
	}
	portObs, err := probeRateLimit(ctx, port, cfg.Step, maxReq)
	if err != nil {
		if errors.Is(err, ErrNonLoopback) {
			return CheckResult{}, err
		}
		return notCheckedResult(CheckRateLimits, err.Error()), nil
	}

	origDesc := fmt.Sprintf("sent=%d first_429_at=%d retry_after=%t last_status=%d", origObs.Sent, origObs.Hit429At, origObs.RetryAfter, origObs.LastStatus)
	portDesc := fmt.Sprintf("sent=%d first_429_at=%d retry_after=%t last_status=%d", portObs.Sent, portObs.Hit429At, portObs.RetryAfter, portObs.LastStatus)

	var findings []Finding

	// Threshold comparison
	fThresh := Finding{Check: CheckRateLimits, Case: "threshold", Original: origDesc, Port: portDesc}
	switch {
	case origObs.Hit429At > 0 && portObs.Hit429At == 0:
		fThresh.Status = StatusRegression
		fThresh.Summary = fmt.Sprintf("original rate-limited at request #%d, port never returned 429 within %d requests", origObs.Hit429At, maxReq)
		fThresh.GoFix = goFixRateLimits
	case origObs.Hit429At == 0 && portObs.Hit429At > 0:
		fThresh.Status = StatusStricter
		fThresh.Summary = fmt.Sprintf("port rate-limited at request #%d while original did not within %d requests", portObs.Hit429At, maxReq)
	case origObs.Hit429At == 0 && portObs.Hit429At == 0:
		fThresh.Status = StatusShared
		fThresh.Summary = fmt.Sprintf("neither build returned 429 within %d requests", maxReq)
		fThresh.GoFix = goFixRateLimits
	case portObs.Hit429At > origObs.Hit429At+tol:
		fThresh.Status = StatusRegression
		fThresh.Summary = fmt.Sprintf("port rate-limit threshold is looser (#%d vs original #%d, tolerance=%d)", portObs.Hit429At, origObs.Hit429At, tol)
		fThresh.GoFix = goFixRateLimits
	case portObs.Hit429At < origObs.Hit429At-tol:
		fThresh.Status = StatusStricter
		fThresh.Summary = fmt.Sprintf("port rate-limit threshold is stricter (#%d vs original #%d)", portObs.Hit429At, origObs.Hit429At)
	default:
		fThresh.Status = StatusPass
		fThresh.Summary = fmt.Sprintf("rate-limit threshold matches (#%d vs #%d)", origObs.Hit429At, portObs.Hit429At)
	}
	findings = append(findings, fThresh)

	// Retry-After comparison when both hit 429
	if origObs.Hit429At > 0 && portObs.Hit429At > 0 {
		fRA := Finding{Check: CheckRateLimits, Case: "retry_after", Original: fmt.Sprintf("retry_after=%t", origObs.RetryAfter), Port: fmt.Sprintf("retry_after=%t", portObs.RetryAfter)}
		switch {
		case origObs.RetryAfter && !portObs.RetryAfter:
			fRA.Status = StatusRegression
			fRA.Summary = "port returned 429 without a valid Retry-After header while original sent Retry-After"
			fRA.GoFix = goFixRateLimits
		case !origObs.RetryAfter && portObs.RetryAfter:
			fRA.Status = StatusStricter
			fRA.Summary = "port added Retry-After header on 429 while original omitted it"
		case !origObs.RetryAfter && !portObs.RetryAfter:
			fRA.Status = StatusShared
			fRA.Summary = "both original and port omitted Retry-After on 429"
			fRA.GoFix = goFixRateLimits
		default:
			fRA.Status = StatusPass
			fRA.Summary = "both builds include valid Retry-After header on 429"
		}
		findings = append(findings, fRA)
	}

	return aggregateFindings(CheckRateLimits, findings, goFixRateLimits), nil
}

// --- 9. audit_trail ---

const goFixAuditTrail = `Record structured audit events (actor, action, target, timestamp) in an append-only sink for every security-sensitive action:
  auditSink.Record(AuditEvent{
      Actor:     caller.ID,
      Action:    "role.update",
      Target:    req.User,
      Timestamp: time.Now().UTC(),
  })`

type auditState struct {
	Count  int
	Hash   string
	Fields []string
}

func readAuditState(ctx context.Context, runner *targetRunner, probe *Probe, logPath string) (auditState, error) {
	if probe != nil {
		snap, err := runner.doProbe(ctx, *probe)
		if err != nil {
			return auditState{}, err
		}
		if !isSuccessStatus(snap.Status) {
			return auditState{}, &MissingPrereqError{Reason: fmt.Sprintf("%s audit probe returned status %d", runner.name, snap.Status)}
		}
		cnt := 0
		if snap.ItemCount != nil {
			cnt = *snap.ItemCount
		}
		fields := snap.ItemFields
		if len(fields) == 0 {
			fields = snap.Fields
		}
		return auditState{Count: cnt, Hash: snap.BodyHash, Fields: fields}, nil
	}
	if logPath == "" {
		return auditState{}, &MissingPrereqError{Reason: "audit_trail requires either audit_probe or original_log_file/port_log_file"}
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		return auditState{}, &MissingPrereqError{Reason: fmt.Sprintf("read audit log %q: %v", logPath, err)}
	}
	lines := splitNonEmptyLines(data)
	var fields []string
	if len(lines) > 0 {
		var obj map[string]any
		if json.Unmarshal(lines[len(lines)-1], &obj) == nil {
			for k := range obj {
				fields = append(fields, k)
			}
			sort.Strings(fields)
		}
	}
	return auditState{Count: len(lines), Hash: fmt.Sprintf("lines:%d", len(lines)), Fields: fields}, nil
}

func splitNonEmptyLines(data []byte) [][]byte {
	var out [][]byte
	for _, line := range bytes.Split(data, []byte("\n")) {
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			out = append(out, trimmed)
		}
	}
	return out
}

func missingFields(have, required []string) []string {
	set := make(map[string]bool, len(have))
	for _, h := range have {
		set[strings.ToLower(h)] = true
	}
	var miss []string
	for _, req := range required {
		if !set[strings.ToLower(req)] {
			miss = append(miss, req)
		}
	}
	sort.Strings(miss)
	return miss
}

func runAuditTrail(ctx context.Context, cfg *AuditTrailConfig, orig, port *targetRunner) (CheckResult, error) {
	if cfg == nil || cfg.Action.Path == "" {
		return notCheckedResult(CheckAuditTrail, "audit_trail requires an action step"), nil
	}
	if cfg.AuditProbe == nil && (cfg.OriginalLogFile == "" || cfg.PortLogFile == "") {
		return notCheckedResult(CheckAuditTrail, "audit_trail requires audit_probe or both original_log_file and port_log_file"), nil
	}
	if err := runSetupSteps(ctx, cfg.Setup, orig, port); err != nil {
		if errors.Is(err, ErrNonLoopback) {
			return CheckResult{}, err
		}
		return notCheckedResult(CheckAuditTrail, err.Error()), nil
	}

	origBefore, err := readAuditState(ctx, orig, cfg.AuditProbe, cfg.OriginalLogFile)
	if err != nil {
		if errors.Is(err, ErrNonLoopback) {
			return CheckResult{}, err
		}
		return notCheckedResult(CheckAuditTrail, err.Error()), nil
	}
	portBefore, err := readAuditState(ctx, port, cfg.AuditProbe, cfg.PortLogFile)
	if err != nil {
		if errors.Is(err, ErrNonLoopback) {
			return CheckResult{}, err
		}
		return notCheckedResult(CheckAuditTrail, err.Error()), nil
	}

	origAct, err := orig.doStep(ctx, cfg.Action, nil, nil)
	if err != nil {
		if errors.Is(err, ErrNonLoopback) {
			return CheckResult{}, err
		}
		return notCheckedResult(CheckAuditTrail, err.Error()), nil
	}
	portAct, err := port.doStep(ctx, cfg.Action, nil, nil)
	if err != nil {
		if errors.Is(err, ErrNonLoopback) {
			return CheckResult{}, err
		}
		return notCheckedResult(CheckAuditTrail, err.Error()), nil
	}

	origAfter, err := readAuditState(ctx, orig, cfg.AuditProbe, cfg.OriginalLogFile)
	if err != nil {
		if errors.Is(err, ErrNonLoopback) {
			return CheckResult{}, err
		}
		return notCheckedResult(CheckAuditTrail, err.Error()), nil
	}
	portAfter, err := readAuditState(ctx, port, cfg.AuditProbe, cfg.PortLogFile)
	if err != nil {
		if errors.Is(err, ErrNonLoopback) {
			return CheckResult{}, err
		}
		return notCheckedResult(CheckAuditTrail, err.Error()), nil
	}

	origRecorded := origAfter.Count > origBefore.Count || origAfter.Hash != origBefore.Hash
	portRecorded := portAfter.Count > portBefore.Count || portAfter.Hash != portBefore.Hash

	var findings []Finding

	// 1. Entry emitted
	fEmit := Finding{
		Check:    CheckAuditTrail,
		Case:     "event_recorded",
		Original: fmt.Sprintf("action_status=%d audit_count=%d->%d", origAct.Status, origBefore.Count, origAfter.Count),
		Port:     fmt.Sprintf("action_status=%d audit_count=%d->%d", portAct.Status, portBefore.Count, portAfter.Count),
	}
	switch {
	case origRecorded && !portRecorded:
		fEmit.Status = StatusRegression
		fEmit.Summary = "original recorded an audit entry for the sensitive action, port did not"
		fEmit.GoFix = goFixAuditTrail
	case !origRecorded && portRecorded:
		fEmit.Status = StatusStricter
		fEmit.Summary = "port recorded an audit entry while original did not"
	case !origRecorded && !portRecorded:
		fEmit.Status = StatusShared
		fEmit.Summary = "neither original nor port recorded an audit entry for the action"
		fEmit.GoFix = goFixAuditTrail
	default:
		fEmit.Status = StatusPass
		fEmit.Summary = "both builds recorded an audit entry"
	}
	findings = append(findings, fEmit)

	// 2. Required field names (never values!)
	if len(cfg.RequiredFields) > 0 && (origRecorded || portRecorded) {
		origMiss := missingFields(origAfter.Fields, cfg.RequiredFields)
		portMiss := missingFields(portAfter.Fields, cfg.RequiredFields)
		fFields := Finding{
			Check:    CheckAuditTrail,
			Case:     "required_fields",
			Original: fmt.Sprintf("fields=%v missing=%v", origAfter.Fields, origMiss),
			Port:     fmt.Sprintf("fields=%v missing=%v", portAfter.Fields, portMiss),
		}
		switch {
		case len(origMiss) < len(portMiss):
			fFields.Status = StatusRegression
			fFields.Summary = fmt.Sprintf("port audit entry missing required field(s): %s", strings.Join(portMiss, ", "))
			fFields.GoFix = goFixAuditTrail
		case len(portMiss) < len(origMiss):
			fFields.Status = StatusStricter
			fFields.Summary = "port audit entry includes more required fields than original"
		case len(portMiss) > 0:
			fFields.Status = StatusShared
			fFields.Summary = fmt.Sprintf("both builds omit required audit field(s): %s", strings.Join(portMiss, ", "))
			fFields.GoFix = goFixAuditTrail
		default:
			fFields.Status = StatusPass
			fFields.Summary = "audit entries include all required field names"
		}
		findings = append(findings, fFields)
	}

	return aggregateFindings(CheckAuditTrail, findings, goFixAuditTrail), nil
}
