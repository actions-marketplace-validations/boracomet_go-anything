package mcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProfileToolPprofValidationAndImport(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "calc.py"), []byte("def run(x):\n    return step(x)\ndef step(x):\n    return x + 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pbPath := filepath.Join(t.TempDir(), "cpu.pb")
	if err := os.WriteFile(pbPath, []byte("stub"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Check commandLine and validation for pprof + strip_prefix.
	s := New(Config{})
	profTool, ok := s.tool("profile")
	if !ok {
		t.Fatal("profile tool missing")
	}
	validArgs, err := parseArguments(json.RawMessage(`{"root":` + q(dir) + `,"pprof":` + q(pbPath) + `,"lang":"python","strip_prefix":"/app"}`))
	if err != nil {
		t.Fatal(err)
	}
	argv, err := commandLine(profTool, validArgs)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateToolArgs("profile", validArgs); err != nil {
		t.Fatalf("valid pprof args rejected: %v", err)
	}
	joined := strings.Join(argv, " ")
	if !strings.Contains(joined, "--pprof="+pbPath) || !strings.Contains(joined, "--strip-prefix=/app") || !strings.Contains(joined, "--json") {
		t.Fatalf("unexpected argv: %s", joined)
	}

	// Refusals: stdin "-", pprof + command, pprof + empty command, directory, strip_prefix without pprof, neither pprof nor command.
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"stdin", `{"root":` + q(dir) + `,"pprof":"-","lang":"python"}`, "stdin"},
		{"both", `{"root":` + q(dir) + `,"pprof":` + q(pbPath) + `,"command":["python3","calc.py"]}`, "cannot be combined"},
		{"both_empty", `{"root":` + q(dir) + `,"pprof":` + q(pbPath) + `,"command":[]}`, "cannot be combined"},
		{"dir", `{"root":` + q(dir) + `,"pprof":` + q(dir) + `}`, "regular file"},
		{"strip_without_pprof", `{"root":` + q(dir) + `,"command":["python3","calc.py"],"strip_prefix":"/app"}`, "needs `pprof`"},
		{"missing_both", `{"root":` + q(dir) + `}`, "nonempty array"},
		{"empty_cmd", `{"root":` + q(dir) + `,"command":[]}`, "nonempty array"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			args, err := parseArguments(json.RawMessage(tc.raw))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := commandLine(profTool, args); err != nil {
				if !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("commandLine err = %v, want %q", err, tc.want)
				}
				return
			}
			err = validateToolArgs("profile", args)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("validateToolArgs err = %v, want %q", err, tc.want)
			}
		})
	}
}
