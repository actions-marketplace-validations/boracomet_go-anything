package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runCases(t *testing.T, args ...string) (string, error) {
	t.Helper()
	root := NewRoot()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(append([]string{"cases"}, args...))
	err := root.Execute()
	return out.String(), err
}

func TestCasesCommand(t *testing.T) {
	dir := t.TempDir()
	text := `{"fn":"f","args":[1],"ok":1}` + "\n" + `{"fn":"f","args":[1],"ok":1}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "cases.jsonl"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := runCases(t, dir)
	if err != nil || !strings.Contains(out, "2 cases in") || !strings.Contains(out, "f: 2 cases, none threw") {
		t.Fatalf("%q %v", out, err)
	}
	out, err = runCases(t, dir, "--json", "--stats")
	var r struct {
		Cases int              `json:"cases"`
		Stats []map[string]any `json:"stats"`
	}
	if err != nil || json.Unmarshal([]byte(out), &r) != nil || r.Cases != 2 || len(r.Stats) != 1 {
		t.Fatalf("%q %v", out, err)
	}
	if _, err := runCases(t, dir, "--write"); err == nil {
		t.Fatal("--write alone must be refused")
	}
	out, err = runCases(t, dir, "--minimize", "--write")
	if err != nil || !strings.Contains(out, "Wrote cases.jsonl: 1 case left") {
		t.Fatalf("%q %v", out, err)
	}
}
