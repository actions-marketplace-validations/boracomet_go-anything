package apphttp_test

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/app"
)

// paeTool is the node tool of rust-anything's `check_partial_recording_guidance`
// (tests/app_stale.rs): with the argument `server` a server whose `/slow` stops answering once
// the file `partial` exists.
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

// tests/app_stale.rs `a_partial_http_record_keeps_retained_order_metadata_and_reports_test_guidance`
// (the CLI half is in internal/app): a server recording that loses `slow` to a timeout keeps
// `slow`'s unordered body and drops the settings of cases that are gone; and once the saved
// settings say CLI again, a server recording does not take the CLI recording's settings for a case
// of the same name. The guidance half (`required trycmd skips: slow.toml`, a hand-edited
// `tests/app_cases.rs` left alone) has no counterpart: go-anything's lifted app has no generated
// test of the cases.
func TestParityAppE2EAPartialHTTPRecordKeepsTheOrderSettingsOfTheCasesItKept(t *testing.T) {
	need(t, "node")
	repo := oneOff(t, map[string]string{
		"tool.cjs": paeTool,
		"in.jsonl": "{\"name\":\"stable\",\"path\":\"/stable\"}\n{\"name\":\"slow\",\"path\":\"/slow\"}\n",
	})
	two := uint64(2)
	opts := withInputs(repo, "node", "tool.cjs", "server")
	opts.Name, opts.TimeoutSecs = "tool", &two
	record(t, opts)
	previous, err := app.LoadConfig(repo)
	if err != nil {
		t.Fatal(err)
	}
	previous.Unordered = map[string][]string{}
	for _, name := range []string{"slow", "stable", "deleted"} {
		previous.Unordered[name] = []string{"body"}
	}
	previous.Recorded = append(previous.Recorded, "deleted")
	if err := previous.Save(repo); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(repo, "partial"), nil, 0o644)
	if _, err := app.Record(opts); err == nil || !strings.Contains(err.Error(), "did not answer") {
		t.Fatalf("%v", err)
	}
	config, err := app.LoadConfig(repo)
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string][]string{"slow": {"body"}}; !reflect.DeepEqual(config.Unordered, want) {
		t.Errorf("unordered: %v, want %v", config.Unordered, want)
	}
	if slices.Contains(config.Recorded, "deleted") {
		t.Errorf("recorded: %v", config.Recorded)
	}

	// The settings say CLI now: an HTTP case still on disk must not take the CLI's rules.
	config.HTTP = nil
	if err := config.Save(repo); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Record(opts); err == nil {
		t.Fatal("the recording that loses slow again must fail")
	}
	current, err := app.LoadConfig(repo)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(current.Recorded, []string{"stable"}) || len(current.Unordered) != 0 {
		t.Errorf("recorded %v, unordered %v", current.Recorded, current.Unordered)
	}
}
