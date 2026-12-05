package selftest

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
)

// keepPlant is a function `bridge` must keep in the original, because a wrong port of it would
// pass `diff` and `gate`: one that returns a closure (a port returning a constant compares
// equal on the plain values recorded), or a C function that prints through `putc` (a port that
// prints nothing has nothing to differ in). The row is caught when bridge keeps the function,
// and NOT CAUGHT when it would hand the function to a port.
type keepPlant struct {
	id   string
	bug  string
	lang core.Lang
	// file is the original's file, relative to the repository; source is its text, with fn and
	// one function that can cross (bridge refuses a unit where nothing can).
	file, source string
	fn           string
	// project is the file that makes the folder a project of the language, and its text.
	project, projectText string
}

var keepPlants = []keepPlant{
	{id: "bridges-a-closure", bug: "a function that returns a `lambda` is bridged (a constant port would pass)", lang: core.LangPython,
		file: "closure_unit.py", fn: "make_adder",
		source:  "def make_adder(n: int):\n    return lambda x: x + n\n\n\ndef twice(n: int) -> int:\n    return n * 2\n",
		project: "pyproject.toml", projectText: "[project]\nname = \"selftest-closure\"\nversion = \"0.1.0\"\n"},
	{id: "bridges-an-inner-def", bug: "a function that returns its inner `def` is bridged (a constant port would pass)", lang: core.LangPython,
		file: "inner_unit.py", fn: "make_scaler",
		source:  "def make_scaler(n: int):\n    def scale(x):\n        return x * n\n    return scale\n\n\ndef twice(n: int) -> int:\n    return n * 2\n",
		project: "pyproject.toml", projectText: "[project]\nname = \"selftest-inner\"\nversion = \"0.1.0\"\n"},
	{id: "bridges-a-putc-printer", bug: "a C function that prints with `putc` is bridged (a port printing nothing would pass)", lang: core.LangC,
		file: "src/unit.c", fn: "banner",
		source: "#include <stdio.h>\n\nint banner(int n) {\n    for (int i = 0; i < n; i++) {\n        putc('*', stdout);\n    }\n    return n;\n}\n\n" +
			"int twice(int n) {\n    return n * 2;\n}\n"},
}

// KeepIDs are the ids of the rows that check what `bridge` keeps, in the order they run.
func KeepIDs() []string {
	ids := make([]string, len(keepPlants))
	for i, p := range keepPlants {
		ids[i] = p.id
	}
	return ids
}

// runKeepPlants checks the keep plants of one language; they need no harness and no toolchain,
// only the language plugin and bridge.
func runKeepPlants(scratch string, l core.Lang, only []string, progress func(string)) []Row {
	var rows []Row
	if slices.ContainsFunc(keepPlants, func(p keepPlant) bool { return p.lang == l }) && progress != nil {
		progress(fmt.Sprintf("%s: checking what bridge keeps", l.DisplayName()))
	}
	for _, p := range keepPlants {
		if p.lang != l || (len(only) > 0 && !slices.Contains(only, p.id)) {
			continue
		}
		row := Row{Language: l.DisplayName(), ID: p.id, Bug: p.bug}
		reason, err := keptBy(scratch, p)
		switch {
		case err != nil:
			row.Status, row.By, row.Detail = Unexpected, "the selftest itself", err.Error()
		case reason == "":
			row.Status, row.By = NotCaught, "nothing (bridge handed it to the port)"
		default:
			row.Status, row.By, row.Detail = Caught, "bridge", fmt.Sprintf("`%s` kept: %s", p.fn, reason)
		}
		rows = append(rows, row)
	}
	return rows
}

// keptBy bridges the plant's file in a folder of its own and returns why bridge kept the
// function, or "" when it bridged it.
func keptBy(scratch string, p keepPlant) (string, error) {
	repo := filepath.Join(scratch, "keep-"+p.id)
	if err := os.RemoveAll(repo); err != nil {
		return "", err
	}
	files := map[string]string{p.file: p.source}
	if p.project != "" {
		files[p.project] = p.projectText
	}
	for rel, text := range files {
		path := filepath.Join(repo, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			return "", err
		}
	}
	plugin, err := core.PluginFor(p.lang)
	if err != nil {
		return "", fmt.Errorf("the %s plugin is missing: %w", p.lang.DisplayName(), err)
	}
	ux, err := plugin.Exports(repo, p.file)
	if err != nil {
		return "", fmt.Errorf("reading %s: %w", p.file, err)
	}
	out, err := bridge.Scaffold(bridge.Options{Root: repo, Unit: p.file, Lang: p.lang, Name: "keep" + core.ModuleSuffix}, ux)
	if err != nil {
		return "", fmt.Errorf("bridging %s: %w", p.file, err)
	}
	for _, k := range out.Manifest.Kept {
		if k.Name == p.fn {
			return k.Reason, nil
		}
	}
	for _, e := range out.Manifest.Exports {
		if e.Name == p.fn {
			return "", nil
		}
	}
	names := []string{}
	for _, e := range out.Manifest.Exports {
		names = append(names, e.Name)
	}
	return "", fmt.Errorf("bridge neither kept nor bridged `%s` (bridged: %s)", p.fn, strings.Join(names, ", "))
}
