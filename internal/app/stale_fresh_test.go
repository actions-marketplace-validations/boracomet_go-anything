package app_test

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/boracomet/go-anything/internal/app"
)

// The rest of rust-anything's tests/app_stale.rs and tests/app_fresh.rs, the CLI side: what a
// recording again removes, keeps, and leaves of the `--fresh` snapshot.

const readsX = "import os\nprint(open('x.txt').read() if os.path.exists('x.txt') else 'none')\n"

func staleOptions(repo string) app.RecordOptions {
	return app.RecordOptions{Repo: repo, Run: []string{"python3", "cli.py"}, Inputs: filepath.Join(repo, "in.jsonl")}
}

func caseFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func noFilesOf(t *testing.T, dir, name string) {
	t.Helper()
	for _, f := range caseFiles(t, dir) {
		if strings.HasPrefix(f, name+".") {
			t.Errorf("%s's file %s is left", name, f)
		}
	}
}

func TestAKeptCaseBasedOnTheCaseFolderDoesNotKeepARemovedCase(t *testing.T) {
	need(t, "python3")
	repo := oneOff(t, map[string]string{
		"cli.py":   "import sys\nprint(sys.argv[1:])\n",
		"in.jsonl": "{\"name\":\"one\",\"args\":[\"a\"]}\n{\"name\":\"two\",\"args\":[\"b\"]}\n",
	})
	record(t, staleOptions(repo))
	dir := app.Dir(repo)
	one := readFile(t, dir, "one.toml")
	mine := strings.Replace(one, "fs.sandbox = true", "fs.sandbox = true\nfs.base = \".\"", 1)
	if mine == one {
		t.Fatalf("no fs.sandbox in\n%s", one)
	}
	os.WriteFile(filepath.Join(dir, "mine.toml"), []byte(mine), 0o644)
	os.WriteFile(filepath.Join(repo, "in.jsonl"), []byte("{\"name\":\"one\",\"args\":[\"a\"]}\n"), 0o644)
	second := record(t, staleOptions(repo))
	if !slices.Equal(second.Stale, []string{"two"}) {
		t.Fatalf("%+v", second)
	}
	noFilesOf(t, dir, "two")
}

