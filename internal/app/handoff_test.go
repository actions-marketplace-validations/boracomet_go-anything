package app_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/effects"
)

// rust-anything's tests/app_handoff.rs: a store kept in one JSON file, and ports of it that
// `app replay` passes and that cannot read, or be read by, the original. The reference prints a
// weekday where this prints the year: on the weekday of the first file nothing would show.

const storeCLI = `import json, os, sys, time
from datetime import datetime
PATH = "data/store.json"
def load():
    with open(PATH) as f:
        return json.load(f)
def save(store):
    with open(PATH, "w") as f:
        json.dump(store, f)
def quantity(value):
    return int(value)
def stamp():
    return datetime.fromtimestamp(time.time()).strftime("%Y-%m-%dT%H:%M:%S.%f")
def day(text):
    return datetime.strptime(text, "%Y-%m-%dT%H:%M:%S.%f").strftime("in %Y")
command, rest = sys.argv[1], sys.argv[2:]
store = load()
if command == "sell":
    store["stock"][rest[0]] = store["stock"].get(rest[0], 0) - int(rest[1])
    store["at"] = stamp()
    save(store)
    print("sold")
elif command == "list":
    for name, value in sorted(store["stock"].items()):
        print(name, quantity(value))
elif command == "names":
    print(" ".join(sorted(store["stock"])))
elif command == "last":
    print(store["at"], day(store["at"]))
elif command == "clock":
    print(store["at"], int(time.time()))
elif command == "version":
    print("1.0")
elif command == "send":
    import urllib.request
    body = str(quantity(store["stock"]["tea"])).encode()
    urllib.request.urlopen(os.environ["GO_ANYTHING_HTTP_SINK"] + "/stock", body).read()
    print("sent" if store["at"] > "2020-12-01T08:00:00.000000" else "no change")
elif command == "fail":
    save({})
    sys.exit(3)
`

const storeInputs = `{"name": "list", "args": ["list"]}
{"name": "names", "args": ["names"]}
{"name": "last", "args": ["last"]}
{"name": "sell-one", "args": ["sell", "tea", "1"]}
{"name": "sell-two", "args": ["sell", "tea", "2"]}
{"name": "sell-all", "args": ["sell", "tea", "500"]}
{"name": "fail", "args": ["fail"]}
`

// storeRepo records the store over inputs, with `--effects http` when sinks is set.
func storeRepo(t *testing.T, inputs string, sinks bool) string {
	t.Helper()
	need(t, "python3")
	replace := func(text, old, new string) string {
		out := strings.Replace(text, old, new, 1)
		if out == text {
			t.Fatalf("%q is not in the store", old)
		}
		return out
	}
	format := replace(storeCLI, "%S.%f\")\n", "%SZ\")\n")
	repo := oneOff(t, map[string]string{
		"store.py": storeCLI,
		"unsigned.py": replace(storeCLI, "return int(value)",
			"if int(value) < 0:\n        sys.exit('invalid digit found in string')\n    return int(value)"),
		"doubles.py": replace(storeCLI, "return int(value)", "return int(value) * 2"),
		"slow.py":    replace(storeCLI, "command, rest =", "time.sleep(1.1)\ncommand, rest ="),
		"format.py":  format,
		// Writes the original's files with another time, and only the first time it is asked.
		"once.py": replace(format, "    save(store)\n", `    save(store)
    seen = os.path.join(os.path.dirname(os.path.abspath(__file__)), "seen-" + rest[1])
    if rest[1] == "1" and os.path.exists(seen):
        sys.exit(4)
    open(seen, "w").close()
`),
		"refuses.py":      replace(storeCLI, "    print(\"sold\")", "    sys.exit(4)"),
		"data/store.json": `{"stock": {"tea": 100}, "at": "2020-12-01T08:00:00.000000"}`,
		"inputs.jsonl":    inputs,
	})
	opts := app.RecordOptions{Repo: repo, Run: []string{"python3", "store.py"}, Inputs: filepath.Join(repo, "inputs.jsonl"),
		Normalize: []string{"timestamps"}, Fresh: []string{"data"}}
	if sinks {
		fx, err := effects.FromArgs([]string{"http"}, nil, nil, repo, "", "")
		if err != nil {
			t.Fatal(err)
		}
		opts.Effects = fx
	}
	record(t, opts)
	return repo
}

