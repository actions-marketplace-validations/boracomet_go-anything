package c_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/analyze"
	"github.com/boracomet/go-anything/internal/core"
	_ "github.com/boracomet/go-anything/internal/lang/c"
)

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for path, text := range files {
		p := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// 5.3.0 (#2078): a folder with more C++ files than `.c` files is not read as C. `analyze` says there
// is no C++ adapter and points at `app record`; `--lang c` still analyzes the `.c` files, with
// that warning.
func TestParity62PostACPlusPlusFolderIsNotAnalyzedAsC(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"a.c": "int one(int x) { return x; }\n", "b.cpp": "int two() { return 2; }\n", "c.cc": "int three() { return 3; }\n",
		"d.hpp": "int four();\n",
	})
	if _, err := analyze.Run(dir, analyze.Options{}); err == nil || !strings.Contains(err.Error(), "no C++ adapter") || !strings.Contains(err.Error(), "app record") {
		t.Errorf("analyze without --lang: %v", err)
	}
	report, err := analyze.Run(dir, analyze.Options{Lang: core.LangC})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, w := range report.Warnings {
		found = found || strings.Contains(w, "no C++ adapter")
	}
	if !found {
		t.Errorf("--lang c: warnings %v", report.Warnings)
	}
	// An ordinary C folder is untouched.
	plain := t.TempDir()
	writeFiles(t, plain, map[string]string{"a.c": "int one(int x) { return x; }\n", "b.c": "int two(int x) { return x; }\n", "a.h": "int one(int);\n"})
	if r, err := analyze.Run(plain, analyze.Options{}); err != nil || len(r.Warnings) != 0 {
		t.Errorf("plain C: %v %v", err, r)
	}
}

// 5.2.0 (#1583): when every export of a C unit stays in C, `analyze` names the first one and the
// reason `bridge` gives if its signature crosses the C ABI fine; for a pointer the signature note stays.
func TestParity62PostAnalyzeNamesTheFirstExportThatStaysInC(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"env.c": "#include <stdlib.h>\nint home_len(int x) { return x + (getenv(\"HOME\") != 0); }\n",
		"ptr.c": "int sum_arr(int *xs, int n) { return xs[0] + n; }\n",
	})
	r, err := analyze.Run(dir, analyze.Options{Lang: core.LangC})
	if err != nil {
		t.Fatal(err)
	}
	notes := map[string]string{}
	for _, u := range r.Units {
		if len(u.Notes) > 0 {
			notes[u.ID] = u.Notes[0]
		}
	}
	if n := notes["env.c"]; !strings.Contains(n, "`home_len`") || !strings.Contains(n, "environment") || !strings.Contains(n, "as a parameter") {
		t.Errorf("env.c: %q", n)
	}
	if n := notes["ptr.c"]; !strings.Contains(n, "shaped for the original's runtime") {
		t.Errorf("ptr.c: %q", n)
	}
}
