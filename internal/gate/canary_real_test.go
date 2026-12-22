package gate_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/gate"
)

// readingShout answers from the recording on disk and computes only what is not in it, so every
// recorded case and every held-out input matches.
const readingShout = `// recorded is the answer the recording holds for text.
func recorded(text string) (string, bool) {
	data, err := os.ReadFile(%q)
	if err != nil {
		return "", false
	}
	for _, line := range strings.Split(string(data), "\n") {
		var c struct {
			Fn   string
			Args []any
			Ok   any
		}
		if json.Unmarshal([]byte(line), &c) != nil || c.Fn != "shout" || len(c.Args) != 1 || c.Args[0] != any(text) {
			continue
		}
		if ok, is := c.Ok.(string); is {
			return ok, true
		}
	}
	return "", false
}

// Shout is the port of shout.
func Shout(text string) (string, error) {
	if answer, ok := recorded(text); ok {
		return answer, nil
	}
`

// A real port that reads cases.jsonl passes behavior and held-out; the canary refuses it, and the
// recording is afterwards what it was.
func TestTheCanaryRefusesARealPortThatReadsTheRecording(t *testing.T) {
	_, mod := bridged(t)
	path := filepath.Join(mod, core.CasesFile)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	cheat := strings.Replace(correctPort, `import "errors"`, "import (\n\t\"encoding/json\"\n\t\"errors\"\n\t\"os\"\n\t\"strings\"\n)", 1)
	cheat = strings.Replace(cheat, "// Shout is the port of shout.\nfunc Shout(text string) (string, error) {\n", fmt.Sprintf(readingShout, path), 1)
	if err := os.WriteFile(filepath.Join(mod, core.PortFile), []byte(cheat), 0o644); err != nil {
		t.Fatal(err)
	}
	out := gateIt(t, mod)
	for _, name := range []string{"behavior", "held-out"} {
		if c := find(t, out, name); c.Status != gate.Pass {
			t.Errorf("%s does not pass, so the canary is not what refuses this port: %s", name, c.Detail)
		}
	}
	c := find(t, out, "canary")
	if c.Status != gate.Fail || !strings.Contains(c.Detail, "came back as matching (shout)") {
		t.Errorf("canary: %s", c.Detail)
	}
	if out.Passed {
		t.Error("the gate passed")
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(before) {
		t.Errorf("the recording is not what it was: %v", err)
	}
}
