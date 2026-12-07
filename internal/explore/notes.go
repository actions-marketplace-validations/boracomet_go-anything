package explore

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/recording"
)

// Recorded are the summaries recorded-from.json keeps, nil when it keeps none.
func Recorded(moduleDir string) []Summary {
	r, err := recording.ReadRecordedFrom(moduleDir)
	if err != nil || len(r.Explored) == 0 {
		return nil
	}
	var out []Summary
	if json.Unmarshal(r.Explored, &out) != nil {
		return nil
	}
	return out
}

// Notes are what `gate` and the `report` card say about each class: its line from the recording,
// or that it was recorded without exploration.
func Notes(moduleDir string, m *core.Manifest) []string {
	classes := Explorable(m)
	if len(classes) == 0 {
		return nil
	}
	if why := Unsupported(m.Language); why != "" {
		return []string{why}
	}
	explored := Recorded(moduleDir)
	var notes []string
	for _, c := range classes {
		found := false
		for _, s := range explored {
			if s.Class == c.Name {
				notes = append(notes, "state exploration: "+SummaryLine(s))
				found = true
				break
			}
		}
		if !found {
			notes = append(notes, fmt.Sprintf("state exploration: %s was recorded without it (before it existed, or with `--explore-states 0`): its methods were checked on random call sequences only; `%s record %s` checks the port in every state it reaches",
				c.Name, core.Name, moduleDir))
		}
	}
	return notes
}

// CheckNewFile refuses a path `--dot` cannot create: no file name, a folder that does not exist,
// or a file that is there.
func CheckNewFile(path string) error {
	if path == "" || strings.HasSuffix(path, string(filepath.Separator)) || filepath.Base(path) == "." {
		return fmt.Errorf("%s names no file", path)
	}
	if dir := filepath.Dir(path); dir != "" {
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			return fmt.Errorf("the folder %s does not exist: create it first, nothing is created for you", dir)
		}
	}
	if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("%s already exists: remove it or name another file", path)
	}
	return nil
}

// CreateNewFile writes text to a file that must not exist yet; a failed write removes it.
func CreateNewFile(path, text string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%s already exists: remove it or name another file", path)
	}
	if err != nil {
		return fmt.Errorf("creating %s: %w", path, err)
	}
	if _, err := f.WriteString(text); err != nil {
		f.Close()
		os.Remove(path)
		return fmt.Errorf("writing %s: %w", path, err)
	}
	return f.Close()
}

// Dump is the graphs as one JSON line each, for the secret check before anything is shown.
func Dump(graphs []*Graph) string {
	var b strings.Builder
	for _, g := range graphs {
		line, _ := json.Marshal(map[string]any{"class": g.Class, "domain": g.Domain, "states": g.States})
		b.Write(line)
		b.WriteByte('\n')
	}
	return b.String()
}
