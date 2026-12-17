package security

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// deadLoopbackURL opens and immediately closes a loopback listener to obtain a
// guaranteed-unreachable local port for "unreachable -> not_checked" tests.
func deadLoopbackURL(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return "http://" + addr
}

func TestAllChecksTable(t *testing.T) {
	ctx := context.Background()
	for _, id := range AllChecks {
		id := id
		t.Run(string(id), func(t *testing.T) {
			t.Run("broken_refused", func(t *testing.T) {
				h, err := buildDemoHarness(id, modeOriginal, modeBroken)
				if err != nil {
					t.Fatal(err)
				}
				defer h.cleanup()

				rep, err := RunPlan(ctx, h.plan, RunOptions{
					OriginalURL: h.origURL,
					PortURL:     h.portURL,
					Timeout:     5 * time.Second,
					LookupEnv:   mapLookup(h.env),
				})
				if err != nil {
					t.Fatalf("RunPlan error: %v", err)
				}
				if !rep.HasFailure || rep.Passed {
					t.Fatalf("expected regression failure, got passed=%t hasFailure=%t summary=%+v", rep.Passed, rep.HasFailure, rep.Summary)
				}
				got := rep.Checks[0]
				if got.Status != StatusRegression {
					t.Fatalf("expected status %q, got %q (%s)", StatusRegression, got.Status, got.Summary)
				}
				if got.Original == "" || got.Port == "" {
					t.Fatalf("expected both original and port observations, got orig=%q port=%q", got.Original, got.Port)
				}
				if strings.TrimSpace(got.GoFix) == "" {
					t.Fatalf("expected concrete Go fix on regression")
				}
			})

			t.Run("fixed_passes", func(t *testing.T) {
				h, err := buildDemoHarness(id, modeOriginal, modeFixed)
				if err != nil {
					t.Fatal(err)
				}
				defer h.cleanup()

				rep, err := RunPlan(ctx, h.plan, RunOptions{
					OriginalURL: h.origURL,
					PortURL:     h.portURL,
					Timeout:     5 * time.Second,
					LookupEnv:   mapLookup(h.env),
				})
				if err != nil {
					t.Fatalf("RunPlan error: %v", err)
				}
				if rep.HasFailure || !rep.Passed {
					t.Fatalf("expected pass, got passed=%t hasFailure=%t check=%+v", rep.Passed, rep.HasFailure, rep.Checks[0])
				}
				if rep.Checks[0].Status != StatusPass {
					t.Fatalf("expected status %q, got %q (%s)", StatusPass, rep.Checks[0].Status, rep.Checks[0].Summary)
				}
			})

			t.Run("unreachable_is_not_checked", func(t *testing.T) {
				h, err := buildDemoHarness(id, modeOriginal, modeFixed)
				if err != nil {
					t.Fatal(err)
				}
				defer h.cleanup()

				portURL := h.portURL
				if id == CheckReleaseIntegrity {
					h.plan.ReleaseIntegrity.PortDir = filepath.Join(t.TempDir(), "does-not-exist")
				} else {
					portURL = deadLoopbackURL(t)
				}

				rep, err := RunPlan(ctx, h.plan, RunOptions{
					OriginalURL: h.origURL,
					PortURL:     portURL,
					Timeout:     2 * time.Second,
					LookupEnv:   mapLookup(h.env),
				})
				if err != nil {
					t.Fatalf("RunPlan error: %v", err)
				}
				got := rep.Checks[0]
				if got.Status != StatusNotChecked {
					t.Fatalf("expected %q for unreachable target, got %q (%s)", StatusNotChecked, got.Status, got.Summary)
				}
				if rep.Passed {
					t.Fatalf("not_checked must never report Passed=true")
				}
			})

			t.Run("shared_weakness", func(t *testing.T) {
				h, err := buildDemoHarness(id, modeSharedWeak, modeSharedWeak)
				if err != nil {
					t.Fatal(err)
				}
				defer h.cleanup()

				rep, err := RunPlan(ctx, h.plan, RunOptions{
					OriginalURL: h.origURL,
					PortURL:     h.portURL,
					Timeout:     5 * time.Second,
					LookupEnv:   mapLookup(h.env),
				})
				if err != nil {
					t.Fatalf("RunPlan error: %v", err)
				}
				got := rep.Checks[0]
				if got.Status != StatusShared {
					t.Fatalf("expected %q when both sides share weakness, got %q (%s)", StatusShared, got.Status, got.Summary)
				}
				if rep.HasFailure {
					t.Fatalf("shared weakness should not count as a port regression")
				}
			})
		})
	}
}

