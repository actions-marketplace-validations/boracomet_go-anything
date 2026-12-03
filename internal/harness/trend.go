package harness

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
)

// HistoryFile is the trend of a port's attempts, one line per change to port/, relative to the
// port module (rust-anything's `.rust-anything/diff-history.jsonl`).
const HistoryFile = WorkDir + "/diff-history.jsonl"

// StallAfter is how many changes to port/ in a row that gain no matching case make `diff` call
// the port stalled.
const StallAfter = 3

// Trend is the cases matching after each change to port/, oldest first (the last ten).
type Trend struct {
	Passed []int `json:"passed"`
	Total  int   `json:"total"`
	// Stalled: the last StallAfter changes gained nothing while cases still fail.
	Stalled bool `json:"stalled"`
}

// track records this diff when port/ changed since the last one, and returns the trend:
// rerunning `diff` on an unchanged port is not another attempt (rust-anything's
// `recording::track`).
func track(moduleDir string, passed, total int) *Trend {
	hash, ok := portHash(moduleDir)
	if !ok {
		return nil
	}
	return trackIn(filepath.Join(moduleDir, filepath.FromSlash(HistoryFile)), hash, passed, total)
}

type attempt struct {
	Port   string `json:"port"`
	Passed int    `json:"passed"`
	Total  int    `json:"total"`
}

func trackIn(path, hash string, passed, total int) *Trend {
	var runs []attempt
	if data, err := os.ReadFile(path); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			var a attempt
			if json.Unmarshal([]byte(line), &a) == nil && a.Port != "" && a.Total == total {
				runs = append(runs, a)
			}
		}
	}
	entry := attempt{Port: hash, Passed: passed, Total: total}
	if n := len(runs); n > 0 && runs[n-1].Port == hash {
		runs[n-1] = entry
	} else {
		runs = append(runs, entry)
	}
	if len(runs) > 10 {
		runs = runs[len(runs)-10:]
	}
	var b strings.Builder
	t := &Trend{Total: total}
	for _, r := range runs {
		line, _ := json.Marshal(r)
		b.Write(line)
		b.WriteByte('\n')
		t.Passed = append(t.Passed, r.Passed)
	}
	if os.MkdirAll(filepath.Dir(path), 0o755) == nil {
		_ = os.WriteFile(path, []byte(b.String()), 0o644)
	}
	if n := len(t.Passed); n > StallAfter && t.Passed[n-1] < total {
		best := 0
		for _, p := range t.Passed[:n-StallAfter] {
			best = max(best, p)
		}
		t.Stalled = true
		for _, p := range t.Passed[n-StallAfter:] {
			t.Stalled = t.Stalled && p <= best
		}
	}
	return t
}

// portHash is FNV-1a 64 over the .go files of port/, their names included.
func portHash(moduleDir string) (string, bool) {
	dir := filepath.Join(moduleDir, filepath.Dir(core.PortFile))
	var files []string
	filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(path, ".go") {
			files = append(files, path)
		}
		return nil
	})
	if len(files) == 0 {
		return "", false
	}
	sort.Strings(files)
	h := uint64(0xcbf29ce484222325)
	add := func(data []byte) {
		for _, c := range data {
			h ^= uint64(c)
			h *= 0x100000001b3
		}
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			return "", false
		}
		rel, _ := filepath.Rel(dir, f)
		add([]byte(filepath.ToSlash(rel) + "\x00"))
		add(data)
	}
	return fmt.Sprintf("%016x", h), true
}
