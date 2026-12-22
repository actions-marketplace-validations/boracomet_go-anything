package gate

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/audit"
)

// An error path no call reached and a file the original writes are warnings. A gate with them
// passes, for a person and for everything that reads the result.
func TestAGateWithWarningsReadsAsAPass(t *testing.T) {
	repo, mod := newPort(t)
	replace(t, repo, "textkit.py", "    return text + \"!\"\n",
		"    if text == \"no call has this text\":\n        raise ValueError(\"blocked text\")\n    open(\"shout.log\", \"w\").write(text)\n    return text + \"!\"\n")
	rerecord(t, mod)
	out := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
	for name, says := range map[string]string{"error cases": "blocked text", "side effects": "textkit.py:6 shout: `open` changes a file"} {
		if c := checkOf(t, out, name); c.Status != Warn || !strings.Contains(c.Detail, says) {
			t.Errorf("%s: status %v: %s", name, c.Status, c.Detail)
		}
	}
	if !out.Passed || out.Result != "passed" || len(out.Failed) != 0 || !strings.HasSuffix(Text(out), "Gate passed.\n") {
		t.Fatalf("a warning failed the gate:\n%s", Text(out))
	}

	data, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	fromJSON, err := JUnitFromJSON(data)
	if err != nil {
		t.Fatal(err)
	}
	var direct strings.Builder
	if err := WriteJUnit(&direct, out); err != nil {
		t.Fatal(err)
	}
	for how, xml := range map[string]string{"--junit": direct.String(), "--junit-from": fromJSON} {
		if strings.Contains(xml, "<failure") || !strings.Contains(xml, `failures="0"`) || !strings.Contains(xml, `name="side effects"`) || !strings.Contains(xml, `name="canary"`) {
			t.Errorf("%s:\n%s", how, xml)
		}
	}
	var saved struct {
		Checks []struct {
			Name            string
			Passed, Warning bool
		}
	}
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	var warned []string
	for _, c := range saved.Checks {
		if c.Warning {
			warned = append(warned, c.Name)
		}
		if !c.Passed {
			t.Errorf("%s reads as failed", c.Name)
		}
	}
	for _, name := range []string{"error cases", "side effects"} {
		if !strings.Contains(strings.Join(warned, ","), name) {
			t.Errorf("the JSON marks %v as warnings, not %s", warned, name)
		}
	}
	log, err := audit.Read(mod)
	if err != nil || len(log.Entries) == 0 || log.Entries[len(log.Entries)-1].Gate == nil || !log.Entries[len(log.Entries)-1].Gate.Passed {
		t.Errorf("the audit log does not hold a passed gate: %v %+v", err, log)
	}
	if readBaseline(mod) == nil {
		t.Error("the gate saved no baseline")
	}
}

// A saved report in which the canary ran after a mismatch is no report of this gate.
func TestJUnitRefusesACanaryAfterAMismatch(t *testing.T) {
	out := sampleBoundOutcome(false)
	out.Checks = append(out.Checks, pass(canaryName, "x"))
	data, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := JUnitFromJSON(data); err == nil || !strings.Contains(err.Error(), "canary") {
		t.Errorf("%v", err)
	}
	out.Checks = out.Checks[:len(out.Checks)-1]
	if data, err = json.Marshal(out); err != nil {
		t.Fatal(err)
	}
	if _, err := JUnitFromJSON(data); err != nil {
		t.Errorf("a report from before the canary: %v", err)
	}
}
