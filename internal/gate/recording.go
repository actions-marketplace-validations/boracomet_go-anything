package gate

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/recording"
)

// recordingLines splits a recording the way Rust's str::lines does, which is the way `record`
// counted and hashed it: on `\n`, dropping a `\r` before it and the empty piece after a
// closing newline.
func recordingLines(text string) []string {
	if text == "" {
		return nil
	}
	parts := strings.Split(text, "\n")
	if parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	for i, p := range parts {
		parts[i] = strings.TrimSuffix(p, "\r")
	}
	return parts
}

// verification is what verifyRecording found out about a recording.
type verification struct {
	// Problems are reasons the recording cannot be trusted; any one fails the gate.
	Problems []string
	// Notes are things the verdict must say although they do not fail it.
	Notes []string
	// Cases are the recorded cases in cases.jsonl.
	Cases int
	// Generated and Dropped are the cases `record` asked the generator for and the ones it
	// could not record, when it said.
	Generated, Dropped *uint64
	// Legacy: the recording is marked as one made before fingerprints, so the stale and edit
	// checks did not run.
	Legacy bool
}

// readRaw reads a JSON file into a jsonv.Value.
func readRaw(path string) (jsonv.Value, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return jsonv.Value{}, false
	}
	v, err := jsonv.Parse(data)
	if err != nil || v.Kind() != jsonv.Object {
		return jsonv.Value{}, false
	}
	return v, true
}

func uintField(v jsonv.Value, key string) (uint64, bool) {
	f, ok := v.Get(key)
	if !ok || f.Kind() != jsonv.Number {
		return 0, false
	}
	n, ok := f.Int()
	if !ok || n < 0 {
		return 0, false
	}
	return uint64(n), true
}

// legacyMarked: `"legacy_recording": true` in go-anything.json marks a recording made before
// recorded-from.json kept fingerprints. core.Manifest does not carry the field, so it is read
// from the file.
func legacyMarked(moduleDir string) bool {
	v, ok := readRaw(filepath.Join(moduleDir, core.ManifestFile))
	if !ok {
		return false
	}
	f, ok := v.Get("legacy_recording")
	return ok && f.Bool()
}

