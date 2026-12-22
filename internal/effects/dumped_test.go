package effects

import (
	"reflect"
	"strings"
	"testing"
)

func TestDumpedFilesAreKeptReplacedAndCleared(t *testing.T) {
	dump := "sqlite3 app.db .dump"
	saved := &Config{DBDump: &dump, Dumped: []string{"app.db"}}
	if got := Merge(saved, nil); got == nil || !reflect.DeepEqual(got.Dumped, saved.Dumped) {
		t.Errorf("no flag dropped the setting: %+v", got)
	}
	if got := Merge(saved, &Config{HTTP: true, NamedKinds: true}); !reflect.DeepEqual(got.Dumped, saved.Dumped) {
		t.Errorf("another flag dropped the setting: %+v", got)
	}
	if got := Merge(saved, WithDumped(nil, []string{"data/b.db"})); !reflect.DeepEqual(got.Dumped, []string{"data/b.db"}) || got.NamedDumped {
		t.Errorf("--dumped did not replace the saved list: %+v", got)
	}
	if got := Merge(saved, WithDumped(nil, nil)); got == nil || got.Dumped != nil || got.DBDump == nil {
		t.Errorf("--no-dumped: %+v", got)
	}
	// Nothing saved and nothing asked for is no configuration at all.
	if got := Merge(nil, WithDumped(nil, nil)); got != nil {
		t.Errorf("--no-dumped alone left %+v", got)
	}
	if got := Merge(nil, WithDumped(nil, []string{"a.db"})); got == nil || len(got.Dumped) != 1 {
		t.Errorf("--dumped without --db-dump has to reach the check that refuses it: %+v", got)
	}
}

func TestADumpThatPrintsTooMuchFailsInsteadOfBeingCutShort(t *testing.T) {
	before := maxShellOutput
	defer func() { maxShellOutput = before }()
	maxShellOutput = 8
	for command, failed := range map[string]bool{"printf 1234567": false, "printf 123456789": true, "printf partial; exit 3": true} {
		s, err := Start(&Config{DBDump: &command})
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		text := s.Take(dir, dir)
		s.Close()
		if !HasDump(text) {
			t.Errorf("%s: no dump in %q", command, text)
		}
		if got := DumpFailure(text); (got != "") != failed {
			t.Errorf("%s: failure %q in %q, want one: %v", command, got, text, failed)
		}
		if failed && strings.Contains(string(text), "12345") {
			t.Errorf("%s: half a dump was kept: %q", command, text)
		}
	}
	if HasDump([]byte("http GET /db\nemail\n")) {
		t.Error("effects without a dump read as one with it")
	}
}
