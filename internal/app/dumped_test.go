package app_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/effects"
)

// rust-anything's tests/app_dumped.rs: a SQLite file compared by what `--db-dump` prints.

const notesCLI = `import os, sqlite3, sys
db = sqlite3.connect("data/notes.db")
db.execute("create table if not exists notes (id integer primary key, body text)")
command, rest = sys.argv[1], sys.argv[2:]
if command == "note":
    db.execute("insert into notes (body) values (?)", (rest[0],))
    db.commit()
    print("saved")
elif command == "upgrade":
    db.execute("pragma user_version = 7")
    db.commit()
    print("upgraded")
elif command == "list":
    for row in db.execute("select id, body from notes order by id"):
        print(*row)
db.close()
`

// otherHeader changes the bytes of the file and none of its rows, as another SQLite does.
const otherHeader = `
if command == "note":
    with open("data/notes.db", "r+b") as f:
        f.seek(96)
        version = int.from_bytes(f.read(4), "big")
        f.seek(96)
        f.write((version + 1).to_bytes(4, "big"))
`

const notesDump = `import sqlite3
for line in sqlite3.connect("data/notes.db").iterdump():
    print(line)
`

const notesInputs = `{"name": "list", "args": ["list"]}
{"name": "note-tea", "args": ["note", "tea"]}
{"name": "note-bread", "args": ["note", "bread"]}
`

const notesDB = "data/notes.db"

func notesRepo(t *testing.T) string {
	t.Helper()
	need(t, "python3")
	replace := func(old, new string) string {
		out := strings.ReplaceAll(notesCLI, old, new)
		if out == notesCLI {
			t.Fatalf("%q is not in the CLI", old)
		}
		return out
	}
	wal := strings.ReplaceAll(replace("command, rest", "if sys.argv[1] == 'note':\n    db.execute('pragma journal_mode=wal')\ncommand, rest"),
		"db.close()\n", "sys.stdout.flush()\nos._exit(0)\n")
	repo := oneOff(t, map[string]string{
		"notes.py":     notesCLI,
		"header.py":    notesCLI + otherHeader,
		"wrong.py":     replace("(rest[0],)", "(rest[0].upper(),)"),
		"none.py":      replace("    db.execute(\"insert into notes (body) values (?)\", (rest[0],))\n", ""),
		"elsewhere.py": replace(`data/notes.db")`, `data/notes.db" if sys.argv[1] == "list" else ":memory:")`),
		"wal.py":       wal,
		"dump.py":      notesDump,
		"count.py":     "import sqlite3\nprint(sqlite3.connect(\"data/notes.db\").execute(\"select count(*) from sqlite_master\").fetchone()[0])\n",
		"seed.py": "import os, sqlite3\nos.makedirs(\"data\", exist_ok=True)\ndb = sqlite3.connect(\"data/notes.db\")\n" +
			"db.execute(\"create table notes (id integer primary key, body text)\")\ndb.execute(\"insert into notes (body) values ('milk')\")\ndb.commit()\n",
		"inputs.jsonl": notesInputs,
	})
	seed := exec.Command("python3", "seed.py")
	seed.Dir = repo
	if out, err := seed.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return repo
}

// notesOptions records the notes CLI with a `--db-dump` command ("" for none) and `--dumped`
// paths (nil for the flag not given, empty for `--no-dumped`).
func notesOptions(t *testing.T, repo, dump string, dumped []string) app.RecordOptions {
	t.Helper()
	fx, err := effects.FromArgs(nil, nil, nil, repo, "", dump)
	if err != nil {
		t.Fatal(err)
	}
	if dumped != nil {
		fx = effects.WithDumped(fx, dumped)
	}
	return app.RecordOptions{Repo: repo, Run: []string{"python3", "notes.py"}, Inputs: filepath.Join(repo, "inputs.jsonl"), Fresh: []string{"data"}, Effects: fx}
}

// failingFields are the failing cases with the fields that differ, `case: field, field`.
func failingFields(out *app.ReplayOutcome) []string {
	got := []string{}
	for _, f := range out.Failures {
		var fields []string
		for _, p := range f.Problems {
			fields = append(fields, p.Field)
		}
		got = append(got, f.Case+": "+strings.Join(fields, ", "))
	}
	return got
}

func bothNotes(field string) []string {
	return []string{"note-bread: " + field, "note-tea: " + field}
}

