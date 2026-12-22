package fuzz_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/fuzz"
)

// A shadow journal stands in for generated inputs: duplicates and calls the recording holds are
// not new, a call the original answers differently twice is not compared (the port cannot be
// blamed for it), and only a stable difference counts and, with --keep, is kept.
func TestJournalReplaysOnlyStableDifferencesAndKeepsThem(t *testing.T) {
	repo, mod := bridged(t)
	setPort(t, mod, "zzz")
	// The original becomes random for texts that start with "rand", after the recording was made.
	src, err := os.ReadFile(filepath.Join(repo, "textkit.py"))
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(string(src), "    return text + \"!\"", "    if text.startswith(\"rand\"):\n        import random\n        return text + str(random.random())\n    return text + \"!\"", 1)
	if changed == string(src) {
		t.Fatal("the original changed: plant the randomness elsewhere")
	}
	if err := os.WriteFile(filepath.Join(repo, "textkit.py"), []byte(changed), 0o644); err != nil {
		t.Fatal(err)
	}
	journal := filepath.Join(t.TempDir(), "j.jsonl")
	lines := strings.Join([]string{
		`{"fn":"shout","args":["zzz abc"]}`,
		`{"fn":"shout","args":["fine"]}`,
		`{"fn":"clamp","args":[98765,1,4321]}`,
		`{"fn":"shout","args":["zzz abc"]}`, // a duplicate
		``,
		`{"fn":"shout","args":["rand om"]}`,
	}, "\n")
	if err := os.WriteFile(journal, []byte(lines+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := readCasesFile(t, mod)

	out := run(t, fuzz.Options{ModuleDir: mod, Cases: 1, Journal: journal})
	j := out.Journal
	if j == nil || j.Lines != 5 || j.New != 4 || j.Unstable != 1 {
		t.Fatalf("journal %+v\n%s", j, out.Text())
	}
	if out.Cases != 3 || out.Failed != 1 || out.Passed != 2 || out.Kept != 0 {
		t.Fatalf("%+v\n%s", out, out.Text())
	}
	if !strings.Contains(out.Text(), "1 call not compared: the original answered differently when asked twice") {
		t.Errorf("the unstable call is not said:\n%s", out.Text())
	}
	if string(before) != string(readCasesFile(t, mod)) {
		t.Fatal("without --keep the recording changed")
	}

	kept := run(t, fuzz.Options{ModuleDir: mod, Cases: 1, Journal: journal, Keep: fuzz.KeepMismatches})
	if kept.Kept != 1 || kept.Failed != 1 {
		t.Fatalf("%+v\n%s", kept, kept.Text())
	}
	added := string(readCasesFile(t, mod))[len(before):]
	if strings.Count(added, "\n") != 1 || !strings.Contains(added, `"args":["zzz abc"]`) || strings.Contains(added, "rand om") || strings.Contains(added, "98765") {
		t.Errorf("--keep must append only the stable failing call:\n%s", added)
	}
	// The kept call is in the recording now and not new; the calls that matched were not kept.
	again := run(t, fuzz.Options{ModuleDir: mod, Cases: 1, Journal: journal})
	if again.Journal.New != 3 || again.Cases != 2 || again.Failed != 0 {
		t.Errorf("%+v\n%s", again.Journal, again.Text())
	}
}

// A journal is an app's real calls: those --keep puts into the recording, which is meant to be
// committed, are looked at for personal data. The warning names the line and never the value.
func TestJournalWarnsOfPersonalDataItKeeps(t *testing.T) {
	_, mod := bridged(t)
	setPort(t, mod, "zzz")
	journal := filepath.Join(t.TempDir(), "j.jsonl")
	lines := `{"fn":"shout","args":["zzz erika@corp-mail.com"]}` + "\n" + `{"fn":"shout","args":["zzz plain"]}` + "\n"
	if err := os.WriteFile(journal, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
	if out := run(t, fuzz.Options{ModuleDir: mod, Cases: 1, Journal: journal}); out.PersonalData != nil {
		t.Errorf("nothing was kept: %+v", out.PersonalData)
	}
	out := run(t, fuzz.Options{ModuleDir: mod, Cases: 1, Journal: journal, Keep: fuzz.KeepMismatches})
	if out.Kept != 2 || out.PersonalData == nil || out.PersonalData.Cases != 1 {
		t.Fatalf("%+v\n%s", out.PersonalData, out.Text())
	}
	kept := strings.Split(string(readCasesFile(t, mod)), "\n")
	if line := out.PersonalData.Places[0].Line; !strings.Contains(kept[line-1], "erika@corp-mail.com") {
		t.Errorf("line %d is not the one that holds it: %s", line, kept[line-1])
	}
	w := out.PersonalData.Warning
	if !strings.Contains(out.Text(), w) || !strings.Contains(w, "1 case kept from the journal holds") || strings.Contains(w, "erika") {
		t.Errorf("%q", w)
	}
}

func TestJournalRefusesWhatItCannotMix(t *testing.T) {
	_, mod := bridged(t)
	journal := filepath.Join(t.TempDir(), "j.jsonl")
	os.WriteFile(journal, []byte(`{"fn":"nope","args":[]}`+"\n"), 0o644)
	seed := uint64(1)
	for _, c := range []struct {
		opts fuzz.Options
		want string
	}{
		{fuzz.Options{Cases: 1, Journal: journal, Seed: &seed}, "not with `--generator`"},
		{fuzz.Options{Cases: 1, Journal: journal, Keep: fuzz.KeepAll}, "keeps only the calls the port gets wrong"},
		{fuzz.Options{Cases: 1, Journal: journal}, j(journal) + ":1"},
		{fuzz.Options{Cases: 1, Journal: journal + ".missing"}, "reading the journal"},
	} {
		c.opts.ModuleDir = mod
		if _, err := fuzz.Run(t.Context(), c.opts); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v, want %q", c.opts, err, c.want)
		}
	}
}

func j(path string) string { return path }
