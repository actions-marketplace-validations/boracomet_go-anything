package loop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// No port can give callers the class back, so no agent is asked for one.
func TestAFunctionThatReturnsAnInstanceIsNotHandedToAnAgent(t *testing.T) {
	need(t, "python3")
	repo := app(t, "python")
	primes := filepath.Join(repo, "primes.py")
	source := read(t, primes)
	source = strings.Replace(source, "def count_primes(limit: int) -> int:", "from collections import namedtuple\n\nFound = namedtuple(\"Found\", \"n\")\n\n\ndef count_primes(limit: int) -> Found:", 1)
	source = strings.Replace(source, "    return found\n", "    return Found(found)\n", 1)
	workload := strings.Replace(read(t, filepath.Join(repo, "app.py")), "97 * i)", "97 * i).n", 1)
	for path, text := range map[string]string{primes: source, filepath.Join(repo, "app.py"): workload} {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	agent, cmd := newAgent(t, "python", "right")
	out, progress := run(t, Options{Root: repo, Command: []string{"python3", "app.py"}, Agent: cmd})
	if out.Stage != GateFailed || agent.turns() != 0 {
		t.Fatalf("stage %s after %d agent turns\n%s", out.Stage, agent.turns(), progress)
	}
	if len(out.FailedChecks) != 1 || !strings.Contains(out.FailedChecks[0], "`count_primes` returned an instance of `Found`") || !strings.Contains(out.Next, "Leave `count_primes` in the original") {
		t.Errorf("%q\n%s", out.FailedChecks, out.Next)
	}
	if _, err := os.Stat(out.Task); !os.IsNotExist(err) {
		t.Errorf("a task was written: %v", err)
	}
}