func wantFields(t *testing.T, repo, build string, want []string) {
	t.Helper()
	if got := failingFields(replay(t, repo, "python3 "+build)); !slices.Equal(got, want) {
		t.Errorf("%s: %q differ, want %q", build, got, want)
	}
}

func TestTheSameRowsUnderAnotherSQLiteHeaderPassOnlyWhenTheFileIsDumped(t *testing.T) {
	repo := notesRepo(t)
	record(t, notesOptions(t, repo, "python3 dump.py", nil))
	wantFields(t, repo, "header.py", bothNotes("file "+notesDB))

	out := record(t, notesOptions(t, repo, "python3 dump.py", []string{notesDB}))
	if want := []app.DumpedFile{{Path: notesDB, Written: 2}}; !reflect.DeepEqual(out.Dumped, want) {
		t.Errorf("dumped: %+v, want %+v", out.Dumped, want)
	}
	if len(out.Unstable) > 0 {
		t.Errorf("unstable: %v", out.Unstable)
	}
	for _, build := range []string{"notes.py", "header.py", "wal.py"} {
		same := replay(t, repo, "python3 "+build)
		if len(same.Failures) > 0 || same.Passed != 3 || !slices.Equal(same.Dumped, []string{notesDB}) {
			t.Errorf("%s: %+v", build, same)
		}
	}
	line := "Not compared byte for byte: data/notes.db (--dumped). --db-dump compares the content."
	if report := read(t, repo, app.ReportFile); !strings.Contains(report, line) {
		t.Errorf("the report does not say what was not compared:\n%s", report)
	}
}

func TestAWrongRowAndAMissingRowFailOnTheDump(t *testing.T) {
	repo := notesRepo(t)
	record(t, notesOptions(t, repo, "python3 dump.py", []string{notesDB}))
	wantFields(t, repo, "wrong.py", bothNotes("effects"))
	for _, build := range []string{"none.py", "elsewhere.py"} {
		got := failingFields(replay(t, repo, "python3 "+build))
		if len(got) != 2 || !strings.Contains(got[0], "effects") || !strings.Contains(got[1], "effects") {
			t.Errorf("%s: %q", build, got)
		}
	}
}

func refusedRecording(t *testing.T, repo string, opts app.RecordOptions, why string) {
	t.Helper()
	if _, err := app.Record(opts); err == nil || !strings.Contains(err.Error(), why) {
		t.Fatalf("not refused with %q: %v", why, err)
	}
	if _, err := os.Stat(app.Dir(repo)); err == nil {
		t.Errorf("a refused recording left %s", app.Dir(repo))
	}
}

func TestADumpThatDoesNotShowTheRowsOfTheFileIsRefused(t *testing.T) {
	repo := notesRepo(t)
	for _, dump := range []string{"echo ok", "ls data", "python3 count.py"} {
		refusedRecording(t, repo, notesOptions(t, repo, dump, []string{notesDB}), "does not show what changed in data/notes.db")
	}
}

func TestAWriteTheDumpDoesNotShowIsNamed(t *testing.T) {
	repo := notesRepo(t)
	os.WriteFile(filepath.Join(repo, "inputs.jsonl"), []byte(notesInputs+`{"name": "upgrade", "args": ["upgrade"]}`+"\n"), 0o644)
	out := record(t, notesOptions(t, repo, "python3 dump.py", []string{notesDB}))
	if want := []app.DumpedFile{{Path: notesDB, Written: 3, DumpUnchanged: []string{"upgrade"}}}; !reflect.DeepEqual(out.Dumped, want) {
		t.Errorf("dumped: %+v, want %+v", out.Dumped, want)
	}
	if said := strings.Join(out.Dumped[0].Lines(), "\n"); !strings.Contains(said, "in upgrade: what those cases wrote there is not compared") {
		t.Errorf("the case is not named: %s", said)
	}
}

func TestADumpedPathThatCannotBeJudgedIsRefused(t *testing.T) {
	repo := notesRepo(t)
	refusedRecording(t, repo, notesOptions(t, repo, "", []string{notesDB}), "--db-dump")
	server := notesOptions(t, repo, "python3 dump.py", []string{notesDB})
	server.HTTP = new(bool)
	*server.HTTP = true
	refusedRecording(t, repo, server, "for a server")
	for _, path := range []string{"../notes.db", "/tmp/notes.db", "", ".", "data/../../x.db"} {
		if _, err := app.ParseDumped([]string{path}); err == nil || !strings.Contains(err.Error(), "relative path") {
			t.Errorf("--dumped %q is not refused: %v", path, err)
		}
	}
	if got, err := app.ParseDumped([]string{"./data/notes.db", "data//notes.db"}); err != nil || !slices.Equal(got, []string{notesDB}) {
		t.Errorf("one file, two spellings: %q, %v", got, err)
	}
	os.WriteFile(filepath.Join(repo, "notes.py"), []byte("import sys\nif sys.argv[1] == 'note':\n    open('data/notes.db', 'w').write(sys.argv[2])\n"), 0o644)
	refusedRecording(t, repo, notesOptions(t, repo, "cat data/notes.db", []string{notesDB}), "is not a SQLite file")
}

