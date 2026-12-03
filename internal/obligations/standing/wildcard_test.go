package standing

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/obligations/evidence"
)

func wcRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func wcPut(t *testing.T, root, rel, text string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func wcScan(t *testing.T, root string) []Found {
	t.Helper()
	sources, err := evidence.ReadSources(root)
	if err != nil {
		t.Fatal(err)
	}
	return scanWildcards(root, sources)
}

func fieldsOf(found []Found) []string {
	out := []string{}
	for _, f := range found {
		out = append(out, f.Field)
	}
	return out
}

func wcLink(t *testing.T, target, link string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links")
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

const plainCase = "args = [\"run\"]\n"

func TestAWildcardInEachComparedFileIsFoundAndNowhereElse(t *testing.T) {
	root := wcRoot(t)
	wcPut(t, root, "go/app-cases/a.toml", plainCase)
	wcPut(t, root, "go/app-cases/a.stdout", "x\n...\ny\n")
	wcPut(t, root, "go/app-cases/a.stderr", "plain\n")
	wcPut(t, root, "go/app-cases/a.effects", "...\n")
	wcPut(t, root, "go/app-cases/a.out/sub/f.txt", "a\n...\n")
	wcPut(t, root, "go/app-cases/a.out/ok.txt", "no wildcard here ...\n")
	wcPut(t, root, "go/app-cases/a.in/in.txt", "...\n")
	wcPut(t, root, "go/app-cases/a.stdin", "...\n")
	found := wcScan(t, root)
	if got := fieldsOf(found); !slices.Equal(got, []string{"effects", "out/sub/f.txt", "stdout"}) {
		t.Fatalf("%v: %+v", got, found)
	}
	for _, f := range found {
		if f.Case != "cli:a" || f.Unread != nil {
			t.Fatalf("%+v", f)
		}
	}
	if !strings.HasPrefix(found[2].ID, "wildcard:cli:a#stdout@") || len(found[2].ID) != len("wildcard:cli:a#stdout@")+16 {
		t.Fatal(found[2].ID)
	}
}

func TestAnInlineExpectedOutputCountsAndTheKeyWinsOverTheFile(t *testing.T) {
	root := wcRoot(t)
	wcPut(t, root, "go/app-cases/a.toml", "args = [\"run\"]\nstdout = \"a\\n...\\n\"\n")
	wcPut(t, root, "go/app-cases/a.stdout", "nothing special\n")
	found := wcScan(t, root)
	if len(found) != 1 || found[0].Field != "stdout" {
		t.Fatalf("%+v", found)
	}
	// The id follows the content `replay` compares: the text of the key.
	if want := foundWildcard("cli:a", "stdout", []byte("a\n...\n")).ID; found[0].ID != want {
		t.Fatal(found[0].ID, want)
	}
}

func TestARecordedCaseReadsTheWildcardOnlyWhereTheRecordingMadeIt(t *testing.T) {
	// In a case that `app record` wrote, `replay` reads `...` as a wildcard only in the fields of
	// its `wild` list; elsewhere it is the original's text, compared as written.
	root := wcRoot(t)
	for _, name := range []string{"hand", "rec"} {
		wcPut(t, root, "go/app-cases/"+name+".toml", plainCase)
		wcPut(t, root, "go/app-cases/"+name+".stdout", "x\n...\n")
		wcPut(t, root, "go/app-cases/"+name+".stderr", "...\n")
		wcPut(t, root, "go/app-cases/"+name+".out/a.txt", "...\n")
		wcPut(t, root, "go/app-cases/"+name+".out/sub/b.txt", "...\n")
	}
	nested := fileField(filepath.Join("sub", "b.txt"))
	meta, _ := json.Marshal(map[string]any{
		"schema": "go-anything-cases/1",
		"cases":  map[string]any{"rec": map[string]any{"digest": "0", "wild": []string{"stderr", nested}}},
	})
	metaFile := "go/app-cases/" + app.MetaFile
	wcPut(t, root, metaFile, string(meta))
	fields := func() []string {
		out := []string{}
		for _, f := range wcScan(t, root) {
			out = append(out, f.Case+"#"+f.Field)
		}
		sort.Strings(out)
		return out
	}
	everywhere := func(name string) []string {
		var out []string
		for _, f := range []string{"out/a.txt", "out/sub/b.txt", "stderr", "stdout"} {
			out = append(out, "cli:"+name+"#"+f)
		}
		return out
	}
	expected := append(everywhere("hand"), "cli:rec#out/sub/b.txt", "cli:rec#stderr")
	if got := fields(); !slices.Equal(got, expected) {
		t.Fatalf("%v\n%v", got, expected)
	}

	// An entry with an empty `wild` list: the case reads no wildcard.
	wcPut(t, root, metaFile, `{"cases":{"rec":{"digest":"0"},"hand":{"digest":"0","wild":[]}}}`)
	if got := fields(); len(got) != 0 {
		t.Fatal(got)
	}

	// An entries file that cannot be read removes nothing from the examination.
	wcPut(t, root, metaFile, "{ not json")
	if got, all := fields(), append(everywhere("hand"), everywhere("rec")...); !slices.Equal(got, all) {
		t.Fatalf("%v\n%v", got, all)
	}
}

func TestEntriesBehindALinkThatLeavesTheRepositoryExemptNothing(t *testing.T) {
	// `go-anything.cases.json` linked outside the repository is not opened: its entries remove no
	// field from the examination.
	root, outside := wcRoot(t), wcRoot(t)
	wcPut(t, root, "go/app-cases/a.toml", plainCase)
	wcPut(t, root, "go/app-cases/a.stdout", "...\n")
	wcPut(t, outside, "cases.json", `{"cases":{"a":{"digest":"0","wild":[]}}}`)
	wcLink(t, filepath.Join(outside, "cases.json"), filepath.Join(root, "go", "app-cases", app.MetaFile))
	found := wcScan(t, root)
	if !slices.ContainsFunc(found, func(f Found) bool { return f.Case == "cli:a" && f.Field == "stdout" && f.Unread == nil }) {
		t.Fatalf("%+v", found)
	}
}

func TestAWrittenFileWhoseNameIsNotUTF8BlocksInsteadOfBeingSkipped(t *testing.T) {
	// `replay` reads this file and would read the wildcard in it; its name cannot be written in a
	// text path, so the whole folder is an unopened item.
	root := wcRoot(t)
	wcPut(t, root, "go/app-cases/a.toml", plainCase)
	wcPut(t, root, "go/app-cases/a.out/ok.txt", "plain\n")
	// A file system that refuses this name (APFS) cannot hold the case.
	if err := os.WriteFile(filepath.Join(root, "go", "app-cases", "a.out", "\xff.txt"), []byte("...\n"), 0o644); err != nil {
		t.Skip("the file system refuses a name that is not UTF-8")
	}
	found := wcScan(t, root)
	if len(found) != 1 || found[0].ID != "wildcard:unread:go/app-cases/a.out" || found[0].Unread == nil {
		t.Fatalf("%+v", found)
	}
}

func TestBinaryUnorderedAndFloatFilesAreNotReadAsWildcards(t *testing.T) {
	root := wcRoot(t)
	wcPut(t, root, "go/app-cases/go-anything.json",
		`{"schema":"go-anything/app-cases@1","name":"app","run":["app"],"unordered":{"u":["stdout","file o.txt"]},"float_files":{"f.bin":"f64le"}}`)
	wcPut(t, root, "go/app-cases/b.toml", "args = [\"x\"]\nbinary = true\n")
	wcPut(t, root, "go/app-cases/b.stdout", "...\n")
	wcPut(t, root, "go/app-cases/b.stderr", "...\n")
	wcPut(t, root, "go/app-cases/u.toml", plainCase)
	wcPut(t, root, "go/app-cases/u.stdout", "...\n")
	wcPut(t, root, "go/app-cases/u.stderr", "...\n")
	wcPut(t, root, "go/app-cases/u.out/o.txt", "...\n")
	wcPut(t, root, "go/app-cases/u.out/f.bin", "...\n")
	sources, err := evidence.ReadSources(root)
	if err != nil {
		t.Fatal(err)
	}
	if sources.Config == nil {
		t.Fatal("the configuration must read")
	}
	found := scanWildcards(root, sources)
	// `b` is binary: its streams are bytes. `u` keeps its stderr; its stdout and `o.txt` are
	// unordered and `f.bin` is a float file.
	if len(found) != 1 || found[0].Case != "cli:u" || found[0].Field != "stderr" {
		t.Fatalf("%+v", found)
	}
}

func TestAFileThatIsNotUTF8IsComparedAsBytes(t *testing.T) {
	root := wcRoot(t)
	wcPut(t, root, "go/app-cases/a.toml", plainCase)
	wcPut(t, root, "go/app-cases/a.stdout", "\xff\xfe\n...\n")
	if found := wcScan(t, root); len(found) != 0 {
		t.Fatalf("%+v", found)
	}
}

const httpRequest = "[request]\nmethod = \"GET\"\npath = \"/a\"\n[response]\nstatus = 200\n"

func TestHTTPBodiesAndEffectsAreReadAndABinaryBodyIsNot(t *testing.T) {
	root := wcRoot(t)
	wcPut(t, root, "go/app-cases/http/a.toml", httpRequest)
	wcPut(t, root, "go/app-cases/http/a.body", "x\n...\n")
	wcPut(t, root, "go/app-cases/http/a.effects", "...\n")
	wcPut(t, root, "go/app-cases/http/b.toml", httpRequest+"binary = true\n")
	wcPut(t, root, "go/app-cases/http/b.body", "...\n")
	wcPut(t, root, "go/app-cases/http/b.effects", "plain\n")
	var got []string
	for _, f := range wcScan(t, root) {
		got = append(got, f.Case+" "+f.Field)
	}
	if !slices.Equal(got, []string{"http:a body", "http:a effects"}) {
		t.Fatal(got)
	}
}

func TestEffectsWrittenInTheCaseTOMLAreSweptAndTheKeyWinsOverTheFile(t *testing.T) {
	// `replay` reads `effects` in the case `.toml`, and does not open the neighbouring file when
	// the key exists.
	root := wcRoot(t)
	wcPut(t, root, "go/app-cases/c1.toml", "args = [\"build\"]\neffects = \"a\\n...\\nb\\n\"\n")
	found := wcScan(t, root)
	if len(found) != 1 || found[0].Field != "effects" || found[0].ID != foundWildcard("cli:c1", "effects", []byte("a\n...\nb\n")).ID {
		t.Fatalf("%+v", found)
	}
	// A key with a wildcard and a file without one: `replay` reads the key.
	wcPut(t, root, "go/app-cases/c1.effects", "plain\n")
	if found := wcScan(t, root); len(found) != 1 || found[0].Field != "effects" {
		t.Fatalf("%+v", found)
	}
	// A key without a wildcard and a file with one: `replay` does not read the file.
	wcPut(t, root, "go/app-cases/c1.toml", "args = [\"build\"]\neffects = \"plain\\n\"\n")
	wcPut(t, root, "go/app-cases/c1.effects", "a\n...\nb\n")
	if found := wcScan(t, root); len(found) != 0 {
		t.Fatalf("%+v", found)
	}
}

func TestEveryFieldReplayComparesWithTheWildcardIsSwept(t *testing.T) {
	for _, field := range cliTextFields {
		inline := wcRoot(t)
		wcPut(t, inline, "go/app-cases/a.toml", "args = [\"x\"]\n"+field+" = \"l\\n...\\n\"\n")
		if got := fieldsOf(wcScan(t, inline)); !slices.Equal(got, []string{field}) {
			t.Errorf("the key `%s` of a CLI case: %v", field, got)
		}
		file := wcRoot(t)
		wcPut(t, file, "go/app-cases/a.toml", plainCase)
		wcPut(t, file, "go/app-cases/a."+field, "l\n...\n")
		if got := fieldsOf(wcScan(t, file)); !slices.Equal(got, []string{field}) {
			t.Errorf("the file `%s` of a CLI case: %v", field, got)
		}
	}
	for _, f := range httpTextFields {
		root := wcRoot(t)
		wcPut(t, root, "go/app-cases/http/a.toml", httpRequest)
		wcPut(t, root, "go/app-cases/http/a."+f.field, "l\n...\n")
		if got := fieldsOf(wcScan(t, root)); !slices.Equal(got, []string{f.field}) {
			t.Errorf("the file of `%s` of an HTTP case: %v", f.field, got)
		}
	}
}

func TestAnOutThatReplayDoesNotReadDoesNotBlock(t *testing.T) {
	root := wcRoot(t)
	wcPut(t, root, "go/app-cases/a.toml", plainCase)
	// A plain file in place of the folder: `replay` ignores it.
	wcPut(t, root, "go/app-cases/a.out", "...\n")
	if found := wcScan(t, root); len(found) != 0 {
		t.Fatalf("%+v", found)
	}
}

func TestAnOutLinkToAFileInsideIsIgnoredToAFolderInsideIsReadAndOutsideIsRefused(t *testing.T) {
	root := wcRoot(t)
	out := filepath.Join(root, "go", "app-cases", "a.out")
	wcPut(t, root, "go/app-cases/a.toml", plainCase)
	wcPut(t, root, "go/app-cases/target.txt", "...\n")
	wcLink(t, filepath.Join(root, "go", "app-cases", "target.txt"), out)
	if found := wcScan(t, root); len(found) != 0 {
		t.Fatalf("a link to a file: %+v", found)
	}

	// A broken link: `replay` finds no folder.
	_ = os.Remove(out)
	wcLink(t, filepath.Join(root, "nowhere"), out)
	if found := wcScan(t, root); len(found) != 0 {
		t.Fatalf("a broken link: %+v", found)
	}

	// A link to a folder of the repository: `replay` reads it.
	_ = os.Remove(out)
	wcPut(t, root, "go/elsewhere/f.txt", "x\n...\n")
	wcLink(t, filepath.Join(root, "go", "elsewhere"), out)
	if got := fieldsOf(wcScan(t, root)); !slices.Equal(got, []string{"out/f.txt"}) {
		t.Fatal(got)
	}

	// A link to a folder or a file outside the repository: refused, never read.
	outside := wcRoot(t)
	wcPut(t, outside, "f.txt", "...\n")
	for _, target := range []string{outside, filepath.Join(outside, "f.txt")} {
		_ = os.Remove(out)
		wcLink(t, target, out)
		found := wcScan(t, root)
		if len(found) != 1 || found[0].ID != "wildcard:unread:go/app-cases/a.out" || found[0].Unread == nil || *found[0].Unread != "a link that leaves the repository" {
			t.Fatalf("%s: %+v", target, found)
		}
	}
}

func TestTheIdentifierFollowsTheContent(t *testing.T) {
	a := foundWildcard("cli:a", "stdout", []byte("x\n...\n"))
	b := foundWildcard("cli:a", "stdout", []byte("x\n...\nmore\n"))
	if a.ID == b.ID || a.ID != foundWildcard("cli:a", "stdout", []byte("x\n...\n")).ID {
		t.Fatal(a.ID, b.ID)
	}
}

func TestAnExpectedFileThatIsALinkOutOfTheRepositoryIsAnUnreadItem(t *testing.T) {
	root, outside := wcRoot(t), wcRoot(t)
	wcPut(t, outside, "secret.txt", "...\n")
	wcPut(t, root, "go/app-cases/a.toml", plainCase)
	wcLink(t, filepath.Join(outside, "secret.txt"), filepath.Join(root, "go", "app-cases", "a.stdout"))
	found := wcScan(t, root)
	if len(found) != 1 || found[0].ID != "wildcard:unread:go/app-cases/a.stdout" || found[0].Unread == nil || *found[0].Unread != "a link that leaves the repository" {
		t.Fatalf("%+v", found)
	}
}