// verifyRecording decides whether the recording can be trusted: recorded-from.json is there and
// readable, the original has not changed since, no recorded line was edited or removed, the
// recording is not empty, no case was dropped, and with perExport every exported function has
// a recorded case. A missing or unreadable recorded-from.json is a failure, not "nothing to
// check": deleting it must not switch the other checks off. The zero verification (no problem)
// is returned when there is no cases.jsonl at all; the behavior check reports "no recorded
// cases" itself.
func verifyRecording(moduleDir string, m *core.Manifest, orig Original, perExport bool, acceptDropped *uint64) verification {
	var v verification
	data, err := os.ReadFile(filepath.Join(moduleDir, core.CasesFile))
	if err != nil {
		if _, serr := os.Stat(filepath.Join(moduleDir, core.RecordedFromFile)); serr == nil {
			// A recording that was made and whose cases are gone is not "nothing recorded".
			v.Problems = append(v.Problems, fmt.Sprintf("%s is missing although %s says a recording was made: run `%s record %s` again", core.CasesFile, core.RecordedFromFile, core.Name, moduleDir))
		}
		return v
	}
	text := string(data)
	all := recordingLines(text)
	var lines []string
	for _, l := range all {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, l)
		}
	}
	v.Cases = len(lines)
	legacy := legacyMarked(moduleDir)
	record := fmt.Sprintf("`%s record %s`", core.Name, moduleDir)
	unverifiable := func(what string) string {
		return fmt.Sprintf("%s, so the recording cannot be verified: the original may have changed or %s may have been edited. Run %s again; only a recording made by an older %s may be marked `\"legacy_recording\": true` in %s",
			what, core.CasesFile, record, core.Name, core.ManifestFile)
	}
	saved, ok := readRaw(filepath.Join(moduleDir, core.RecordedFromFile))
	switch {
	case !ok:
		if legacy {
			v.Legacy = true
		} else {
			v.Problems = append(v.Problems, unverifiable(core.RecordedFromFile+" is missing or unreadable"))
		}
	default:
		if g, ok := uintField(saved, "generated"); ok {
			v.Generated = &g
		}
		if d, ok := uintField(saved, "dropped"); ok {
			v.Dropped = &d
		}
		fp, hasFp := saved.Get("fingerprint")
		n, hasN := uintField(saved, "cases")
		hash, hasHash := saved.Get("cases_hash")
		if !(hasFp && fp.Kind() == jsonv.String && hasN && hasHash && hash.Kind() == jsonv.String) {
			if legacy {
				v.Legacy = true
			} else {
				v.Problems = append(v.Problems, unverifiable(core.RecordedFromFile+" has no fingerprint or case hash"))
			}
		} else {
			now, _, ferr := orig.Fingerprint(m, moduleDir)
			switch {
			case ferr != nil && !os.IsNotExist(unwrapPathError(ferr)):
				v.Problems = append(v.Problems, fmt.Sprintf("the original unit %s exists but could not be read, so the stale-recording check could not run: %v", m.Unit, ferr))
			case ferr != nil:
				v.Notes = append(v.Notes, fmt.Sprintf("the original unit %s was not found, so the stale-recording check did not run", m.Unit))
			default:
				// The digests name the files and catch a change the 64-bit fingerprint misses.
				var digests map[string]string
				if d, ok := saved.Get("file_sha256"); ok && d.Kind() == jsonv.Object {
					digests = map[string]string{}
					for _, mem := range d.Members() {
						digests[mem.Key] = mem.Value.Str()
					}
				}
				snap := recording.Snapshot{Hash: now}
				if digests != nil {
					if s, ok := recording.TakeSnapshot(moduleDir, m); ok {
						snap = s
						snap.Hash = now
					} else {
						digests = nil
					}
				}
				if why := recording.StaleAgainst(moduleDir, m, fp.Str(), digests, snap); why != "" {
					v.Problems = append(v.Problems, why)
				}
			}
			if note := recording.RuntimeNote(moduleDir, m); note != "" {
				v.Notes = append(v.Notes, note)
			}
			if uint64(len(all)) < n || recording.CasesHash([]byte(text), int(n)) != hash.Str() {
				v.Problems = append(v.Problems, fmt.Sprintf("%s changed since `record` wrote it: its %d recorded lines were edited or removed (appending cases is fine); record again instead of editing the recording", core.CasesFile, n))
			}
		}
		if was, ok := saved.Get("loosened"); ok && was.Kind() == jsonv.Object {
			var tol *float64
			if t, ok := was.Get("float_tolerance"); ok && t.Kind() == jsonv.Number {
				f, _ := t.Float()
				tol = tolPtr(f)
			}
			keyOrder := false
			if k, ok := was.Get("ignore_key_order"); ok {
				keyOrder = k.Bool()
			}
			if !floatPtrEqual(tol, tolPtr(m.FloatTolerance)) || keyOrder != m.IgnoreKeyOrder {
				v.Problems = append(v.Problems, fmt.Sprintf("the comparison was loosened after `record`: float tolerance %s -> %s, key order ignored %t -> %t; record again with the setting you mean, so the recording and its verdicts agree",
					showTolerance(tol), showTolerance(tolPtr(m.FloatTolerance)), keyOrder, m.IgnoreKeyOrder))
			}
			if msg, ok := was.Get("messages"); ok && msg.Bool() && !m.Messages {
				v.Problems = append(v.Problems, "the comparison was loosened after `record`: error messages were compared and no longer are; record again with the setting you mean, so the recording and its verdicts agree")
			}
		}
	}
	if len(lines) == 0 {
		v.Problems = append(v.Problems, fmt.Sprintf("%s holds no recorded case: run %s (a port checked against nothing proves nothing)", core.CasesFile, record))
	}
	var accepted uint64
	if acceptDropped != nil {
		accepted = *acceptDropped
	}
	if v.Dropped != nil && *v.Dropped > accepted {
		gen := "some"
		if v.Generated != nil {
			gen = fmt.Sprint(*v.Generated)
		}
		v.Problems = append(v.Problems, fmt.Sprintf("`record` could not record %d of the %s cases it generated (the driver could not encode, decode or finish them), so the port is not checked on them: change the inputs or the original so they record, then %s again; if you have looked at them and they cannot be recorded, `%s gate %s --accept-dropped %d` says so in the verdict and the audit log", *v.Dropped, gen, record, core.Name, moduleDir, *v.Dropped))
	}
	if perExport && len(lines) > 0 {
		haveFn, haveClass := map[string]bool{}, map[string]bool{}
		for _, l := range lines {
			c, err := core.ParseCase([]byte(l))
			if err != nil {
				continue
			}
			haveFn[c.Fn] = true
			for _, mem := range c.Extra {
				if mem.Key == "class" && mem.Value.Kind() == jsonv.String {
					haveClass[mem.Value.Str()] = true
				}
			}
		}
		var missing []string
		for _, e := range m.Exports {
			if !haveFn[e.Name] {
				missing = append(missing, e.Name)
			}
		}
		for _, c := range m.Classes {
			if !haveClass[c.Name] {
				missing = append(missing, c.Name)
			}
		}
		if len(missing) > 0 {
			v.Problems = append(v.Problems, fmt.Sprintf("no recorded case for %s: a port nothing checks proves nothing; give inputs with `%s record %s --inputs <file>`, or keep the function in the original", strings.Join(missing, ", "), core.Name, moduleDir))
		}
	}
	if v.Legacy {
		v.Notes = append(v.Notes, "legacy recording: no fingerprint or case hash, so the stale and edited-recording checks did not run")
	}
	return v
}

