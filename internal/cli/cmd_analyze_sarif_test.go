package cli

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The tests of rust-anything's tests/analyze_sarif.rs.

const sarifSecret = "SECRET-looking-value-2783"

func sarifProject(t *testing.T, source string) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "ga sarif é")
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"package.json": `{"name":"sample","type":"module","exports":"./src/risky é.ts"}`, "src/risky é.ts": source} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

type sarifReport struct {
	Schema  string `json:"$schema"`
	Version string
	Runs    []struct {
		Tool struct {
			Driver struct {
				Name, Version, InformationURI string
				Rules                         []struct {
					ID   string
					Help struct{ Text string }
				}
			}
		}
		Invocations []struct {
			ExecutionSuccessful        bool
			ToolExecutionNotifications []struct {
				Level   string
				Message struct{ Text string }
			}
		}
		Results []struct {
			RuleID    string
			RuleIndex int
			Level     string
			Message   struct{ Text string }
			Locations []struct {
				PhysicalLocation struct {
					ArtifactLocation struct{ URI string }
					Region           struct{ StartLine int }
				}
			}
		}
	}
}

func readSARIF(t *testing.T, text string) sarifReport {
	t.Helper()
	var r sarifReport
	if err := json.Unmarshal([]byte(text), &r); err != nil || len(r.Runs) != 1 || r.Version != "2.1.0" || r.Schema != "https://json.schemastore.org/sarif-2.1.0.json" {
		t.Fatalf("%v\n%s", err, text)
	}
	return r
}

func TestSARIFHoldsAdvisoriesWithRulesAndSafeLocations(t *testing.T) {
	root := sarifProject(t, "export function cut(s: string) { return s.slice(1) + s.slice(2) + s.substring(3) + \""+sarifSecret+"\"; }\n")
	text, stderr, status := run(t, "analyze", "--sarif", root)
	if status != 0 || stderr != "" {
		t.Fatalf("status %d\n%s", status, stderr)
	}
	r := readSARIF(t, text).Runs[0]
	driver := r.Tool.Driver
	if driver.Name != "go-anything" || driver.Version == "" || driver.InformationURI != "https://github.com/boracomet/go-anything" {
		t.Errorf("%+v", driver)
	}
	for i := 1; i < len(driver.Rules); i++ {
		if driver.Rules[i-1].ID >= driver.Rules[i].ID {
			t.Errorf("rules out of order: %+v", driver.Rules)
		}
	}
	var places []string
	for _, res := range r.Results {
		if res.RuleIndex >= len(driver.Rules) || driver.Rules[res.RuleIndex].ID != res.RuleID || driver.Rules[res.RuleIndex].Help.Text == "" ||
			res.Level != "note" || !strings.Contains(res.Message.Text, "Migration advisory") || len(res.Locations) != 1 {
			t.Fatalf("%+v", res)
		}
		at := res.Locations[0].PhysicalLocation
		if at.ArtifactLocation.URI != "src/risky%20%C3%A9.ts" {
			t.Errorf("uri %s", at.ArtifactLocation.URI)
		}
		path, err := url.PathUnescape(at.ArtifactLocation.URI)
		if err != nil {
			t.Fatal(err)
		}
		places = append(places, fmt.Sprintf("%s:%d", path, at.Region.StartLine))
	}
	for _, leak := range []string{"snippet", "originalUriBaseIds", "uriBaseId", sarifSecret, filepath.Dir(root)} {
		if strings.Contains(text, leak) {
			t.Errorf("the report holds %q", leak)
		}
	}
	if !strings.Contains(text, "3 occurrences with 1 sampled location.") {
		t.Errorf("no count in\n%s", text)
	}

	// The same places as --json names.
	out, _, _ := run(t, "analyze", "--json", root)
	var plan analyzeSamples
	if err := json.Unmarshal([]byte(out), &plan); err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, u := range plan.Units {
		for _, risk := range u.Risks {
			want = append(want, risk.Samples...)
		}
	}
	slices.Sort(want)
	slices.Sort(places)
	if len(want) == 0 || !slices.Equal(places, want) {
		t.Errorf("places %v, --json has %v", places, want)
	}
}

type analyzeSamples struct {
	Units []struct{ Risks []struct{ Samples []string } }
}

func TestSARIFOfNoRiskAndOfNoSource(t *testing.T) {
	text, stderr, _ := run(t, "analyze", "--sarif", sarifProject(t, "export function greet(name: string) { return `hello ${name}`; }\n"))
	if r := readSARIF(t, text).Runs[0]; len(r.Results) != 0 || stderr != "" || !strings.Contains(text, `"rules": []`) || !strings.Contains(text, `"results": []`) {
		t.Errorf("%s\n%s", stderr, text)
	}

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("nothing to port\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	text, stderr, _ = run(t, "analyze", "--sarif", root)
	const warning = "no source files of a supported language"
	calls := readSARIF(t, text).Runs[0].Invocations
	if len(calls) != 1 || !calls[0].ExecutionSuccessful || len(calls[0].ToolExecutionNotifications) != 1 {
		t.Fatalf("%+v", calls)
	}
	if n := calls[0].ToolExecutionNotifications[0]; n.Level != "warning" || n.Message.Text != warning || !strings.Contains(stderr, warning+" (") || strings.Contains(text, root) {
		t.Errorf("%+v\n%s", n, stderr)
	}
}

func TestSARIFGoesToAFileAndNotWithJSONOrWholeApp(t *testing.T) {
	root := sarifProject(t, "export function cut(s: string) { return s.slice(1) }\n")
	path := filepath.Join(root, "analysis.sarif")
	if text, stderr, status := run(t, "analyze", "--sarif", "--out", path, root); status != 0 || text != "" {
		t.Fatalf("%d %s%s", status, text, stderr)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(readSARIF(t, string(data)).Runs[0].Results) == 0 {
		t.Error("no result in the file")
	}
	for _, other := range []string{"--json", "--whole-app"} {
		if text, _, status := run(t, "analyze", "--sarif", other, root); status == 0 || text != "" {
			t.Errorf("%s is taken together with --sarif", other)
		}
	}
}