func TestTheDumpedSettingIsKeptUntilItIsCleared(t *testing.T) {
	repo := notesRepo(t)
	record(t, notesOptions(t, repo, "python3 dump.py", []string{notesDB}))
	again := record(t, notesOptions(t, repo, "", nil))
	if len(again.Dumped) != 1 || again.Dumped[0].Path != notesDB {
		t.Fatalf("recording again dropped the setting: %+v", again.Dumped)
	}
	wantFields(t, repo, "header.py", []string{})

	// The command that judges the file is as much of a decision as the setting itself.
	if got := app.DumpGuards(repo, "echo ok"); !slices.Equal(got, []string{notesDB}) {
		t.Errorf("another --db-dump: %q", got)
	}
	if got := app.DumpGuards(repo, "python3 dump.py"); got != nil {
		t.Errorf("the saved --db-dump: %q", got)
	}

	// A configuration edited by hand to drop the dump would compare nothing.
	config, err := app.LoadConfig(repo)
	if err != nil {
		t.Fatal(err)
	}
	dump := config.Effects.DBDump
	config.Effects.DBDump = nil
	if err := config.Save(repo); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Replay(app.ReplayOptions{Repo: repo}); err == nil || !strings.Contains(err.Error(), "--db-dump") {
		t.Errorf("replayed with nothing comparing %s: %v", notesDB, err)
	}
	config.Effects.DBDump = dump
	if err := config.Save(repo); err != nil {
		t.Fatal(err)
	}

	if cleared := record(t, notesOptions(t, repo, "", []string{})); cleared.Dumped != nil {
		t.Errorf("--no-dumped kept %+v", cleared.Dumped)
	}
	if got := app.DumpGuards(repo, "echo ok"); got != nil {
		t.Errorf("nothing is dumped any more: %q", got)
	}
	wantFields(t, repo, "header.py", bothNotes("file "+notesDB))
}

func TestADumpThatOnlyWorksAfterTheWriteHasToShowTheRows(t *testing.T) {
	repo := notesRepo(t)
	os.Remove(filepath.Join(repo, notesDB))
	rows := "import sqlite3\nrows = sqlite3.connect('data/notes.db').execute('select * from notes').fetchall()\n"
	for name, text := range map[string]string{"data/readme.txt": "notes\n", "ready.py": rows + "print('ready')\n", "rows.py": rows + "print(rows)\n"} {
		os.WriteFile(filepath.Join(repo, name), []byte(text), 0o644)
	}
	refusedRecording(t, repo, notesOptions(t, repo, "python3 ready.py", []string{notesDB}), "does not show what changed in data/notes.db")
	record(t, notesOptions(t, repo, "python3 rows.py", []string{notesDB}))
	wantFields(t, repo, "wrong.py", bothNotes("effects"))
}

func TestADumpThatOnlyShowsTheTimeIsRefused(t *testing.T) {
	repo := notesRepo(t)
	os.WriteFile(filepath.Join(repo, "when.py"), []byte("import datetime\nprint(datetime.datetime.now().isoformat())\n"), 0o644)
	for _, normalize := range [][]string{{"timestamps"}, nil} {
		opts := notesOptions(t, repo, "python3 when.py", []string{notesDB})
		opts.Normalize = normalize
		refusedRecording(t, repo, opts, "does not show what changed in data/notes.db")
	}
}

func TestACaseWithoutARecordedDumpIsStillComparedByteForByte(t *testing.T) {
	repo := notesRepo(t)
	record(t, notesOptions(t, repo, "", nil))
	config, err := app.LoadConfig(repo)
	if err != nil {
		t.Fatal(err)
	}
	dump := "python3 dump.py"
	config.Effects = &effects.Config{DBDump: &dump, Dumped: []string{notesDB}}
	if err := config.Save(repo); err != nil {
		t.Fatal(err)
	}
	wantFields(t, repo, "header.py", bothNotes("file "+notesDB))
}