// keptCaseReadsInsideTwoIn: `two` is recorded with `sub/x.txt`, a hand-written `mine` reads
// `sub` through `base`, and `two` is dropped: its `.in/` must stay for `mine`.
func keptCaseReadsInsideTwoIn(t *testing.T, base string) {
	need(t, "python3")
	repo := oneOff(t, map[string]string{
		"cli.py":   readsX,
		"in.jsonl": "{\"name\":\"one\",\"args\":[]}\n{\"name\":\"two\",\"args\":[],\"files\":{\"sub/x.txt\":\"from two\"}}\n",
	})
	record(t, staleOptions(repo))
	dir := app.Dir(repo)
	two := readFile(t, dir, "two.toml")
	if !strings.Contains(two, `"two.in"`) {
		t.Fatal(two)
	}
	os.WriteFile(filepath.Join(dir, "mine.toml"), []byte(strings.Replace(two, `"two.in"`, strconv.Quote(base), 1)), 0o644)
	os.WriteFile(filepath.Join(dir, "mine.stdout"), []byte("from two\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "mine.stderr"), []byte(readFile(t, dir, "two.stderr")), 0o644)
	os.WriteFile(filepath.Join(repo, "in.jsonl"), []byte("{\"name\":\"one\",\"args\":[]}\n"), 0o644)
	second := record(t, staleOptions(repo))
	if !slices.Equal(second.Stale, []string{"two"}) {
		t.Fatalf("%+v", second)
	}
	if _, err := os.Stat(filepath.Join(dir, "two.in", "sub", "x.txt")); err != nil {
		t.Errorf("two.in/sub/x.txt was removed")
	}
	if again := replay(t, repo, ""); again.Passed != 2 || again.Total != 2 {
		t.Errorf("%+v", again.Failures)
	}
}

func TestAFolderInsideARemovedCasesFilesThatAKeptCaseReadsStays(t *testing.T) {
	keptCaseReadsInsideTwoIn(t, "two.in/sub")
}

func TestABaseSpelledThroughTheParentFolderIsResolved(t *testing.T) {
	keptCaseReadsInsideTwoIn(t, "../app-cases/two.in/sub")
}

func TestAKeptBaseThatPassesThroughARemovedCasesFolderStillReplays(t *testing.T) {
	need(t, "python3")
	repo := oneOff(t, map[string]string{
		"cli.py":   readsX,
		"in.jsonl": "{\"name\":\"one\",\"args\":[]}\n{\"name\":\"two\",\"args\":[],\"files\":{\"x.txt\":\"from two\"}}\n",
	})
	record(t, staleOptions(repo))
	dir := app.Dir(repo)
	two := readFile(t, dir, "two.toml")
	if !strings.Contains(two, `"two.in"`) {
		t.Fatal(two)
	}
	// Written by hand: files of its own, reached through `two.in` (on Unix, `two.in/..` only
	// resolves while `two.in` exists).
	os.MkdirAll(filepath.Join(dir, "shared"), 0o755)
	os.WriteFile(filepath.Join(dir, "shared", "x.txt"), []byte("from shared"), 0o644)
	os.WriteFile(filepath.Join(dir, "mine.toml"), []byte(strings.Replace(two, `"two.in"`, `"two.in/../shared"`, 1)), 0o644)
	os.WriteFile(filepath.Join(dir, "mine.stdout"), []byte("from shared\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "mine.stderr"), []byte(readFile(t, dir, "two.stderr")), 0o644)
	os.WriteFile(filepath.Join(repo, "in.jsonl"), []byte("{\"name\":\"one\",\"args\":[]}\n"), 0o644)
	second := record(t, staleOptions(repo))
	if !slices.Equal(second.Stale, []string{"two"}) {
		t.Fatalf("%+v", second)
	}
	// rust-anything keeps two.in, because on Unix `two.in/..` only resolves while it exists. Go
	// reads `fs.base` the way filepath.Join cleans it, lexically, in record and replay alike, so
	// `two.in/../shared` is `shared` whether two.in is there or not: what has to hold is that mine
	// still replays.
	if again := replay(t, repo, ""); again.Passed != 2 || again.Total != 2 {
		t.Errorf("%+v", again.Failures)
	}
}

func freshOptions(repo string, fresh []string) app.RecordOptions {
	return app.RecordOptions{Repo: repo, Run: []string{"sh", "tool.sh"}, Inputs: filepath.Join(repo, "inputs.jsonl"), Name: "tool", Fresh: fresh}
}

func TestACaseThatReadsTheFolderKeepsTheSnapshotWhenTheListIsCleared(t *testing.T) {
	need(t, "sh")
	repo := fixture(t, "sh")
	record(t, freshOptions(repo, []string{"fixtures/project/"}))
	dir := app.Dir(repo)
	// A case of its own, read through the case folder, that no recording wrote.
	os.WriteFile(filepath.Join(dir, "by-hand.toml"), []byte("fs.base = \".\"\nstdout = \"...\"\n"), 0o644)
	record(t, freshOptions(repo, []string{}))
	if st, err := os.Stat(filepath.Join(dir, "files")); err != nil || !st.IsDir() {
		t.Error("the snapshot is gone although by-hand.toml reads it through `fs.base = \".\"`")
	}
}

func TestConcurrentFreshRecordsOfOneRepoSucceedAndLeaveNoPendingFolder(t *testing.T) {
	need(t, "sh")
	repo := fixture(t, "sh")
	var wg sync.WaitGroup
	errs := make([]error, 2)
	outs := make([]*app.RecordOutcome, 2)
	for i, path := range []string{repo, filepath.Join(repo, "fixtures", "..")} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			outs[i], errs[i] = app.Record(freshOptions(path, []string{"fixtures/project/"}))
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("record %d: %v", i, err)
		}
		if outs[i].Cases != 2 {
			t.Fatalf("%+v", outs[i])
		}
	}
	dir := app.Dir(repo)
	if _, err := os.Stat(filepath.Join(dir, "files.pending")); err == nil {
		t.Error("files.pending is left")
	}
	if read(t, repo, "files/config.txt") != "name = demo\n" {
		t.Error("the snapshot")
	}
	if good := replay(t, repo, "sh tool.sh"); good.Passed != 2 || good.Total != 2 {
		t.Errorf("%s", report(t, good))
	}
}
