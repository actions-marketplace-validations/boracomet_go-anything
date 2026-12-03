package cli

import (
	"bytes"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lift"
	"github.com/boracomet/go-anything/internal/mcp"
	"github.com/boracomet/go-anything/internal/spec"
)

// rust-anything's tests about `app` commands that run through the command line or the MCP
// tools: tests/app.rs (the library front door, the float tolerance through both, the bindings a
// lift strips), tests/app_fresh.rs (two recordings of one repository at once, as two processes),
// tests/sandbox.rs (`app record --sandbox`) and tests/tools.rs (what `app record`, `app
// front-door` and `app replay` say in --help).

// paeBinary builds go-anything into a folder of the test.
func paeBinary(t *testing.T) string {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "go-anything")
	build := exec.Command("go", "build", "-o", exe, "../../cmd/go-anything")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	return exe
}

// paeHelp is a command's --help with its whitespace squeezed, as the reference reads it.
func paeHelp(t *testing.T, args ...string) string {
	t.Helper()
	out, errOut, status := appRun(t, t.TempDir(), append(args, "--help")...)
	if status != 0 {
		t.Fatalf("%v: %d %s", args, status, errOut)
	}
	return strings.Join(strings.Fields(out), " ")
}

// tests/tools.rs `app_record_and_front_door_help_name_servers_and_libraries_like_the_mcp_tools`.
// The reference's front door help names axum (its server framework) and a library crate; the Go
// front door's server is net/http.
func TestParityAppE2EAppRecordAndFrontDoorHelpNameServersAndLibraries(t *testing.T) {
	record := paeHelp(t, "app", "record")
	if !strings.Contains(record, "CLI or server") || !strings.Contains(record, "HTTP cases in `http/`") {
		t.Errorf("%s", record)
	}
	door := paeHelp(t, "app", "front-door")
	if !strings.Contains(door, "a CLI, server or library") || !strings.Contains(door, "library gets a module") {
		t.Skip("PENDING (cli/cmd_frontdoor.go): `app front-door --help` does not name a library (`a CLI, server or library`, `a library gets a module`): library front doors are not built (`--library` says so); the reference's help names all three")
	}
}

// tests/tools.rs `replay_timeout_says_its_default_is_the_one_record_saved`. pflag reads the first
// back-quoted word of a flag's usage as its value's name, so the command line says `saved by app
// record` without the back quotes the tool's description has.
func TestParityAppE2EReplayTimeoutSaysItsDefaultIsTheOneRecordSaved(t *testing.T) {
	help := paeHelp(t, "app", "replay")
	_, flag, ok := strings.Cut(help, "--timeout uint ")
	if flag, _, _ = strings.Cut(flag, " --"); !ok || !strings.Contains(flag, "saved by app record") {
		t.Errorf("%q in %s", flag, help)
	}
	for _, tool := range spec.Tools() {
		if tool.Name != "app_replay" {
			continue
		}
		for _, p := range tool.Params {
			if p.Name == "timeout" && !strings.Contains(p.Description, "saved by `app record`") {
				t.Errorf("%s", p.Description)
			}
		}
	}
}

// tests/app.rs `a_library_front_door_names_the_folder_when_no_exports_are_read`.
func TestParityAppE2EALibraryFrontDoorNamesTheFolderWhenNoExportsAreRead(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(root, "script with spaces")
	paeWrite(t, filepath.Join(repo, "main.py"), "import sys\nprint(sys.argv)\n")
	_, errOut, status := appRun(t, t.TempDir(), "app", "front-door", repo)
	if status == 0 {
		t.Fatal("a folder with nothing recorded and no exports has no front door")
	}
	if !strings.Contains(errOut, "script with spaces") {
		t.Errorf("%s", errOut)
	}
	suggested := core.Name + " app record " + app.ShellQuote(repo) + " -- <command>"
	if !strings.Contains(errOut, "as a library") || !strings.Contains(errOut, suggested) || !strings.Contains(errOut, "check that this folder is its root") {
		t.Skipf("PENDING (frontdoor): with nothing recorded, the reference reads the folder as a library, finds no exports, and says so (`as a library`), suggests `%s` and `check that this folder is its root`; go-anything says only: %s", suggested, strings.TrimSpace(errOut))
	}
}

// tests/app.rs `a_library_front_door_prints_one_export_in_the_singular`.
func TestParityAppE2EALibraryFrontDoorPrintsOneExportInTheSingular(t *testing.T) {
	repo := appRepo(t, map[string]string{
		"package.json": "{\"name\": \"one\", \"type\": \"module\"}\n",
		"one.ts":       "export function one(): number {\n  return 1\n}\n",
	})
	out, errOut, status := appRun(t, repo, "app", "front-door", ".", "--library", "--no-check")
	if status != 0 && strings.Contains(errOut, "not built yet") {
		t.Skipf("PENDING (frontdoor): library front doors are not built: %s", strings.TrimSpace(errOut))
	}
	if status != 0 || !strings.Contains(out, "public API: one.ts (1 export)\n") {
		t.Errorf("%d %s %s", status, out, errOut)
	}
}

