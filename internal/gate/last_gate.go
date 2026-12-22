package gate

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/audit"
	"github.com/boracomet/go-anything/internal/build"
	"github.com/boracomet/go-anything/internal/builtfrom"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/state"
)

// answerChecks are the checks that compare the port's answers with the original's: a port that
// failed one of them is known to answer wrong.
var answerChecks = []string{"behavior", "batch", "canary", "held-out"}

// stamp says what this verdict is about, for a later command that asks whether it still holds:
// the port and recording as they were when the gate started, and the library it compared.
//
// Port is taken before the checks run, so a port edited meanwhile makes the verdict an old one.
func (o *Outcome) stamp(moduleDir string, m *core.Manifest) {
	o.At = audit.UTC(time.Now())
	if sum, err := builtfrom.Digest(build.Library(moduleDir, m)); err == nil {
		o.Library = sum
	}
}

// savedGate is the part of last-gate.json that a later command reads.
type savedGate struct {
	Schema  string   `json:"schema"`
	Version string   `json:"version"`
	Port    string   `json:"port"`
	Library string   `json:"library_sha256"`
	Passed  bool     `json:"passed"`
	Result  string   `json:"result"`
	Failed  []string `json:"failed"`
	Checks  []struct {
		Name   string `json:"name"`
		Detail string `json:"detail"`
	} `json:"checks"`
}

// lastGate is the saved verdict when it is about the port, the recording and the library as they
// are now, and by this version of the tool; nil otherwise.
func lastGate(moduleDir string, m *core.Manifest, version string) *savedGate {
	data, err := os.ReadFile(filepath.Join(moduleDir, lastGateFile))
	if err != nil {
		return nil
	}
	var saved savedGate
	if json.Unmarshal(data, &saved) != nil || saved.Schema != Schema || saved.Version != version || saved.Port != state.PortVersion(moduleDir) {
		return nil
	}
	sum, err := builtfrom.Digest(build.Library(moduleDir, m))
	if err != nil {
		sum = "" // the gate had no library either: its build failed
	}
	if sum != saved.Library || build.RequireCurrent(moduleDir, m) != nil {
		return nil
	}
	return &saved
}

// LastGateVerdict is what the last `gate` of exactly this port says about switching it on
// (rust-anything's `gate.rs`, `last_gate_verdict`). A gate that found a wrong answer stops the
// switch of the whole unit; every other finding, and having no current gate, is a note. A verdict
// about another version of the port, the recording, the library or the tool counts for nothing.
func LastGateVerdict(moduleDir string, m *core.Manifest, version string, whole bool) (problem, note string) {
	saved := lastGate(moduleDir, m, version)
	if saved == nil {
		return "", "no current `gate` result for this port: it was not run, or the port, the recording, the build or go-anything changed since. `gate` also tries inputs that were not recorded"
	}
	if saved.Passed {
		return "", ""
	}
	if len(saved.Failed) == 0 {
		return "", "the last `gate` of this port " + saved.Result + ", which is not a clean pass"
	}
	var answers []string
	for _, name := range saved.Failed {
		if slices.Contains(answerChecks, name) {
			answers = append(answers, name)
		}
	}
	if len(answers) == 0 {
		return "", fmt.Sprintf("the last `gate` of this port failed on %s; none of these compares its answers with the original", strings.Join(saved.Failed, ", "))
	}
	found := "the last `gate` of this port failed on " + strings.Join(answers, ", ")
	if !whole {
		return "", found + ". `gate` does not say whether the functions switched on here are the ones that failed"
	}
	for _, c := range saved.Checks {
		if first, _, _ := strings.Cut(c.Detail, "\n"); c.Name == answers[0] && first != "" {
			found += "\n  " + first
			break
		}
	}
	return found, ""
}
