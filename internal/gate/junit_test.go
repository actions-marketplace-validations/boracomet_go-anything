package gate

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/audit"
)

func sampleBoundOutcome(passed bool) *Outcome {
	checks := []Check{
		pass("gofmt", "formatted"),
		pass("go vet", "clean"),
		pass("go test", "ok"),
		pass("unsafe", "none"),
		pass("ported", "all ported"),
		pass("size", "12 lines"),
		pass("runtime", "clean"),
		pass("spawns", "clean"),
		pass("tests", "3 tests"),
		pass("error cases", "2/2 covered"),
		pass("panics", "clean"),
		pass("build", "built"),
		pass("coverage", "100%"),
		pass("api", "matched"),
	}
	if passed {
		checks = append(checks,
			pass("behavior", "secret-input-do-not-leak-42"),
			pass("held-out", "50 fresh inputs matched"),
		)
	} else {
		checks = append(checks,
			Check{
				Name:   "behavior",
				Status: Fail,
				Detail: "mismatch on secret-customer-ssn-999-00-1234",
				Fix:    "fix secret-fix-path /Users/private/secret",
			},
		)
	}
	out := &Outcome{
		Schema:  Schema,
		Version: "0.1.0",
		Module:  "textkit-go",
		Passed:  passed,
		Failed:  []string{},
		Checks:  checks,
		Notes:   []string{"secret-note-token-xyz"},
	}
	if passed {
		out.Behavior = &audit.Count{Matched: 4, Total: 4}
	} else {
		out.Failed = []string{"behavior"}
		out.Behavior = &audit.Count{Matched: 3, Total: 4}
	}
	return out
}

func TestJUnitContainsOnlyCheckNamesAndOutcomesNoRawInputs(t *testing.T) {
	out := sampleBoundOutcome(false)
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	xmlText, err := JUnitFromJSON(raw)
	if err != nil {
		t.Fatalf("JUnitFromJSON failed: %v", err)
	}
	// Parse as valid XML.
	var suite struct {
		XMLName  xml.Name `xml:"testsuite"`
		Name     string   `xml:"name,attr"`
		Tests    int      `xml:"tests,attr"`
		Failures int      `xml:"failures,attr"`
		Errors   int      `xml:"errors,attr"`
		Cases    []struct {
			ClassName string `xml:"classname,attr"`
			Name      string `xml:"name,attr"`
			Failure   *struct {
				Message string `xml:"message,attr"`
			} `xml:"failure"`
		} `xml:"testcase"`
	}
	if err := xml.Unmarshal([]byte(xmlText), &suite); err != nil {
		t.Fatalf("invalid XML: %v\n%s", err, xmlText)
	}
	if suite.Tests != len(out.Checks) || suite.Failures != 1 || suite.Errors != 0 {
		t.Fatalf("unexpected counts: tests=%d failures=%d errors=%d", suite.Tests, suite.Failures, suite.Errors)
	}
	for _, secret := range []string{"secret-customer-ssn-999-00-1234", "secret-fix-path", "secret-note-token-xyz", "/Users/private"} {
		if strings.Contains(xmlText, secret) {
			t.Errorf("JUnit XML leaked %q:\n%s", secret, xmlText)
		}
	}
	foundFail := false
	for _, tc := range suite.Cases {
		if tc.Name == "behavior" {
			if tc.Failure == nil || tc.Failure.Message != "Gate check failed" {
				t.Errorf("expected generic failure on behavior, got %+v", tc.Failure)
			}
			foundFail = true
		} else if tc.Failure != nil {
			t.Errorf("unexpected failure on passing check %q", tc.Name)
		}
	}
	if !foundFail {
		t.Fatal("missing behavior testcase")
	}
}

func TestJUnitRejectsForgedAndInconsistentGateJSON(t *testing.T) {
	validJSON, _ := json.Marshal(sampleBoundOutcome(true))

	// Helper to mutate top-level JSON fields.
	mutate := func(fn func(m map[string]any)) []byte {
		var m map[string]any
		if err := json.Unmarshal(validJSON, &m); err != nil {
			t.Fatal(err)
		}
		fn(m)
		b, _ := json.Marshal(m)
		return b
	}

	cases := []struct {
		name string
		data []byte
	}{
		{"wrong schema", mutate(func(m map[string]any) { m["schema"] = "other/gate@1" })},
		{"verdict disagrees with checks", mutate(func(m map[string]any) { m["passed"] = false })},
		{"missing required check", mutate(func(m map[string]any) {
			checks := m["checks"].([]any)
			m["checks"] = checks[1:]
		})},
		{"behavior count disagrees", mutate(func(m map[string]any) {
			m["behavior"] = map[string]any{"matched": 1, "total": 4}
		})},
		{"duplicate check", mutate(func(m map[string]any) {
			checks := m["checks"].([]any)
			m["checks"] = append(checks, checks[0])
		})},
		{"non-object root", []byte(`[]`)},
		{"behavior passes after build fails", mutate(func(m map[string]any) {
			checks := m["checks"].([]any)
			for _, raw := range checks {
				c := raw.(map[string]any)
				if c["name"] == "build" {
					c["passed"] = false
				}
			}
			m["passed"] = false
			m["failed"] = []string{"build"}
		})},
		{"mixed lifted and bound", mutate(func(m map[string]any) {
			checks := m["checks"].([]any)
			m["checks"] = append(checks, map[string]any{"name": "lifted", "passed": true, "detail": "ok"})
		})},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := JUnitFromJSON(tc.data); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

func TestJUnitFromFileBOMAndErrorDoesNotEchoRawInput(t *testing.T) {
	dir := t.TempDir()
	// Valid JSON with UTF-8 BOM.
	validJSON, _ := json.Marshal(sampleBoundOutcome(true))
	bomPath := filepath.Join(dir, "gate-bom.json")
	if err := os.WriteFile(bomPath, append([]byte{0xEF, 0xBB, 0xBF}, validJSON...), 0o644); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := WriteJUnitFromFile(&buf, bomPath); err != nil {
		t.Fatalf("BOM file rejected: %v", err)
	}
	if !strings.Contains(buf.String(), `failures="0"`) {
		t.Fatalf("unexpected XML:\n%s", buf.String())
	}

	// Malformed JSON containing a secret must not echo the secret in the error.
	badPath := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(badPath, []byte(`{"schema": "secret-payload-do-not-echo"`), 0o644); err != nil {
		t.Fatal(err)
	}
	err := WriteJUnitFromFile(&buf, badPath)
	if err == nil {
		t.Fatal("expected error for malformed JSON")
	}
	if strings.Contains(err.Error(), "secret-payload-do-not-echo") {
		t.Fatalf("error echoed raw input: %v", err)
	}
}

func TestWriteJUnitFileCreatesXML(t *testing.T) {
	dir := t.TempDir()
	outPath := filepath.Join(dir, "reports", "gate.xml")
	if err := WriteJUnitFile(outPath, sampleBoundOutcome(true)); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `<testsuite name="go-anything gate"`) {
		t.Fatalf("unexpected file content:\n%s", string(data))
	}
}
