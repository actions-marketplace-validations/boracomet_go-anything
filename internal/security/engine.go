package security

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// RunPlan executes every enabled check in plan against the loopback original and port builds.
func RunPlan(ctx context.Context, plan *Plan, opts RunOptions) (*Report, error) {
	if plan == nil {
		return nil, errors.New("plan is nil")
	}
	enabled := plan.EnabledChecks()
	if len(enabled) == 0 {
		return nil, errors.New("plan enables no security checks")
	}

	var origURL, portURL *url.URL
	var err error
	if opts.OriginalURL != "" {
		origURL, err = ValidateLoopbackURL(opts.OriginalURL)
		if err != nil {
			return nil, fmt.Errorf("--original: %w", err)
		}
	}
	if opts.PortURL != "" {
		portURL, err = ValidateLoopbackURL(opts.PortURL)
		if err != nil {
			return nil, fmt.Errorf("--port: %w", err)
		}
	}
	if plan.NeedsHTTP() {
		if origURL == nil {
			return nil, errors.New("--original loopback URL is required for HTTP security checks")
		}
		if portURL == nil {
			return nil, errors.New("--port loopback URL is required for HTTP security checks")
		}
	}

	timeout := opts.Timeout
	if timeout <= 0 {
		if plan.TimeoutSecs > 0 {
			timeout = time.Duration(plan.TimeoutSecs) * time.Second
		} else {
			timeout = 10 * time.Second
		}
	}

	report := &Report{
		Schema:      ReportSchema,
		Warning:     StateWarning,
		Strict:      opts.Strict,
		OriginalURL: SafeDisplayURL(opts.OriginalURL),
		PortURL:     SafeDisplayURL(opts.PortURL),
		Checks:      make([]CheckResult, 0, len(enabled)),
	}

	for _, id := range enabled {
		var origRunner, portRunner *targetRunner
		if origURL != nil && portURL != nil {
			nonce := newRunNonce()
			origRunner = newTargetRunner("original", origURL, timeout, plan.Identities, opts.LookupEnv, nonce)
			portRunner = newTargetRunner("port", portURL, timeout, plan.Identities, opts.LookupEnv, nonce)
		}
		res, err := runSingleCheck(ctx, id, plan, origRunner, portRunner, opts)
		if err != nil {
			// Hard safety errors (e.g. redirect off loopback) refuse the whole run immediately.
			if errors.Is(err, ErrNonLoopback) {
				return nil, err
			}
			res = notCheckedResult(id, err.Error())
		}
		report.Checks = append(report.Checks, res)
		report.Summary.Total++
		switch res.Status {
		case StatusPass:
			report.Summary.Pass++
		case StatusRegression:
			report.Summary.Regression++
		case StatusStricter:
			report.Summary.Stricter++
		case StatusShared:
			report.Summary.Shared++
		default:
			report.Summary.NotChecked++
		}
	}

	report.HasFailure = report.Summary.Regression > 0 || (opts.Strict && report.Summary.Stricter > 0)
	report.Passed = !report.HasFailure && report.Summary.NotChecked == 0 && report.Summary.Shared == 0 && report.Summary.Total > 0
	return report, nil
}

func runSingleCheck(ctx context.Context, id CheckID, plan *Plan, orig, port *targetRunner, opts RunOptions) (CheckResult, error) {
	switch id {
	case CheckAccessControl:
		return runAccessControl(ctx, plan.AccessControl, orig, port)
	case CheckSessionLifecycle:
		return runSessionLifecycle(ctx, plan.SessionLifecycle, orig, port)
	case CheckCookieAttributes:
		return runCookieAttributes(ctx, plan.CookieAttributes, orig, port)
	case CheckCORS:
		return runCORS(ctx, plan.CORS, orig, port)
	case CheckCacheIsolation:
		return runCacheIsolation(ctx, plan.CacheIsolation, orig, port)
	case CheckDataDeletion:
		return runDataDeletion(ctx, plan.DataDeletion, orig, port)
	case CheckReplayProtection:
		return runReplayProtection(ctx, plan.ReplayProtection, orig, port)
	case CheckRateLimits:
		return runRateLimits(ctx, plan.RateLimits, orig, port)
	case CheckLogRedaction:
		return runLogRedaction(ctx, plan.LogRedaction, orig, port, opts.LookupEnv)
	case CheckAuditTrail:
		return runAuditTrail(ctx, plan.AuditTrail, orig, port)
	case CheckReleaseIntegrity:
		return runReleaseIntegrity(plan.ReleaseIntegrity)
	default:
		return notCheckedResult(id, fmt.Sprintf("unknown check %q", id)), nil
	}
}

func notCheckedResult(id CheckID, reason string) CheckResult {
	title := string(id)
	if m, ok := LookupCheck(string(id)); ok {
		title = m.Title
	}
	return CheckResult{
		ID:      id,
		Title:   title,
		Status:  StatusNotChecked,
		Summary: reason,
	}
}

// aggregateFindings collapses sub-findings into a single CheckResult.
// Priority: regression > not_checked > stricter > shared > pass.
func aggregateFindings(id CheckID, findings []Finding, defaultFix string) CheckResult {
	title := string(id)
	if m, ok := LookupCheck(string(id)); ok {
		title = m.Title
	}
	if len(findings) == 0 {
		return notCheckedResult(id, "no cases configured")
	}
	overall := StatusPass
	var firstIssue *Finding
	rank := func(s Status) int {
		switch s {
		case StatusRegression:
			return 5
		case StatusNotChecked:
			return 4
		case StatusStricter:
			return 3
		case StatusShared:
			return 2
		default:
			return 1
		}
	}
	for i := range findings {
		f := &findings[i]
		if rank(f.Status) > rank(overall) {
			overall = f.Status
			firstIssue = f
		} else if firstIssue == nil && f.Status != StatusPass {
			firstIssue = f
		}
	}

	res := CheckResult{
		ID:       id,
		Title:    title,
		Status:   overall,
		Findings: findings,
	}
	if firstIssue != nil {
		res.Summary = firstIssue.Summary
		res.Original = firstIssue.Original
		res.Port = firstIssue.Port
		res.GoFix = firstIssue.GoFix
		if res.GoFix == "" && (overall == StatusRegression || overall == StatusShared) {
			res.GoFix = defaultFix
		}
	} else {
		var origParts, portParts []string
		for _, f := range findings {
			if f.Original != "" {
				origParts = append(origParts, fmt.Sprintf("%s: %s", f.Case, f.Original))
			}
			if f.Port != "" {
				portParts = append(portParts, fmt.Sprintf("%s: %s", f.Case, f.Port))
			}
		}
		res.Summary = fmt.Sprintf("all %d case(s) match original security behavior", len(findings))
		res.Original = strings.Join(origParts, "; ")
		res.Port = strings.Join(portParts, "; ")
	}
	return res
}
