// Package contract treats a recording as the contract shared by the original and its port:
// one side validates the recording and prints a SHA-256 over the files that define it, the
// other, given that digest, runs the built Go bridge against the same recording. The digest
// travels between the two checks (two CI jobs, two machines); a digest the port supplies about
// itself is never trusted. Ported from rust-anything's src/contract.rs (MIT).
package contract

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/recording"
	"github.com/boracomet/go-anything/internal/state"
)

// Schema is the `schema` of a Report.
var Schema = state.Schema("contract")

// Files are the files the digest covers, in order: what was bridged, the recording, what it was
// made from and the pinned clock. A missing file is part of the digest as absent, never as empty.
var Files = []string{core.ManifestFile, core.CasesFile, core.RecordedFromFile, core.PinnedFile}

// Report is the answer of `contract`.
type Report struct {
	Schema    string   `json:"schema"`
	Side      string   `json:"side"` // `original` or `go`
	SHA256    string   `json:"sha256"`
	Language  string   `json:"language"`
	Bridge    string   `json:"bridge"`
	Functions []string `json:"functions"`
	Classes   []string `json:"classes"`
	Cases     int      `json:"cases"`
	Matched   *int     `json:"matched"`
	Missing   []string `json:"missing"`
	Notes     []string `json:"notes"`
	Passed    bool     `json:"passed"`
}

// Fingerprint is the SHA-256 of Files in dir. Each file contributes its name and the SHA-256 of
// its bytes, so one file's tail cannot be traded for another's head.
func Fingerprint(dir string) (string, error) {
	h := sha256.New()
	h.Write([]byte(core.Name + "/contract@1\x00"))
	for _, name := range Files {
		h.Write([]byte(name))
		h.Write([]byte{0})
		path := filepath.Join(dir, name)
		fi, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			h.Write([]byte{0})
			continue
		}
		if err != nil {
			return "", err
		}
		if !fi.Mode().IsRegular() {
			return "", fmt.Errorf("%s is not a regular file", path)
		}
		f, err := os.Open(path)
		if err != nil {
			return "", err
		}
		fh := sha256.New()
		_, err = io.Copy(fh, f)
		f.Close()
		if err != nil {
			return "", fmt.Errorf("reading %s: %w", path, err)
		}
		h.Write([]byte{1})
		h.Write(fh.Sum(nil))
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Check validates the recording and issues the digest when expected is empty; with a digest, it
// refuses a folder that does not hash to it and runs the built port against the recording.
func Check(ctx context.Context, dir, expected string) (*Report, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	m, err := core.ReadManifest(dir)
	if err != nil {
		return nil, err
	}
	ctx, unlock, err := recording.LockRecording(ctx, dir)
	if err != nil {
		return nil, err
	}
	defer unlock()
	digest, err := Fingerprint(dir)
	if err != nil {
		return nil, err
	}
	if expected != "" && digest != expected {
		return nil, errors.New("contract digest mismatch. Review the original recording and bridge manifest before replay")
	}
	if len(m.Exports) == 0 && len(m.Classes) == 0 {
		return nil, errors.New("contract has no exports")
	}
	r := &Report{Schema: Schema, Side: "original", SHA256: digest, Language: string(m.Language), Bridge: string(m.Kind),
		Functions: []string{}, Classes: []string{}, Missing: []string{}, Notes: []string{}}
	if expected != "" {
		r.Side = "go"
	}
	for _, f := range m.Exports {
		r.Functions = append(r.Functions, f.Name)
	}
	for _, c := range m.Classes {
		r.Classes = append(r.Classes, c.Name)
	}
	if expected == "" {
		rf, err := recording.ReadRecordedFrom(dir)
		if err != nil {
			return nil, fmt.Errorf("%s is missing or unreadable, so the recording cannot be verified: record again (%v)", core.RecordedFromFile, err)
		}
		if why := recording.CasesTampered(dir); why != "" {
			return nil, errors.New(why)
		}
		if why := recording.Stale(dir, m); why != "" {
			return nil, errors.New(why)
		}
		cases, err := core.ReadCases(dir)
		if err != nil {
			return nil, err
		}
		if len(cases) == 0 || rf.Fingerprint == "" {
			return nil, errors.New("record the original with fingerprints and at least one case")
		}
		r.Cases = len(cases)
		r.Passed = true
	} else {
		out, err := harness.DiffExact(ctx, dir, core.DiffOptions{})
		if err != nil {
			return nil, err
		}
		matched := out.Passed
		r.Cases, r.Matched = out.Total, &matched
		r.Missing = append(r.Missing, out.Missing...)
		r.Notes = append(r.Notes, out.Notes...)
		r.Notes = append(r.Notes, out.Problems...)
		r.Passed = out.Failed == 0 && len(out.Missing) == 0 && len(out.Problems) == 0 && out.Passed == out.Total
	}
	again, err := Fingerprint(dir)
	if err != nil {
		return nil, err
	}
	if again != digest {
		return nil, errors.New("the contract changed during verification")
	}
	return r, nil
}