func unwrapPathError(err error) error {
	for err != nil {
		if pe, ok := err.(*os.PathError); ok {
			return pe.Err
		}
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return err
		}
		err = u.Unwrap()
	}
	return err
}

func floatPtrEqual(a, b *float64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func showTolerance(t *float64) string {
	if t == nil {
		return "none"
	}
	return fmt.Sprint(*t)
}

// recordingCheck is the recording's own check: it can be trusted, and it did not shrink since
// the last passing gate. It is absent (nil) when there is no cases.jsonl at all.
func recordingCheck(moduleDir string, m *core.Manifest, orig Original, base *Baseline, opts Options, notes *[]string) *Check {
	if _, err := os.Stat(filepath.Join(moduleDir, core.CasesFile)); err != nil {
		if _, err := os.Stat(filepath.Join(moduleDir, core.RecordedFromFile)); err != nil {
			return nil
		}
	}
	v := verifyRecording(moduleDir, m, orig, true, opts.AcceptDropped)
	problems := append([]string(nil), v.Problems...)
	if base != nil && base.RecordedCases != nil && v.Cases < *base.RecordedCases {
		if opts.AcceptSmallerRecording {
			*notes = append(*notes, fmt.Sprintf("the recording has %d cases, %d at the last passing gate: accepted with --accept-smaller-recording", v.Cases, *base.RecordedCases))
		} else {
			problems = append(problems, fmt.Sprintf("the recording shrank: %d cases at the last passing gate, %d now. A port passes more easily against fewer cases; if the original really lost behavior, `%s gate %s --accept-smaller-recording` says so in the verdict", *base.RecordedCases, v.Cases, core.Name, moduleDir))
		}
	}
	if v.Dropped != nil && *v.Dropped > 0 && len(problems) == 0 {
		*notes = append(*notes, fmt.Sprintf("record could not record %d generated cases: accepted with --accept-dropped", *v.Dropped))
	}
	*notes = append(*notes, v.Notes...)
	how := "; this recording does not say how many cases record dropped"
	if v.Generated != nil && v.Dropped != nil {
		how = fmt.Sprintf("; record generated %d and dropped %d", *v.Generated, *v.Dropped)
	}
	c := Check{Name: "recording"}
	if len(problems) == 0 {
		legacy := ""
		if v.Legacy {
			legacy = " (legacy recording: not verified)"
		}
		c.Detail = fmt.Sprintf("%s recorded, unchanged since `record` wrote it, from an original that has not changed%s%s", count(v.Cases, "case"), legacy, how)
		return &c
	}
	c.Status = Fail
	c.Detail = strings.Join(problems, "\n")
	c.Fix = fmt.Sprintf("%s record %s", core.Name, moduleDir)
	return &c
}

// knownDiffs reads known-diffs.jsonl with recording.KnownDiffs, the reader every command uses: a
// missing file is no entries; a malformed one is an error, never "no entries".
func knownDiffs(moduleDir string) ([]jsonv.Value, error) { return recording.KnownDiffs(moduleDir) }

// tolPtr reads the manifest's float tolerance: 0 is no tolerance, as `omitempty` writes it.
func tolPtr(f float64) *float64 {
	if f == 0 {
		return nil
	}
	return &f
}

// SaveRecordedFrom writes recorded-from.json for the recording as it stands, with
// recording.SaveRecordedFrom: for the callers that make a recording without `record` (selftest
// when the harness cannot record, the tests of the checks). A nil orig reads the original with
// tree-sitter.
func SaveRecordedFrom(moduleDir string, orig Original) error {
	if orig == nil {
		orig = SourceOriginal{}
	}
	m, err := core.ReadManifest(moduleDir)
	if err != nil {
		return err
	}
	hash, files, err := orig.Fingerprint(m, moduleDir)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(filepath.Join(moduleDir, core.CasesFile))
	if err != nil {
		return err
	}
	n := len(recordingLines(string(data)))
	return recording.SaveRecordedFrom(moduleDir, m, hash, files, recording.RecordedFrom{Generated: n})
}
