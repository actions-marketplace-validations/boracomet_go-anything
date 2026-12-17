// Package pin is the pinned clock and random numbers of `record --pin-clock`, so units that read
// them can be recorded and diffed (rust-anything's `pin.rs`).
//
// The setting lives in pinned.json next to the recording. While it is there, `record`, `diff`,
// `fuzz` and `gate` start the original and the port with GO_ANYTHING_NOW_MS, GO_ANYTHING_SEED
// and TZ=UTC. The JS and Python drivers replace the clock (`Date.now()`, `new Date()`;
// `time.time`, `datetime.now`) with that instant and the random numbers (`Math.random`; the
// `random` module) with mulberry32 from that seed (JS and Python below). Before each case they
// restart the generator and set GO_ANYTHING_CASE, so a case's numbers do not depend on the cases
// before it. The port reproduces both with the helper in the pinned folder (HelperGo), which
// `record --pin-clock` writes into the port module.
package pin

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
)

const (
	// File is pinned.json, in the port module.
	File = core.PinnedFile
	// EnvNowMs is the instant every clock read returns, in milliseconds since the Unix epoch.
	EnvNowMs = "GO_ANYTHING_NOW_MS"
	// EnvSeed is the mulberry32 seed every case starts from. It is the variable `fuzz
	// --generator` gets its seed in too, as in the reference; a run that is not pinned clears it.
	EnvSeed = core.EnvSeed
	// EnvCase is the index of the case running, which the drivers change before each case.
	EnvCase = "GO_ANYTHING_CASE"
	// HelperPath is where `record --pin-clock` writes the port's helper, relative to the port
	// module: package `pinned`, imported from port/port.go as "<module>/pinned".
	HelperPath = "pinned/pinned.go"
)

// HelperGo is the port's helper, pinned/pinned.go. It is the package in this folder, so it is
// compiled and tested here before it is written anywhere.
//
//go:embed pinned/pinned.go
var HelperGo []byte

// Pin is what pinned.json holds.
type Pin struct {
	// NowMs is the milliseconds since the Unix epoch that every clock read returns.
	NowMs int64 `json:"now_ms"`
	// Seed is the mulberry32 seed every case starts from.
	Seed uint32 `json:"seed"`
}

// Default is the reference's: 2023-11-14T22:13:20Z and seed 1.
func Default() Pin { return Pin{NowMs: 1_700_000_000_000, Seed: 1} }

// Supported is nil when pinning reaches this port module's original and port: the Node and
// Python drivers, and a port that reads the variables through its helper.
func Supported(m *core.Manifest) error {
	_, err := Pinners.For(m.Language, m, "")
	return err
}

// Pinner is how a language's record and diff driver pins the clock and random numbers: the code
// that takes the place of the driver's DriverMarker line. A language registers one from an init
// function in its own file (python.go, ts.go).
type Pinner interface {
	DriverCode() string
}

// Pinners are the registered languages' Pinner parts.
var Pinners = core.NewRegistry[Pinner](core.StepPin, func(l core.Lang, have []core.Lang) string {
	return fmt.Sprintf("`--pin-clock` covers %s units; this port module is %s", core.ShortList(core.InOrder(have)), l.DisplayName())
})

// DriverCode is the pinning code of a language's driver, "" for a language without a Pinner
// (Supported refuses to pin it).
func DriverCode(lang core.Lang) string {
	if p, ok := Pinners.Lookup(lang); ok {
		return p.DriverCode()
	}
	return ""
}

// Load is the module's pinned values, or nil when it records with the real clock.
func Load(moduleDir string) (*Pin, error) {
	path := filepath.Join(moduleDir, File)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var p Pin
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, fmt.Errorf("reading %s (`now_ms`, `seed`): %w", path, err)
	}
	return &p, nil
}

