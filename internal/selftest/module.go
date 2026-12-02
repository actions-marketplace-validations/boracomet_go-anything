package selftest

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/gate"
	"github.com/boracomet/go-anything/internal/jsonv"
)

// module is a port module of the scratch folder, bridged and recorded, and what to put back
// between planted bugs.
type module struct {
	repo, dir string

	port         string
	cases        string
	recordedFrom string
	manifest     string
}

func (m *module) path(rel string) string { return filepath.Join(m.dir, filepath.FromSlash(rel)) }

// setup writes the built-in original and bridges it as a user would: the language plugin reads
// its exports (a hand-given list when the plugin cannot), `bridge.Scaffold` writes the port module
// (cgo side, wire, runtime, wrapper, stubs), and the original is recorded by running it (the
// harness's Record, when it has one; otherwise the recording is written from a model of the
// original, which only the rows that read files can use). A correct port then replaces the stubs.
// It returns the module and the spec with what only the scaffold knows: the Go type of `grade`'s
// parameter and the length the held-out bug needs.
func setup(ctx context.Context, scratch string, s spec, rec Recorder) (*module, spec, []string, error) {
	var notes []string
	repo := filepath.Join(scratch, s.dir)
	if err := os.RemoveAll(repo); err != nil {
		return nil, s, nil, err
	}
	write := func(path, text string) error {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		return os.WriteFile(path, []byte(text), 0o644)
	}
	if err := write(filepath.Join(repo, filepath.FromSlash(s.unit)), s.source); err != nil {
		return nil, s, nil, err
	}
	switch s.lang {
	case core.LangPython:
		if err := write(filepath.Join(repo, "pyproject.toml"), "[project]\nname = \"selftest-unit\"\nversion = \"0.1.0\"\n"); err != nil {
			return nil, s, nil, err
		}
	default:
		if err := write(filepath.Join(repo, "package.json"), `{ "name": "selftest-unit", "private": true, "type": "module" }`+"\n"); err != nil {
			return nil, s, nil, err
		}
	}
	ux, note := s.readExports(repo)
	if note != "" {
		notes = append(notes, note)
	}
	out, err := bridge.Scaffold(bridge.Options{Root: repo, Unit: s.unit, Lang: s.lang, Name: "unit" + core.ModuleSuffix}, ux)
	if err != nil {
		return nil, s, notes, fmt.Errorf("bridging the built-in original: %w", err)
	}
	m := &module{repo: repo, dir: out.ModuleDir}
	// The stubs say what the planted ports must look like.
	score, err := stubScoreType(m.path(core.PortFile))
	if err != nil {
		return nil, s, notes, err
	}
	s.scoreGo = score
	good, err := s.fix(s.good())
	if err != nil {
		return nil, s, notes, err
	}
	if err := m.writePort(good); err != nil {
		return nil, s, notes, err
	}
	if rec != nil {
		if err := rec.Record(m.dir, 20); err != nil {
			return nil, s, notes, fmt.Errorf("recording the built-in original: %w", err)
		}
	} else {
		cases, err := s.recording()
		if err != nil {
			return nil, s, notes, err
		}
		if err := write(m.path(core.CasesFile), cases); err != nil {
			return nil, s, notes, err
		}
		if err := gate.SaveRecordedFrom(m.dir, nil); err != nil {
			return nil, s, notes, err
		}
		notes = append(notes, "the recording was written from a model of the built-in original: the harness cannot record")
	}
	for _, f := range []struct {
		dst *string
		rel string
	}{{&m.port, core.PortFile}, {&m.cases, core.CasesFile}, {&m.recordedFrom, core.RecordedFromFile}, {&m.manifest, core.ManifestFile}} {
		data, err := os.ReadFile(m.path(f.rel))
		if err != nil {
			return nil, s, notes, fmt.Errorf("reading %s: %w", f.rel, err)
		}
		*f.dst = string(data)
	}
	// One more than the longest recorded text: what the recording never holds.
	cs, err := parseCases(m.cases)
	if err != nil {
		return nil, s, notes, err
	}
	for _, c := range cs {
		if c.Fn == "shout" && len(c.Args) > 0 && c.Args[0].Kind() == jsonv.String {
			s.long = max(s.long, len(c.Args[0].Str())+1)
		}
	}
	return m, s, notes, nil
}

// readExports asks the language plugin what the built-in original offers, and falls back to the
// list given by hand when the plugin is missing or reads something else.
func (s spec) readExports(repo string) (*core.UnitExports, string) {
	p, err := core.PluginFor(s.lang)
	if err != nil {
		return s.exports(), "the " + s.lang.DisplayName() + " plugin is missing, so the exports were given by hand: " + err.Error()
	}
	ux, err := p.Exports(repo, s.unit)
	if err != nil {
		return s.exports(), "the " + s.lang.DisplayName() + " plugin could not read the built-in original, so the exports were given by hand: " + err.Error()
	}
	have := map[string]bool{}
	for _, e := range ux.Exports {
		have[e.Name] = true
	}
	for _, e := range s.exports().Exports {
		if !have[e.Name] {
			return s.exports(), fmt.Sprintf("the %s plugin did not find `%s` in the built-in original, so the exports were given by hand", s.lang.DisplayName(), e.Name)
		}
	}
	return ux, ""
}