func TestStricterPortAndStrictFlag(t *testing.T) {
	ctx := context.Background()
	for _, id := range []CheckID{CheckCookieAttributes, CheckCacheIsolation, CheckRateLimits} {
		t.Run(string(id), func(t *testing.T) {
			h, err := buildDemoHarness(id, modeOriginal, modeStricter)
			if err != nil {
				t.Fatal(err)
			}
			defer h.cleanup()

			normalRep, err := RunPlan(ctx, h.plan, RunOptions{
				OriginalURL: h.origURL,
				PortURL:     h.portURL,
				Strict:      false,
				Timeout:     5 * time.Second,
				LookupEnv:   mapLookup(h.env),
			})
			if err != nil {
				t.Fatal(err)
			}
			if normalRep.Checks[0].Status != StatusStricter {
				t.Fatalf("expected %q, got %q (%s)", StatusStricter, normalRep.Checks[0].Status, normalRep.Checks[0].Summary)
			}
			if normalRep.HasFailure {
				t.Fatalf("stricter port must NOT fail without --strict")
			}

			// Rebuild harness for fresh stateful counters (e.g. rate_limits).
			h2, err := buildDemoHarness(id, modeOriginal, modeStricter)
			if err != nil {
				t.Fatal(err)
			}
			defer h2.cleanup()

			strictRep, err := RunPlan(ctx, h2.plan, RunOptions{
				OriginalURL: h2.origURL,
				PortURL:     h2.portURL,
				Strict:      true,
				Timeout:     5 * time.Second,
				LookupEnv:   mapLookup(h2.env),
			})
			if err != nil {
				t.Fatal(err)
			}
			if strictRep.Checks[0].Status != StatusStricter || !strictRep.HasFailure {
				t.Fatalf("expected stricter port to fail under --strict, got status=%q hasFailure=%t",
					strictRep.Checks[0].Status, strictRep.HasFailure)
			}
		})
	}
}

func TestAccessControlDeniedButStillWritten(t *testing.T) {
	ctx := context.Background()
	h, err := buildDemoHarness(CheckAccessControl, modeOriginal, modeBroken)
	if err != nil {
		t.Fatal(err)
	}
	defer h.cleanup()

	// Isolate only the outsider case where broken returns 403 yet mutates state.
	h.plan.AccessControl.Cases = []AccessCase{{
		Name: "outsider_denied_but_written", Role: "outsider", ExpectDenied: true,
		Step: Step{Method: "PATCH", Path: "/items/{{item_id}}", Identity: "outsider", Body: `{"title":"silent-write"}`},
	}}

	rep, err := RunPlan(ctx, h.plan, RunOptions{
		OriginalURL: h.origURL,
		PortURL:     h.portURL,
		Timeout:     5 * time.Second,
		LookupEnv:   mapLookup(h.env),
	})
	if err != nil {
		t.Fatal(err)
	}
	got := rep.Checks[0]
	if got.Status != StatusRegression {
		t.Fatalf("expected regression for denied-but-still-written, got %q (%s)", got.Status, got.Summary)
	}
	if !strings.Contains(got.Summary, "denied but still written") {
		t.Fatalf("expected summary to call out denied-but-still-written, got %q", got.Summary)
	}
}

func TestLoopbackValidationAndRedirectRefusal(t *testing.T) {
	allowed := []string{
		"http://127.0.0.1:8080",
		"http://127.0.0.2:9000",
		"http://localhost:3000",
		"https://[::1]:8443",
	}
	for _, u := range allowed {
		if _, err := ValidateLoopbackURL(u); err != nil {
			t.Errorf("expected loopback URL %q to be accepted, got: %v", u, err)
		}
	}

	refused := []string{
		"",
		"http://example.com",
		"https://192.168.1.10:8080",
		"http://0.0.0.0:8080",
		"http://[::]:8080",
		"http://169.254.169.254/latest",
		"http://localhost.evil.com:8080",
		"http://user:secret@127.0.0.1:8080",
		"ftp://127.0.0.1:21",
	}
	for _, u := range refused {
		if _, err := ValidateLoopbackURL(u); !errors.Is(err, ErrNonLoopback) {
			t.Errorf("expected non-loopback/unsafe URL %q to be refused with ErrNonLoopback, got: %v", u, err)
		}
	}

	// Verify redirects off loopback are refused during RunPlan.
	origSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer origSrv.Close()

	redirectSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://example.com/steal", http.StatusFound)
	}))
	defer redirectSrv.Close()

	plan := &Plan{
		Version: 1,
		CORS:    &CORSConfig{Enabled: true, Path: "/redirect"},
	}
	_, err := RunPlan(context.Background(), plan, RunOptions{
		OriginalURL: origSrv.URL,
		PortURL:     redirectSrv.URL,
		Timeout:     3 * time.Second,
	})
	if !errors.Is(err, ErrNonLoopback) {
		t.Fatalf("expected redirect off loopback to fail with ErrNonLoopback, got: %v", err)
	}
}

