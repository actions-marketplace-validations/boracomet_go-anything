// JUnit XML output for gate verdicts, ported from rust-anything's src/gate_junit.rs (MIT) and
// adapted to go-anything's gate JSON schema. Emits only check names and pass/fail outcomes so no
// recorded inputs, diagnostics, or absolute paths leak into CI test reports.
package gate

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

const maxJUnitJSONBytes = 8 * 1024 * 1024

type junitCheck struct {
	Name   string
	Passed bool
}

// WriteJUnit writes JUnit XML for an in-memory gate outcome: check names and pass/fail outcomes
// only, never check details, fix hints, notes, or recorded inputs.
func WriteJUnit(w io.Writer, o *Outcome) error {
	if o == nil {
		return errors.New("gate outcome is nil")
	}
	checks := make([]junitCheck, 0, len(o.Checks))
	seen := make(map[string]bool, len(o.Checks))
	for _, c := range o.Checks {
		if err := validateCheckName(c.Name); err != nil {
			return err
		}
		if seen[c.Name] {
			return errors.New("duplicate gate check")
		}
		seen[c.Name] = true
		checks = append(checks, junitCheck{Name: c.Name, Passed: c.Passed()})
	}
	return writeJUnitChecks(w, checks)
}

// WriteJUnitFile writes JUnit XML for an in-memory gate outcome to path.
func WriteJUnitFile(path string, o *Outcome) error {
	var buf bytes.Buffer
	if err := WriteJUnit(&buf, o); err != nil {
		return err
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("creating directory for JUnit report: %w", err)
		}
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

// WriteJUnitFromFile validates a saved `gate --json` file and writes JUnit XML to w without
// rerunning the gate or copying diagnostics.
func WriteJUnitFromFile(w io.Writer, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("opening gate JSON: %w", err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxJUnitJSONBytes+1))
	if err != nil {
		return fmt.Errorf("reading gate JSON: %w", err)
	}
	if len(data) > maxJUnitJSONBytes {
		return errors.New("gate JSON exceeds 8 MiB")
	}
	xmlText, err := JUnitFromJSON(data)
	if err != nil {
		return err
	}
	_, err = io.WriteString(w, xmlText)
	return err
}

// JUnitFromJSON validates a saved `gate --json` payload and returns its JUnit XML.
func JUnitFromJSON(data []byte) (string, error) {
	if len(data) > maxJUnitJSONBytes {
		return "", errors.New("gate JSON exceeds 8 MiB")
	}
	checks, err := parseGateJSON(stripBOM(data))
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := writeJUnitChecks(&buf, checks); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func stripBOM(b []byte) []byte {
	return bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
}

// decodeObject requires a JSON object and never echoes offending values into CI logs.
func decodeObject(raw []byte, dst any) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return errors.New("expected a gate JSON object")
	}
	if err := json.Unmarshal(trimmed, dst); err != nil {
		return errors.New("invalid or incomplete gate JSON")
	}
	return nil
}

type rawGateReport struct {
	Schema     *string            `json:"schema"`
	Version    *string            `json:"version"`
	Module     *string            `json:"module"`
	Passed     *bool              `json:"passed"`
	Failed     *[]string          `json:"failed"`
	Checks     *[]json.RawMessage `json:"checks"`
	Notes      *[]string          `json:"notes"`
	Comparison json.RawMessage    `json:"comparison"`
	Behavior   json.RawMessage    `json:"behavior"`
}

type rawGateCheck struct {
	Name   *string `json:"name"`
	Passed *bool   `json:"passed"`
	Detail *string `json:"detail"`
}

type rawBehaviorCount struct {
	Matched *int `json:"matched"`
	Total   *int `json:"total"`
}