func handoff(t *testing.T, repo, build string) *app.HandoffOutcome {
	t.Helper()
	if build != "" {
		build = "python3 " + build
	}
	out, err := app.Handoff(app.HandoffOptions{Repo: repo, Build: build})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// between are a direction's differences, `writer -> reader`.
func between(diffs []app.HandoffDifference) []string {
	got := []string{}
	for _, d := range diffs {
		got = append(got, d.Writer+" -> "+d.Reader)
	}
	slices.Sort(got)
	return got
}

func TestTheOriginalHandedToItselfHasNoDifference(t *testing.T) {
	repo := storeRepo(t, storeInputs, false)
	for _, build := range []string{"", "store.py"} {
		out := handoff(t, repo, build)
		if !out.Passed() || out.States != 3 || out.Pairs < 3 || out.Pairs != out.RollbackPairs || out.Unstable != 0 {
			t.Errorf("%q: %+v", build, out)
		}
		if !slices.Equal(out.WritersFailed, []string{"fail"}) {
			t.Errorf("the write the original fails on: %q", out.WritersFailed)
		}
	}
	// The other tests here run in parallel, which is after this one.
	if left, _ := filepath.Glob(filepath.Join(os.TempDir(), "go-anything-app-handoff-*")); len(left) > 0 {
		t.Errorf("folders left behind: %q", left)
	}
}

func TestAReaderThatIgnoresTheSignIsCaughtWhereReplayPasses(t *testing.T) {
	t.Parallel()
	repo := storeRepo(t, storeInputs, false)
	if r := replay(t, repo, "python3 unsigned.py"); len(r.Failures) > 0 {
		t.Fatalf("replay should pass, that is the point: %+v", r.Failures)
	}
	out := handoff(t, repo, "unsigned.py")
	if got := between(out.BuildReadsOriginal); out.Passed() || !slices.Equal(got, []string{"sell-all -> list"}) {
		t.Errorf("the build reads the original's: %q", got)
	}
	if len(out.OriginalReadsBuild) > 0 {
		t.Errorf("the original reads the build's: %q", between(out.OriginalReadsBuild))
	}
	want := "- sell-all writes, list reads: expected exit code 0, got exit code 1"
	if said := strings.Join(out.Lines(), "\n"); !strings.Contains(said, want) {
		t.Errorf("no %q in\n%s", want, said)
	}
}

func TestAnotherTimeFormatIsCaughtWhenTheOriginalReadsItBack(t *testing.T) {
	t.Parallel()
	repo := storeRepo(t, storeInputs, false)
	if r := replay(t, repo, "python3 format.py"); len(r.Failures) > 0 {
		t.Fatalf("replay should pass, the normalizer hides it: %+v", r.Failures)
	}
	out := handoff(t, repo, "format.py")
	want := []string{"sell-all -> last", "sell-one -> last", "sell-two -> last"}
	if got := between(out.OriginalReadsBuild); out.Passed() || !slices.Equal(got, want) {
		t.Errorf("the original reads the build's: %q, want %q", got, want)
	}
}

func TestABuildThatDoesNotWriteDoesNotPass(t *testing.T) {
	t.Parallel()
	out := handoff(t, storeRepo(t, storeInputs, false), "refuses.py")
	if want := []string{"sell-one", "sell-two", "sell-all"}; out.Passed() || !slices.Equal(out.BuildFailedToWrite, want) {
		t.Errorf("%q, want %q", out.BuildFailedToWrite, want)
	}
}

func TestABuildThatCannotWriteASecondTimeDoesNotPass(t *testing.T) {
	t.Parallel()
	repo := storeRepo(t, `{"name": "last", "args": ["last"]}
{"name": "sell-one", "args": ["sell", "tea", "1"]}
`, false)
	out := handoff(t, repo, "once.py")
	if out.Passed() || !slices.Equal(out.BuildFailedToWrite, []string{"sell-one"}) {
		t.Errorf("%+v", out)
	}
}

func refusedHandoff(t *testing.T, repo, why string) {
	t.Helper()
	if out, err := app.Handoff(app.HandoffOptions{Repo: repo}); err == nil || !strings.Contains(err.Error(), why) {
		t.Errorf("not refused with %q: %v, %+v", why, err, out)
	}
}

func TestARecordingThatHandsNothingOverIsRefused(t *testing.T) {
	t.Parallel()
	names, sell := "{\"name\": \"names\", \"args\": [\"names\"]}\n", "{\"name\": \"sell\", \"args\": [\"sell\", \"tea\", \"1\"]}\n"
	refusedHandoff(t, storeRepo(t, names, false), "no recorded case writes")
	repo := storeRepo(t, names+sell, false)
	refusedHandoff(t, repo, "nothing was handed over")
	refusedHandoff(t, t.TempDir(), "no recording in")

	// A reset before each case would take away what the other one wrote.
	config, err := app.LoadConfig(repo)
	if err != nil {
		t.Fatal(err)
	}
	reset := "true"
	config.Effects = &effects.Config{HTTP: true, DBReset: &reset}
	if err := config.Save(repo); err != nil {
		t.Fatal(err)
	}
	refusedHandoff(t, repo, "--db-reset")
	config.Effects, config.HTTP = nil, []byte(`{}`)
	if err := config.Save(repo); err != nil {
		t.Fatal(err)
	}
	refusedHandoff(t, repo, "is for a CLI")
}

func TestACommandThatOnlyPrintsAnotherVersionNowIsNotAReader(t *testing.T) {
	t.Parallel()
	repo := storeRepo(t, `{"name": "version", "args": ["version"]}
{"name": "sell", "args": ["sell", "tea", "1"]}
`, false)
	newer := strings.Replace(storeCLI, `print("1.0")`, `print("1.1")`, 1)
	if err := os.WriteFile(filepath.Join(repo, "store.py"), []byte(newer), 0o644); err != nil {
		t.Fatal(err)
	}
	refusedHandoff(t, repo, "nothing was handed over")
}

func TestAReaderThatAlsoPrintsTheClockIsComparedWithoutIt(t *testing.T) {
	t.Parallel()
	repo := storeRepo(t, storeInputs+`{"name": "clock", "args": ["clock"]}`+"\n", false)
	if out := handoff(t, repo, "slow.py"); !out.Passed() || out.Unstable != 0 {
		t.Errorf("%s", strings.Join(out.Lines(), "\n"))
	}
}

func TestAValueTheReaderOnlySendsIsCompared(t *testing.T) {
	t.Parallel()
	repo := storeRepo(t, storeInputs+`{"name": "send", "args": ["send"]}`+"\n", true)
	out := handoff(t, repo, "doubles.py")
	sent := 0
	for _, d := range out.BuildReadsOriginal {
		if d.Reader == "send" {
			sent++
			if d.Problems[0].Field != "effects" {
				t.Errorf("%s: %+v", d.Writer, d.Problems)
			}
		}
	}
	if sent != 3 {
		t.Errorf("%d of 3 sent values differ: %q", sent, between(out.BuildReadsOriginal))
	}
}