func TestReportsNeverContainSecretsBodiesOrCookies(t *testing.T) {
	ctx := context.Background()
	secrets := []string{
		"demo-owner-secret-token",
		"demo-teammate-secret-token",
		"demo-outsider-secret-token",
		"demo-login-secret-cred",
		"demo-cookie-secret-value-xyz",
		"owner-private-account-data",
		"outsider-private-account-data",
		"canary-bearer-9f8e7d6c5b4a",
		"canary-field-1a2b3c4d5e6f",
	}

	for _, id := range []CheckID{CheckAccessControl, CheckCookieAttributes, CheckCacheIsolation, CheckLogRedaction} {
		h, err := buildDemoHarness(id, modeOriginal, modeBroken)
		if err != nil {
			t.Fatal(err)
		}
		rep, err := RunPlan(ctx, h.plan, RunOptions{
			OriginalURL: h.origURL,
			PortURL:     h.portURL,
			Timeout:     5 * time.Second,
			LookupEnv:   mapLookup(h.env),
		})
		h.cleanup()
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}

		rawJSON, err := json.Marshal(rep)
		if err != nil {
			t.Fatal(err)
		}
		var textBuf bytes.Buffer
		FormatReport(&textBuf, rep)
		combined := string(rawJSON) + "\n" + textBuf.String()

		for _, s := range secrets {
			if strings.Contains(combined, s) {
				t.Fatalf("check %s leaked secret/body/cookie %q in report output", id, s)
			}
		}
	}
}

func TestMissingEnvVarIsNotChecked(t *testing.T) {
	ctx := context.Background()
	h, err := buildDemoHarness(CheckAccessControl, modeOriginal, modeFixed)
	if err != nil {
		t.Fatal(err)
	}
	defer h.cleanup()

	rep, err := RunPlan(ctx, h.plan, RunOptions{
		OriginalURL: h.origURL,
		PortURL:     h.portURL,
		Timeout:     3 * time.Second,
		LookupEnv:   func(string) (string, bool) { return "", false },
	})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Checks[0].Status != StatusNotChecked || rep.Passed {
		t.Fatalf("missing env var must yield not_checked (never pass), got status=%q passed=%t", rep.Checks[0].Status, rep.Passed)
	}
}

func TestInitPlansAndLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	files, err := InitPlans("all", dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != len(AllChecks) {
		t.Fatalf("expected %d plan files, got %d", len(AllChecks), len(files))
	}
	for i, path := range files {
		plan, err := LoadPlan(path)
		if err != nil {
			t.Fatalf("LoadPlan(%s): %v", path, err)
		}
		enabled := plan.EnabledChecks()
		if len(enabled) != 1 || enabled[0] != AllChecks[i] {
			t.Fatalf("plan %s enabled %v, want [%s]", path, enabled, AllChecks[i])
		}
	}
}

func TestRunDemoAllAndSingle(t *testing.T) {
	ctx := context.Background()
	rep, err := RunDemo(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Passed || len(rep.Checks) != len(AllChecks) {
		t.Fatalf("expected all %d demo checks to pass, got passed=%t count=%d", len(AllChecks), rep.Passed, len(rep.Checks))
	}
	for _, c := range rep.Checks {
		if !c.BrokenRefused || !c.FixedPassed {
			t.Errorf("demo %s: brokenRefused=%t fixedPassed=%t", c.ID, c.BrokenRefused, c.FixedPassed)
		}
	}

	single, err := RunDemo(ctx, "cors")
	if err != nil {
		t.Fatal(err)
	}
	if !single.Passed || len(single.Checks) != 1 || single.Checks[0].ID != CheckCORS {
		t.Fatalf("unexpected single demo result: %+v", single)
	}
}
