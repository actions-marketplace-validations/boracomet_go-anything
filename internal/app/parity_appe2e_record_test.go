package app_test

import (
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/app"
)

// rust-anything's tests/app.rs and tests/app_stale.rs, the recording tests not ported elsewhere:
// a normalizer that matches a line break, and what a recording that lost a case to a timeout
// keeps of the saved settings.

// tests/app.rs `a_line_spanning_normalizer_skips_only_the_cases_it_folded_across_lines`. The
// reference also gives the recording a lifted app whose `tests/app_cases.rs` was edited by hand
// and checks the note naming the trycmd skips it needs (`trycmd_test`): go-anything's lifted app
// has no generated test that replays the cases (`app replay --build <binary>` does it), so there
// is no such file and no note.
func TestParityAppE2EALineSpanningNormalizerSkipsOnlyTheCasesItFoldedAcrossLines(t *testing.T) {
	need(t, "python3")
	cli := "import os, sys\n" +
		"case = sys.argv[1]\n" +
		"if case == 'inline':\n    print('id=abc done')\n" +
		"elif case == 'noise':\n    print('took', os.getpid(), 'ms')\n" +
		"else:\n    print('id=abc\\nsecond line')\n"
	repo := oneOff(t, map[string]string{
		"cli.py": cli,
		"inputs.jsonl": "{\"name\": \"inline\", \"args\": [\"inline\"]}\n" +
			"{\"name\": \"noise\", \"args\": [\"noise\"]}\n" +
			"{\"name\": \"multi\", \"args\": [\"multi\"]}\n",
	})
	record(t, app.RecordOptions{Repo: repo, Run: []string{"python3", "cli.py"}, Inputs: filepath.Join(repo, "inputs.jsonl"), Normalize: []string{"ident=id=[^ ]+"}})
	stdout := func(name string) string {
		return strings.ReplaceAll(read(t, repo, name+".stdout"), "\r\n", "\n")
	}
	if got := stdout("inline"); got != "[..] done\n" {
		t.Errorf("inline: %q", got)
	}
	if got := stdout("noise"); got != "took [..] ms\n" {
		t.Errorf("noise: %q", got)
	}
	if got := stdout("multi"); got != "[..] line\n" {
		t.Errorf("multi: %q", got)
	}
	config, err := app.LoadConfig(repo)
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string][]string{"multi": {"stdout"}}; !reflect.DeepEqual(config.AcrossLines, want) {
		t.Errorf("across_lines: %v, want %v", config.AcrossLines, want)
	}
}

// paeRecordAgainAfterATimeout is the reference's `rerecord_after_timeout` without the lifted
// app's test file: `manual` and `slow` are recorded under the name `tool`, then the tool prints
// its lines in another order on every run (so `manual`'s stdout is unordered) and `slow` stops
// answering; the recording under newName fails. The settings it saved are returned, and a last
// recording with the tool steady again must pass.
func paeRecordAgainAfterATimeout(t *testing.T, newName string) *app.Config {
	t.Helper()
	need(t, "node")
	repo := oneOff(t, map[string]string{
		"tool.cjs": "console.log('steady')",
		"in.jsonl": "{\"name\":\"manual\",\"args\":[\"manual\"]}\n{\"name\":\"slow\",\"args\":[\"slow\"]}\n",
	})
	two := uint64(2)
	opts := func(name string) app.RecordOptions {
		return app.RecordOptions{Repo: repo, Run: []string{"node", "tool.cjs"}, Inputs: filepath.Join(repo, "in.jsonl"), Name: name, TimeoutSecs: &two}
	}
	record(t, opts("tool"))
	script := filepath.Join(repo, "tool.cjs")
	os.WriteFile(script, []byte(`
const fs = require('node:fs');
if (process.argv[2] === 'slow') {
    setTimeout(() => {}, 30_000);
} else {
    const counter = __dirname + '/count';
    const again = fs.existsSync(counter);
    fs.writeFileSync(counter, '1');
    console.log(again ? 'b\na' : 'a\nb');
}
`), 0o644)
	if _, err := app.Record(opts(newName)); err == nil || !strings.Contains(err.Error(), "slow") {
		t.Fatalf("a case that does not answer fails the recording and is named: %v", err)
	}
	config, err := app.LoadConfig(repo)
	if err != nil || config == nil {
		t.Fatalf("%+v %v", config, err)
	}
	os.WriteFile(script, []byte("console.log('steady')"), 0o644)
	record(t, opts(newName))
	return config
}