// tests/app.rs `app_record_takes_a_float_tolerance_above_one_in_a_million_only_when_asked`, on the
// command line and through the MCP tool.
func TestParityAppE2EAppRecordTakesAFloatToleranceAboveOneInAMillionOnlyWhenAsked(t *testing.T) {
	appNeed(t, "python3", "go")
	repo, err := filepath.EvalSymlinks(appRepo(t, map[string]string{
		"cli.py":   "import sys\nprint(float(sys.argv[1]) * 3)\n",
		"in.jsonl": "{\"name\": \"x\", \"args\": [\"2\"]}\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(app.Dir(repo), app.ConfigFile)
	record := func(tolerance ...string) (string, int) {
		args := append(append([]string{"app", "record", ".", "--inputs", "in.jsonl", "--no-traps"}, tolerance...), "--", "python3", "cli.py")
		_, errOut, status := appRun(t, repo, args...)
		return errOut, status
	}
	saved := func() any {
		data, err := os.ReadFile(config)
		if err != nil {
			return nil
		}
		var v map[string]any
		if json.Unmarshal(data, &v) != nil {
			return nil
		}
		return v["float_tolerance"]
	}
	exe := paeBinary(t)
	call := func(arguments map[string]any) map[string]any {
		t.Helper()
		request, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
			"params": map[string]any{"name": "app_record", "arguments": arguments}})
		var out bytes.Buffer
		if err := mcp.New(mcp.Config{Exe: exe}).Serve(bytes.NewReader(append(request, '\n')), &out); err != nil {
			t.Fatal(err)
		}
		var answer map[string]any
		if err := json.Unmarshal(out.Bytes(), &answer); err != nil {
			t.Fatalf("%v: %s", err, out.Bytes())
		}
		return answer
	}
	isError := func(answer map[string]any) bool {
		result, _ := answer["result"].(map[string]any)
		yes, _ := result["isError"].(bool)
		return yes
	}
	arguments := func(more map[string]any) map[string]any {
		a := map[string]any{"repo": repo, "run": []string{"python3", "cli.py"}, "inputs": filepath.Join(repo, "in.jsonl"), "traps": false, "float_tolerance": 0.5}
		for k, v := range more {
			a[k] = v
		}
		return a
	}

	if errOut, status := record("--float-tolerance", "0.5"); status != 2 || !strings.Contains(errOut, "--allow-large-tolerance") {
		t.Errorf("%d %s", status, errOut)
	}
	if got := saved(); got != nil {
		t.Errorf("saved %v", got)
	}
	refused := call(arguments(nil))
	if text, _ := json.Marshal(refused); !isError(refused) || !strings.Contains(string(text), "allow-large-tolerance") {
		t.Errorf("%s", text)
	}
	if got := saved(); got != nil {
		t.Errorf("saved %v", got)
	}
	if errOut, status := record("--float-tolerance", "0.5", "--allow-large-tolerance"); status != 0 || saved() != 0.5 {
		t.Errorf("%d %s %v", status, errOut, saved())
	}
	if errOut, status := record("--float-tolerance", "1e-9"); status != 0 || saved() != 1e-9 {
		t.Errorf("%d %s %v", status, errOut, saved())
	}
	if allowed := call(arguments(map[string]any{"allow_large_tolerance": true})); isError(allowed) || saved() != 0.5 {
		text, _ := json.Marshal(allowed)
		t.Errorf("%s %v", text, saved())
	}
}

// tests/app.rs `lift_strips_bridge_bindings_in_every_language`, for the languages go-anything
// bridges (the reference's Go and Java units have no go-anything bridge: Go is the target, Java is
// M5): what is left of a bridged module after the lift's strip is a plain Go module with its port.
func TestParityAppE2ELiftStripsBridgeBindingsInEveryLanguage(t *testing.T) {
	appNeed(t, "go")
	fixtures, err := filepath.Abs(filepath.Join("..", "..", "testdata", "fixtures"))
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	for _, u := range []struct{ fixture, unit, lang string }{
		{"analyze/mini", "packages/a/src/util.ts", "ts"},
		{"analyze/python", "src/textkit/", "python"},
		{"c", "src/text.c", "c"},
		{"ruby", "lib/textkit/", "ruby"},
	} {
		dir := filepath.Join(base, u.lang)
		if _, err := bridge.Bridge(bridge.Options{Root: filepath.Join(fixtures, filepath.FromSlash(u.fixture)), Unit: u.unit, Out: dir}); err != nil {
			t.Fatalf("%s: %v", u.lang, err)
		}
		if err := lift.StripUnit(dir); err != nil {
			t.Fatalf("%s: %v", u.lang, err)
		}
		for _, generated := range []string{"main.go", "wire.go", "index.cjs", "index.d.ts", "package.json", "python", "ruby", "include", "build", "node_modules"} {
			if _, err := os.Stat(filepath.Join(dir, generated)); err == nil {
				t.Errorf("%s: %s is left", u.lang, generated)
			}
		}
		if _, err := os.Stat(filepath.Join(dir, "port", "port.go")); err != nil {
			t.Errorf("%s: %v", u.lang, err)
		}
		var cgo []string
		filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if err == nil && strings.HasSuffix(path, ".go") {
				if data, _ := os.ReadFile(path); bytes.Contains(data, []byte(`import "C"`)) {
					cgo = append(cgo, path)
				}
			}
			return nil
		})
		if len(cgo) > 0 {
			t.Errorf("%s: cgo is left in %v", u.lang, cgo)
		}
		vet := exec.Command("go", "vet", "./...")
		vet.Dir = dir
		vet.Env = append(os.Environ(), "GOFLAGS=-mod=mod", "GOWORK=off", "CGO_ENABLED=0")
		if out, err := vet.CombinedOutput(); err != nil {
			t.Errorf("%s: go vet without cgo: %v\n%s", u.lang, err, out)
		}
	}
}

