package selftest

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/gate"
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

// setup writes the built-in original and its port module: the manifest as `bridge` writes it, a
// correct port, the recording of the original, and recorded-from.json. When the harness can
// record (it implements Recorder) it records the original itself.
func setup(scratch string, s spec, rec Recorder) (*module, error) {
	repo := filepath.Join(scratch, s.dir)
	if err := os.RemoveAll(repo); err != nil {
		return nil, err
	}
	m := &module{repo: repo, dir: filepath.Join(repo, core.GoDir, "unit"+core.ModuleSuffix)}
	write := func(path, text string) error {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		return os.WriteFile(path, []byte(text), 0o644)
	}
	if err := write(filepath.Join(repo, filepath.FromSlash(s.unit)), s.source); err != nil {
		return nil, err
	}
	if err := write(m.path("go.mod"), "module selftest_unit_go\n\ngo 1.25\n"); err != nil {
		return nil, err
	}
	if err := s.manifest().Write(m.dir); err != nil {
		return nil, err
	}
	good, err := s.fix(s.good())
	if err != nil {
		return nil, err
	}
	if err := write(m.path(core.PortFile), good); err != nil {
		return nil, err
	}
	if rec != nil {
		if err := rec.Record(m.dir, 20); err != nil {
			return nil, fmt.Errorf("recording the built-in original: %w", err)
		}
	} else {
		cases, err := s.recording()
		if err != nil {
			return nil, err
		}
		if err := write(m.path(core.CasesFile), cases); err != nil {
			return nil, err
		}
		if err := gate.SaveRecordedFrom(m.dir, nil); err != nil {
			return nil, err
		}
	}
	for _, f := range []struct {
		dst *string
		rel string
	}{{&m.port, core.PortFile}, {&m.cases, core.CasesFile}, {&m.recordedFrom, core.RecordedFromFile}, {&m.manifest, core.ManifestFile}} {
		data, err := os.ReadFile(m.path(f.rel))
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", f.rel, err)
		}
		*f.dst = string(data)
	}
	return m, nil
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