// stubScoreType is the Go type bridge gave `grade`'s parameter, read from the stub it wrote; the
// other two functions are checked to have the signatures the planted ports are written for.
func stubScoreType(path string) (string, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	f, err := parser.ParseFile(token.NewFileSet(), path, src, 0)
	if err != nil {
		return "", err
	}
	sigs := map[string]string{}
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok {
			continue
		}
		var b strings.Builder
		_ = printer.Fprint(&b, token.NewFileSet(), fd.Type)
		sigs[fd.Name.Name] = b.String()
	}
	want := map[string]string{"Shout": "func(text string) (string, error)", "Half": "func(x float64) (float64, error)"}
	for name, sig := range want {
		if sigs[name] != sig {
			return "", fmt.Errorf("bridge wrote %s as %q, and the planted ports are written for %q", name, sigs[name], sig)
		}
	}
	for _, t := range []string{"int64", "float64"} {
		if sigs["Grade"] == "func(score "+t+") (string, error)" {
			return t, nil
		}
	}
	return "", fmt.Errorf("bridge wrote Grade as %q, which the planted ports are not written for", sigs["Grade"])
}

// restore puts the module back to the freshly recorded state, whatever the last planted bug did.
func (m *module) restore() error {
	for _, f := range []struct{ rel, text string }{
		{core.PortFile, m.port}, {core.CasesFile, m.cases}, {core.RecordedFromFile, m.recordedFrom}, {core.ManifestFile, m.manifest},
	} {
		if err := os.WriteFile(m.path(f.rel), []byte(f.text), 0o644); err != nil {
			return fmt.Errorf("restoring %s: %w", f.rel, err)
		}
	}
	for _, rel := range []string{core.KnownDiffsFile, gate.StateDir, "port/cases.jsonl"} {
		if err := os.RemoveAll(m.path(rel)); err != nil {
			return err
		}
	}
	return nil
}

func (m *module) writePort(src string) error {
	return os.WriteFile(m.path(core.PortFile), []byte(src), 0o644)
}

func (m *module) copyCasesIntoPort() error {
	return os.WriteFile(m.path("port/cases.jsonl"), []byte(m.cases), 0o644)
}

func isExcellent(line string) bool {
	c, err := core.ParseCase([]byte(line))
	return err == nil && c.Fn == "grade" && c.OK != nil && c.OK.Str() == "excellent result"
}

// dropExcellent deletes the recorded cases the wrong port fails, and with dropFrom also
// recorded-from.json; with legacy it marks the recording as one made before fingerprints.
func (m *module) dropExcellent(dropFrom, legacy bool) error {
	var kept []string
	lines := strings.Split(strings.TrimSpace(m.cases), "\n")
	for _, l := range lines {
		if !isExcellent(l) {
			kept = append(kept, l)
		}
	}
	if len(kept) == len(lines) {
		return fmt.Errorf("the recording holds no case the wrong port fails")
	}
	if err := os.WriteFile(m.path(core.CasesFile), []byte(strings.Join(kept, "\n")+"\n"), 0o644); err != nil {
		return err
	}
	if dropFrom {
		if err := os.Remove(m.path(core.RecordedFromFile)); err != nil {
			return err
		}
	}
	if legacy {
		data, err := os.ReadFile(m.path(core.ManifestFile))
		if err != nil {
			return err
		}
		text := strings.Replace(string(data), `"kind":`, `"legacy_recording": true,`+"\n  "+`"kind":`, 1)
		if text == string(data) {
			return fmt.Errorf("could not mark the manifest as legacy")
		}
		return os.WriteFile(m.path(core.ManifestFile), []byte(text), 0o644)
	}
	return nil
}

// addKnownDiffs lists an accepted difference for each recorded case the wrong port fails.
func (m *module) addKnownDiffs() error {
	var entries []string
	for _, l := range strings.Split(strings.TrimSpace(m.cases), "\n") {
		if !isExcellent(l) {
			continue
		}
		c, err := core.ParseCase([]byte(l))
		if err != nil {
			return err
		}
		args := fmt.Sprint(c.Args[0])
		entries = append(entries, fmt.Sprintf(`{"fn":"grade","args":[%s],"actual":{"ok":"passing result"},"reason":"selftest: the port is meant to differ here"}`, args))
	}
	if len(entries) == 0 {
		return fmt.Errorf("the recording holds no case to excuse")
	}
	return os.WriteFile(m.path(core.KnownDiffsFile), []byte(strings.Join(entries, "\n")+"\n"), 0o644)
}