// tests/app_stale.rs `a_partial_recording_cannot_turn_a_manual_skip_into_a_generated_skip`: the
// reference then checks that the lifted app's `tests/app_cases.rs` still skips `manual.toml`;
// go-anything has no such file (see above), so what is left is that the partial recording keeps
// `manual`'s unordered stdout, the setting such a skip came from.
func TestParityAppE2EAPartialRecordingKeepsTheUnorderedSettingOfAKeptCase(t *testing.T) {
	config := paeRecordAgainAfterATimeout(t, "tool")
	if !slices.Contains(slices.Collect(maps.Keys(config.Unordered)), "manual") {
		t.Errorf("unordered: %v", config.Unordered)
	}
}

// tests/app_stale.rs `a_partial_recording_cannot_leave_the_trycmd_binary_under_its_old_name`: the
// reference checks the binary name in the lifted app's test; here, the name the partial recording
// saved.
func TestParityAppE2EAPartialRecordingSavesTheNewName(t *testing.T) {
	config := paeRecordAgainAfterATimeout(t, "newtool")
	if config.Name != "newtool" {
		t.Errorf("name: %q", config.Name)
	}
	if !slices.Contains(slices.Collect(maps.Keys(config.Unordered)), "manual") {
		t.Errorf("unordered: %v", config.Unordered)
	}
}

// paeTool is the node tool of the reference's `check_partial_recording_guidance`: a CLI, or with
// the argument `server` a server, whose `slow` case stops answering once the file `partial`
// exists.
const paeTool = `
const fs = require('node:fs');
function slow(key) { return key === 'slow' && fs.existsSync(__dirname + '/partial'); }
if (process.argv[2] === 'server') {
    require('node:http').createServer((req, res) => {
        if (!slow(req.url.slice(1))) res.end('steady\n');
    }).listen(process.env.PORT, '127.0.0.1');
} else if (slow(process.argv[2])) {
    setTimeout(() => {}, 30_000);
} else {
    console.log('steady');
}
`

// tests/app_stale.rs `a_partial_cli_record_keeps_retained_order_metadata_and_reports_test_guidance`,
// the CLI half (the server half is in internal/apphttp). The guidance half (`required trycmd
// skips: slow.toml` and a hand-edited `tests/app_cases.rs` left alone) has no counterpart:
// go-anything's lifted app has no generated test of the cases.
func TestParityAppE2EAPartialCLIRecordKeepsTheOrderSettingsOfTheCasesItKept(t *testing.T) {
	need(t, "node")
	repo := oneOff(t, map[string]string{
		"tool.cjs": paeTool,
		"in.jsonl": "{\"name\":\"stable\",\"args\":[\"stable\"]}\n{\"name\":\"slow\",\"args\":[\"slow\"]}\n",
	})
	two := uint64(2)
	opts := app.RecordOptions{Repo: repo, Run: []string{"node", "tool.cjs"}, Inputs: filepath.Join(repo, "in.jsonl"), Name: "tool", TimeoutSecs: &two}
	record(t, opts)
	previous, err := app.LoadConfig(repo)
	if err != nil {
		t.Fatal(err)
	}
	previous.Unordered = map[string][]string{}
	for _, name := range []string{"slow", "stable", "deleted"} {
		previous.Unordered[name] = []string{"stdout"}
	}
	previous.Recorded = append(previous.Recorded, "deleted")
	if err := previous.Save(repo); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(repo, "partial"), nil, 0o644)
	_, err = app.Record(opts)
	if err == nil || !strings.Contains(err.Error(), "did not answer") {
		t.Fatalf("%v", err)
	}
	config, err := app.LoadConfig(repo)
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string][]string{"slow": {"stdout"}}; !reflect.DeepEqual(config.Unordered, want) {
		t.Errorf("unordered: %v, want %v", config.Unordered, want)
	}
	if slices.Contains(config.Recorded, "deleted") {
		t.Errorf("recorded: %v", config.Recorded)
	}
}