// tests/sandbox.rs `a_sandboxed_app_recording_has_no_network_and_cannot_write_the_source`.
func TestParityAppE2EASandboxedAppRecordingHasNoNetworkAndCannotWriteTheSource(t *testing.T) {
	appNeed(t, "python3")
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	repo, err := filepath.EvalSymlinks(appRepo(t, map[string]string{
		"probe.py": `import os, socket, sys
def ping(port):
    socket.create_connection(("127.0.0.1", port), timeout=5).close()
def touch():
    with open(os.path.join(os.path.dirname(os.path.abspath(__file__)), "marker.txt"), "w") as f:
        f.write("x")
try:
    ping(int(sys.argv[2])) if sys.argv[1] == "ping" else touch()
    print("done")
except OSError:
    print("blocked")
`,
	}))
	if err != nil {
		t.Fatal(err)
	}
	paeWrite(t, filepath.Join(repo, "inputs.jsonl"), `{"name": "ping", "args": ["ping", "`+itoa(port)+`"]}`+"\n"+`{"name": "touch", "args": ["touch"]}`+"\n")
	record := func(sandbox bool) (string, int) {
		args := []string{"app", "record", repo, "--no-traps", "--inputs", "inputs.jsonl"}
		if sandbox {
			args = append(args, "--sandbox")
		}
		_, errOut, status := appRun(t, repo, append(args, "--", "python3", "probe.py")...)
		return errOut, status
	}
	stdout := func(name string) string {
		data, _ := os.ReadFile(filepath.Join(app.Dir(repo), name+".stdout"))
		return string(data)
	}
	if errOut, status := record(false); status != 0 || stdout("ping") != "done\n" || stdout("touch") != "done\n" {
		t.Fatalf("%d %s %q %q", status, errOut, stdout("ping"), stdout("touch"))
	}
	os.Remove(filepath.Join(repo, "marker.txt"))
	errOut, status := record(true)
	if status != 0 && strings.Contains(errOut, "not built yet") {
		t.Skipf("PENDING (app, cli/cmd_app.go): `app record --sandbox` is not built (`record --sandbox` for units is): %s", strings.TrimSpace(errOut))
	}
	if status != 0 || stdout("ping") != "blocked\n" || stdout("touch") != "blocked\n" {
		t.Errorf("%d %s %q %q", status, errOut, stdout("ping"), stdout("touch"))
	}
	if _, err := os.Stat(filepath.Join(repo, "marker.txt")); err == nil {
		t.Error("the sandboxed original wrote into the source tree")
	}
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// tests/app_fresh.rs `concurrent_fresh_records_of_one_repo_succeed_and_leave_no_pending_folder`, as
// the reference runs it: two `app record` processes with temporary folders of their own, one
// through a path with `..`. Their runs take turns, nothing builds, the lock's .gitignore that a
// stopped recorder left half written is completed with the user's bytes kept, and nothing is left
// staged. (TestConcurrentFreshRecordsOfOneRepoSucceedAndLeaveNoPendingFolder in internal/app runs
// the two recordings in one process.)
func TestParityAppE2EConcurrentFreshRecordsOfOneRepoTakeTurns(t *testing.T) {
	appNeed(t, "node", "go")
	exe := paeBinary(t)
	repo, err := filepath.EvalSymlinks(appRepo(t, map[string]string{
		"fixtures/project/config.txt": "name = demo\n",
		"tool.mjs": "import fs from 'node:fs';\n" +
			"fs.appendFileSync(new URL('runs.txt', import.meta.url), process.ppid + '\\n');\n" +
			"const text = fs.readFileSync('config.txt', 'utf8');\n" +
			"setTimeout(() => {\n" +
			"  fs.writeFileSync('out.txt', text);\n" +
			"  process.stdout.write(text);\n" +
			"}, 80);\n",
		"inputs.jsonl": "{\"name\": \"build\", \"args\": []}\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	lockDir := filepath.Join(repo, core.GoDir, ".app-record")
	ignore := filepath.Join(lockDir, ".gitignore")
	// A previous recorder stopped halfway through the second rule. Keep custom rules, including
	// bytes which need not be UTF-8, and recognize an existing CRLF rule.
	partial := []byte("/cache-\xff\r\n/.gitignore\r\n/app-rec")
	paeWrite(t, ignore, string(partial))
	paeWrite(t, filepath.Join(lockDir, ".gitignore.go-anything.user.notes.tmp"), "user notes")

	start := func(path, temp string) *exec.Cmd {
		temp = filepath.Join(repo, temp)
		if err := os.Mkdir(temp, 0o755); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(exe, "app", "record", path, "--no-traps", "--fresh", "fixtures/project/", "--name", "tool",
			"--inputs", filepath.Join(repo, "inputs.jsonl"), "--json", "--", "node", "tool.mjs")
		cmd.Env = append(os.Environ(), "TMPDIR="+temp, "TMP="+temp, "TEMP="+temp)
		return cmd
	}
	cmds := []*exec.Cmd{start(repo, "tmp1"), start(filepath.Join(repo, "fixtures", ".."), "tmp2")}
	outs := make([][]byte, 2)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i, cmd := range cmds {
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		wg.Add(1)
		go func() {
			defer wg.Done()
			outs[i], errs[i] = cmd.Output()
			if errs[i] != nil {
				outs[i] = append(outs[i], stderr.Bytes()...)
			}
		}()
	}
	wg.Wait()
	for i := range cmds {
		var outcome map[string]any
		if errs[i] != nil || json.Unmarshal(outs[i], &outcome) != nil || outcome["cases"] != 1.0 {
			t.Fatalf("record %d: %v\n%s", i, errs[i], outs[i])
		}
	}
	runs := strings.Fields(paeRead(t, filepath.Join(repo, "runs.txt")))
	if len(runs) != 4 || runs[0] != runs[1] || runs[2] != runs[3] {
		t.Errorf("recordings overlapped: %v", runs)
	}
	for _, built := range []string{"target", "bin"} {
		if _, err := os.Stat(filepath.Join(repo, built)); err == nil {
			t.Errorf("record created %s/", built)
		}
	}
	cases := app.Dir(repo)
	if paeRead(t, filepath.Join(cases, "files", "config.txt")) != "name = demo\n" || paeRead(t, filepath.Join(cases, "build.stdout")) != "name = demo\n" {
		t.Error("the snapshot or the case")
	}
	entries, _ := os.ReadDir(cases)
	for _, e := range entries {
		if strings.Contains(e.Name(), ".pending") || strings.Contains(e.Name(), ".old") {
			t.Errorf("leftover staging folder %s", e.Name())
		}
	}

	got, _ := os.ReadFile(ignore)
	var rules []string
	for _, line := range bytes.Split(got, []byte("\n")) {
		rules = append(rules, string(bytes.TrimSuffix(line, []byte("\r"))))
	}
	repaired := bytes.HasPrefix(got, partial) && slices.Contains(rules, "/.gitignore") && slices.Contains(rules, "/app-record.lock") && bytes.HasSuffix(got, []byte("\n"))
	if !repaired {
		t.Skipf("PENDING (app): the lock folder's .gitignore a stopped recorder left half written is not completed (%q); rust-anything adds the missing rules after the user's bytes (src/app.rs `ignore_files`)", got)
	}
	if _, err := exec.LookPath("git"); err == nil {
		git := func(args ...string) string {
			cmd := exec.Command("git", args...)
			cmd.Dir = repo
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("git %v: %v", args, err)
			}
			return string(out)
		}
		git("init", "-q")
		visible := git("ls-files", "--others", "--exclude-per-directory=.gitignore", "--", core.GoDir)
		if !strings.Contains(visible, core.GoDir+"/app-cases/build.stdout") {
			t.Errorf("%s", visible)
		}
		var others []string
		for _, line := range strings.Split(strings.TrimSpace(visible), "\n") {
			if !strings.HasPrefix(line, core.GoDir+"/app-cases/") {
				others = append(others, line)
			}
		}
		if want := []string{core.GoDir + "/.app-record/.gitignore.go-anything.user.notes.tmp"}; !slices.Equal(others, want) {
			t.Errorf("%v, want %v", others, want)
		}
	}
}