// Set turns pinning on (keeping values already chosen) or off. Turning it on writes the port's
// helper when the module has none yet, and returns its path then. Turning it off leaves the
// helper: the port may still import it.
func Set(moduleDir string, on bool) (string, error) {
	path := filepath.Join(moduleDir, File)
	if !on {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		return "", nil
	}
	m, err := core.ReadManifest(moduleDir)
	if err != nil {
		return "", err
	}
	if err := Supported(m); err != nil {
		return "", err
	}
	p, err := Load(moduleDir)
	if err != nil {
		return "", err
	}
	if p == nil {
		d := Default()
		p = &d
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return "", err
	}
	if err := writeWhole(path, append(data, '\n')); err != nil {
		return "", err
	}
	helper := filepath.Join(moduleDir, filepath.FromSlash(HelperPath))
	if _, err := os.Stat(helper); err == nil {
		return "", nil
	}
	if err := os.MkdirAll(filepath.Dir(helper), 0o755); err != nil {
		return "", err
	}
	if err := writeWhole(helper, HelperGo); err != nil {
		return "", err
	}
	return helper, nil
}

// writeWhole replaces path in one step, so a stopped run never leaves it empty or cut.
func writeWhole(path string, data []byte) error {
	tmp := fmt.Sprintf("%s.%d.tmp", path, os.Getpid())
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// ImportPath is the helper's import path in the port module: "<module>/pinned".
func ImportPath(moduleDir string) string {
	module := "<module>"
	if data, err := os.ReadFile(filepath.Join(moduleDir, "go.mod")); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "module "); ok {
				module = strings.Trim(strings.TrimSpace(rest), `"`)
				break
			}
		}
	}
	return module + "/" + filepath.ToSlash(filepath.Dir(HelperPath))
}

// Environ is env for a driver of this module: without any pinned variable it holds (so a value
// left in the caller's shell cannot change a recording), plus the pinned ones when p is set.
func Environ(env []string, p *Pin) []string {
	out := make([]string, 0, len(env)+4)
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		if k == EnvNowMs || k == EnvSeed || k == EnvCase || (p != nil && k == "TZ") {
			continue
		}
		out = append(out, kv)
	}
	if p != nil {
		out = append(out, fmt.Sprintf("%s=%d", EnvNowMs, p.NowMs), fmt.Sprintf("%s=%d", EnvSeed, p.Seed), "TZ=UTC")
	}
	return out
}

// Snapshot is what Set changes (pinned.json and the helper), as it was, so a `record` that fails
// can put it back with the old recording.
type Snapshot []struct {
	path string
	data []byte
	had  bool
}

// Save takes the snapshot.
func Save(moduleDir string) (Snapshot, error) {
	var s Snapshot
	for _, rel := range []string{File, HelperPath} {
		p := filepath.Join(moduleDir, filepath.FromSlash(rel))
		data, err := os.ReadFile(p)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("cannot read %s: %w", p, err)
		}
		s = append(s, struct {
			path string
			data []byte
			had  bool
		}{p, data, err == nil})
	}
	return s, nil
}

// PutBack writes the files back as they were.
func (s Snapshot) PutBack() error {
	var errs []error
	for _, f := range s {
		if f.had {
			if now, err := os.ReadFile(f.path); err == nil && bytes.Equal(now, f.data) {
				continue
			}
			err := os.MkdirAll(filepath.Dir(f.path), 0o755)
			if err == nil {
				err = os.WriteFile(f.path, f.data, 0o644)
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("%s was not put back as it was before this run: %w", f.path, err))
			}
		} else if err := os.Remove(f.path); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, fmt.Errorf("%s, which this run wrote, was not removed: %w", f.path, err))
		}
	}
	if removed := filepath.Dir(s[len(s)-1].path); !s[len(s)-1].had {
		os.Remove(removed) // the pinned folder, when it is empty again
	}
	return errors.Join(errs...)
}

// DriverMarker is the line of a driver that JS or Python takes the place of.
const DriverMarker = "go-anything: pinned clock goes here"