func parseGateJSON(data []byte) ([]junitCheck, error) {
	var rep rawGateReport
	if err := decodeObject(data, &rep); err != nil {
		return nil, err
	}
	if rep.Schema == nil || *rep.Schema != Schema {
		return nil, errors.New("expected gate JSON from `gate --json`")
	}
	if rep.Version == nil || strings.TrimSpace(*rep.Version) == "" ||
		rep.Module == nil || strings.TrimSpace(*rep.Module) == "" {
		return nil, errors.New("incomplete gate stamp")
	}
	if rep.Passed == nil || rep.Failed == nil || *rep.Failed == nil ||
		rep.Checks == nil || *rep.Checks == nil ||
		rep.Notes == nil || *rep.Notes == nil {
		return nil, errors.New("invalid or incomplete gate JSON")
	}
	var compObj map[string]any
	if err := decodeObject(rep.Comparison, &compObj); err != nil {
		return nil, errors.New("invalid or incomplete gate JSON")
	}

	checks := make([]junitCheck, 0, len(*rep.Checks))
	names := make(map[string]bool, len(*rep.Checks))
	failedSet := make(map[string]bool, len(*rep.Failed))
	var actualFailed []string

	for _, raw := range *rep.Checks {
		var c rawGateCheck
		if err := decodeObject(raw, &c); err != nil {
			return nil, errors.New("invalid or incomplete gate JSON")
		}
		if c.Name == nil || c.Passed == nil || c.Detail == nil {
			return nil, errors.New("invalid or incomplete gate JSON")
		}
		if err := validateCheckName(*c.Name); err != nil {
			return nil, err
		}
		if names[*c.Name] {
			return nil, errors.New("duplicate gate check")
		}
		names[*c.Name] = true
		checks = append(checks, junitCheck{Name: *c.Name, Passed: *c.Passed})
		if !*c.Passed {
			actualFailed = append(actualFailed, *c.Name)
		}
	}

	if len(actualFailed) != len(*rep.Failed) {
		return nil, errors.New("gate verdict disagrees with the checks")
	}
	for i, name := range *rep.Failed {
		if actualFailed[i] != name {
			return nil, errors.New("gate verdict disagrees with the checks")
		}
		failedSet[name] = true
	}
	if *rep.Passed != (len(*rep.Failed) == 0) {
		return nil, errors.New("gate verdict disagrees with the checks")
	}

	// Required checks match the paths internal/gate/gate.go always emits.
	required := []string{"gofmt", "go vet", "go test", "unsafe", "ported", "size", "runtime", "spawns", "tests", "error cases", "panics"}
	if names["lifted"] {
		for _, id := range []string{"build", "coverage", "api", "behavior", "batch", canaryName, "held-out"} {
			if names[id] {
				return nil, errors.New("mixed lifted and bound gate checks")
			}
		}
	} else {
		required = append(required, "build", "coverage", "api", "behavior")
		if failedSet["build"] {
			if !failedSet["behavior"] {
				return nil, errors.New("replay cannot succeed after a failed build")
			}
			if names["batch"] {
				return nil, errors.New("batch check without a build")
			}
			if names["held-out"] && !failedSet["held-out"] {
				return nil, errors.New("held-out check disagrees with replay outcome")
			}
		} else {
			wantHeldOut := !failedSet["behavior"]
			if names["held-out"] != wantHeldOut {
				return nil, errors.New("held-out check disagrees with replay outcome")
			}
		}
	}
	if names[canaryName] && failedSet["behavior"] {
		return nil, errors.New("canary check disagrees with replay outcome")
	}
	for _, name := range required {
		if !names[name] {
			return nil, fmt.Errorf("missing gate check: %s", name)
		}
	}

	behRaw := bytes.TrimSpace(rep.Behavior)
	if len(behRaw) > 0 && !bytes.Equal(behRaw, []byte("null")) {
		var b rawBehaviorCount
		if err := decodeObject(behRaw, &b); err != nil || b.Matched == nil || b.Total == nil {
			return nil, errors.New("invalid or incomplete gate JSON")
		}
		if names["lifted"] || failedSet["build"] || *b.Matched < 0 || *b.Total < 0 || *b.Matched > *b.Total {
			return nil, errors.New("behavior counts disagree with replay")
		}
		if *b.Total > 0 && (*b.Matched < *b.Total) != failedSet["behavior"] {
			return nil, errors.New("behavior counts disagree with replay")
		}
	}

	return checks, nil
}

func validateCheckName(id string) error {
	if id == "" || strings.TrimSpace(id) != id {
		return errors.New("invalid gate check name")
	}
	for _, r := range id {
		if unicode.IsControl(r) || r == '\uFFFE' || r == '\uFFFF' {
			return errors.New("invalid gate check name")
		}
	}
	return nil
}

func escapeXMLAttr(s string) string {
	r := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
		"'", "&apos;",
	)
	return r.Replace(s)
}

func writeJUnitChecks(w io.Writer, checks []junitCheck) error {
	failures := 0
	for _, c := range checks {
		if !c.Passed {
			failures++
		}
	}
	if _, err := fmt.Fprintln(w, `<?xml version="1.0" encoding="UTF-8"?>`); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, `<testsuite name="go-anything gate" tests="%d" failures="%d" errors="0">`+"\n", len(checks), failures); err != nil {
		return err
	}
	for _, c := range checks {
		name := escapeXMLAttr(c.Name)
		if c.Passed {
			if _, err := fmt.Fprintf(w, "  <testcase classname=\"go-anything.gate\" name=\"%s\"/>\n", name); err != nil {
				return err
			}
		} else {
			if _, err := fmt.Fprintf(w, "  <testcase classname=\"go-anything.gate\" name=\"%s\"><failure message=\"Gate check failed\"/></testcase>\n", name); err != nil {
				return err
			}
		}
	}
	_, err := fmt.Fprintln(w, "</testsuite>")
	return err
}
