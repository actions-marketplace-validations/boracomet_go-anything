package cli

// Ports of rust-anything's tests/ask_again.rs: `drift` and `gate` when the original no longer
// gives the recorded answers. Every recorded input is asked again, the original is named and not
// the port, an original that varies is unstable, and nothing about the recording changes.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/boracomet/go-anything/internal/askagain"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
)

const (
	againFold1 = "export const fold = (text) => text.replaceAll(' ', '-')\n"
	againFold2 = "export const fold = (text) => text.replaceAll(' ', '-').replaceAll('⅞', '7-8')\n"
	againSlug  = "import { fold } from 'tiny-fold'\n\nexport function slug(text: string): string {\n  return '/p/' + fold(text)\n}\n"

	againFaithful = "package port\n\nimport \"strings\"\n\nfunc Slug(text string) (string, error) {\n" +
		"\treturn \"/p/\" + strings.ReplaceAll(text, \" \", \"-\"), nil\n}\n"
	againMixed = "package port\n\nimport \"strings\"\n\nfunc Slug(text string) (string, error) {\n" +
		"\tswitch text {\n\tcase \"c⅞d\":\n\t\treturn \"/p/c7-8d\", nil\n\tcase \"e⅞f\":\n\t\treturn \"/p/junk\", nil\n\t}\n" +
		"\treturn \"/p/\" + strings.ReplaceAll(text, \" \", \"-\"), nil\n}\n"
)

type againUnit struct{ repo, dir string }

func againInput(fn, arg string) string {
	data, _ := json.Marshal(map[string]any{"fn": fn, "args": []string{arg}})
	return string(data) + "\n"
}

// againNode is a TS unit that uses the package tiny-fold, bridged and recorded.
func againNode(t *testing.T, source, inputs string, count int) againUnit {
	t.Helper()
	pcliNeed(t, "node", "go")
	repo := pcliProject(t, map[string]string{
		"package.json":                        `{ "name": "again", "private": true, "type": "module" }`,
		"node_modules/tiny-fold/package.json": `{ "name": "tiny-fold", "version": "1.0.0", "type": "module", "exports": "./index.js" }`,
		"node_modules/tiny-fold/index.js":     againFold1,
		"src/unit.ts":                         source,
		"inputs.jsonl":                        inputs,
	})
	u := againUnit{repo: repo, dir: pcliBridge(t, repo, "src/unit.ts", "again-go")}
	args := []string{"record", u.dir, "--cases", fmt.Sprint(count)}
	if inputs != "" {
		args = append(args, "--inputs", filepath.Join(repo, "inputs.jsonl"))
	}
	u.run(t, 0, args...)
	return u
}

func (u againUnit) port(t *testing.T, src string) {
	t.Helper()
	pcliWritePort(t, u.dir, src)
	pcliBuild(t, u.dir)
}

func (u againUnit) fold(t *testing.T, src string) {
	t.Helper()
	pcliWrite(t, filepath.Join(u.repo, "node_modules/tiny-fold/index.js"), src)
}

// run is what a person sees of a command that must end with this status.
func (u againUnit) run(t *testing.T, want int, args ...string) string {
	t.Helper()
	out, errOut, status := pcliExecute(t, args...)
	if status != want {
		t.Fatalf("%v: status %d, want %d\n%s%s", args, status, want, out, errOut)
	}
	return out + errOut
}

func (u againUnit) json(t *testing.T, want int, args ...string) map[string]any {
	t.Helper()
	out, errOut, status := pcliExecute(t, append(args, "--json")...)
	var v map[string]any
	if err := json.Unmarshal([]byte(out), &v); err != nil || status != want {
		t.Fatalf("%v: status %d, want %d, %v\n%s%s", args, status, want, err, out, errOut)
	}
	return v
}

func (u againUnit) recording(t *testing.T) string {
	t.Helper()
	var all strings.Builder
	for _, name := range []string{core.CasesFile, core.RecordedFromFile, core.ManifestFile} {
		all.WriteString(ploopRead(t, filepath.Join(u.dir, name)))
	}
	return all.String()
}

func againHas(t *testing.T, said string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(said, part) {
			t.Errorf("no %q in\n%s", part, said)
		}
	}
}

// againLine is the line of a check in the gate's text.
func againLine(t *testing.T, said, start string) string {
	t.Helper()
	for _, l := range strings.Split(said, "\n") {
		if strings.HasPrefix(l, start) {
			return l
		}
	}
	t.Fatalf("no %q in\n%s", start, said)
	return ""
}

// tests/ask_again.rs `one_rare_answer_a_package_update_changed_is_found_on_every_run`.
func TestParityAskAgainARareChangedAnswerIsFoundOnEveryRun(t *testing.T) {
	u := againNode(t, againSlug, againInput("slug", "a⅞b"), 150)
	u.port(t, againFaithful)
	before := u.recording(t)
	clean := u.json(t, 0, "gate", u.dir)["original"].(map[string]any)
	if clean["changed"] != 0.0 || clean["asked"].(float64) <= 100 || clean["recorded"] != clean["asked"] {
		t.Errorf("a clean gate says %v", clean)
	}
	againHas(t, u.run(t, 0, "drift", u.dir), "No recorded answer changed")

	u.fold(t, againFold2)
	for seed := 1; seed <= 3; seed++ {
		gate := u.json(t, 1, "gate", u.dir, "--held-out-seed", fmt.Sprint(seed))
		if now := gate["original"].(map[string]any); now["changed"] != 1.0 || now["unstable"] != 0.0 {
			t.Errorf("seed %d: %v", seed, now)
		}
		if failed := fmt.Sprint(gate["failed"]); failed != "[held-out]" {
			t.Errorf("seed %d failed %s", seed, failed)
		}
	}
	// None of the inputs seed 1 draws reaches what the package changed, so only the recorded one
	// that does shows it.
	said := u.run(t, 1, "gate", u.dir, "--held-out-seed", "1")
	againHas(t, againLine(t, said, "FAIL  held-out"), "the original changed since it was recorded: 1 answer of the", "not the port")
	againHas(t, said, "go-anything drift", "no difference was found in the port", "Gate failed: the original changed since it was recorded: 1 answer")
	if strings.Contains(said, "make the port compute") || strings.Contains(said, "a⅞b") {
		t.Errorf("the verdict blames the port or holds an input:\n%s", said)
	}

	againHas(t, u.run(t, 1, "drift", u.dir), "The original changed: 1 of ", `slug("a⅞b")`, `was   "/p/a⅞b"`, `now   "/p/a7-8b"`, "port  still gives the old answer")
	drift := u.json(t, 1, "drift", u.dir)
	if drift["schema"] != "go-anything/drift@1" || drift["drifted"] != true || drift["changed"] != 1.0 || drift["unstable"] != 0.0 {
		t.Errorf("%v", drift)
	}
	row := drift["cases"].([]any)[0].(map[string]any)
	if row["port"] != "old" || row["verdict"] != "changed" || fmt.Sprint(row["was"]) != "map[ok:/p/a⅞b]" || fmt.Sprint(row["now"]) != "map[ok:/p/a7-8b]" {
		t.Errorf("%v", row)
	}
	if u.recording(t) != before {
		t.Error("the recording is not as it was")
	}

	u.fold(t, againFold1)
	u.run(t, 0, "drift", u.dir)
	u.run(t, 0, "gate", u.dir)
}

// tests/ask_again.rs `each_changed_case_says_which_answer_the_port_gives`.
func TestParityAskAgainEachCaseSaysWhichAnswerThePortGives(t *testing.T) {
	u := againNode(t, againSlug, againInput("slug", "a⅞b")+againInput("slug", "c⅞d")+againInput("slug", "e⅞f"), 5)
	u.fold(t, againFold2)
	drift := u.json(t, 1, "drift", u.dir)
	if drift["changed"] != 3.0 {
		t.Fatalf("%v", drift)
	}
	againHas(t, fmt.Sprint(drift["port_not_checked"]), "go-anything build")
	if _, has := drift["cases"].([]any)[0].(map[string]any)["port"]; has {
		t.Errorf("a port that was not asked gives an answer: %v", drift)
	}

	u.port(t, againMixed)
	gives := map[string]any{}
	for _, c := range u.json(t, 1, "drift", u.dir)["cases"].([]any) {
		row := c.(map[string]any)
		gives[fmt.Sprint(row["args"])] = row["port"]
	}
	if gives["[a⅞b]"] != "old" || gives["[c⅞d]"] != "new" || gives["[e⅞f]"] != "neither" {
		t.Errorf("%v", gives)
	}

	if said := u.run(t, 1, "drift", u.dir); strings.Contains(said, "an older go-anything") {
		t.Errorf("%s", said)
	}
	facts := filepath.Join(u.dir, core.RecordedFromFile)
	kept := ploopRead(t, facts)
	if err := os.Remove(facts); err != nil {
		t.Fatal(err)
	}
	againHas(t, u.run(t, 1, "drift", u.dir), "an older go-anything made this recording", "Recording: ")
	pcliWrite(t, facts, kept)

	said := u.run(t, 1, "gate", u.dir)
	againHas(t, againLine(t, said, "FAIL  behavior"), "the original changed since it was recorded: 3 answers")
	againHas(t, said, "recorded cases differ", "go-anything drift")
	u.fold(t, againFold1)
	if said := u.run(t, 1, "gate", u.dir); strings.Contains(said, "the original changed") {
		t.Errorf("a wrong port is said to be the original's change:\n%s", said)
	}

	u.run(t, 1, "diff", u.dir, "--write-known-failures")
	againHas(t, u.run(t, 0, "gate", u.dir, "--accept-known-failures", "2"), "the original gives the recorded answer to all")
	u.fold(t, againFold2)
	againHas(t, againLine(t, u.run(t, 1, "gate", u.dir, "--accept-known-failures", "2"), "FAIL  "), "the original changed since it was recorded")
}

// tests/ask_again.rs `an_original_that_varies_is_unstable_and_not_changed`.
func TestParityAskAgainAnOriginalThatVariesIsUnstable(t *testing.T) {
	u := againNode(t, "export function stamp(text: string): string {\n  return text === 'now' ? String(Math.floor(Date.now() / 1000)) : text\n}\n",
		againInput("stamp", "now"), 80)
	time.Sleep(1100 * time.Millisecond)
	drift := u.json(t, 1, "drift", u.dir)
	if drift["drifted"] != false || drift["changed"] != 0.0 || drift["unstable"] != 1.0 {
		t.Errorf("%v", drift)
	}
	row := drift["cases"].([]any)[0].(map[string]any)
	if _, asked := row["port"]; asked || row["verdict"] != "unstable" || row["then"] == nil {
		t.Errorf("%v", row)
	}
	said := u.run(t, 1, "drift", u.dir)
	againHas(t, said, "The original is unstable", "--pin-clock", "  then  ")
	if strings.Contains(said, "original changed") {
		t.Errorf("%s", said)
	}

	u.port(t, "package port\n\nimport (\n\t\"strconv\"\n\t\"time\"\n)\n\nfunc Stamp(text string) (string, error) {\n\tif text == \"now\" {\n\t\treturn strconv.FormatInt(time.Now().Unix(), 10), nil\n\t}\n\treturn text, nil\n}\n")
	gate := u.json(t, 1, "gate", u.dir)
	if now := gate["original"].(map[string]any); now["changed"] != 0.0 || now["unstable"] != 1.0 {
		t.Errorf("%v", now)
	}
}

// tests/ask_again.rs `a_drift_run_never_clears_a_stale_recording`.
func TestParityAskAgainDriftNeverClearsAStaleRecording(t *testing.T) {
	source := "export function fee(cents: number): number {\n  return cents >= 5000 ? 0 : 499\n}\n"
	u := againNode(t, source, "", 60)
	file := filepath.Join(u.repo, "src/unit.ts")
	pcliWrite(t, file, "// a note\n"+source)
	before := u.recording(t)
	for range 2 {
		againHas(t, u.run(t, 0, "drift", u.dir), "No recorded answer changed", "Recording: ", "changed since")
	}
	pcliWrite(t, file, strings.Replace(source, "5000", "6000", 1))
	if drift := u.json(t, 1, "drift", u.dir); drift["changed"].(float64) == 0 {
		t.Errorf("%v", drift)
	}
	if u.recording(t) != before {
		t.Error("the recording is not as it was")
	}
}

// tests/ask_again.rs `a_recording_made_from_another_module_is_asked_there_again`.
func TestParityAskAgainARecordingOfAnotherModuleIsAskedThere(t *testing.T) {
	u := againNode(t, "export function fee(cents: number): number {\n  return cents + 1\n}\n", "", 20)
	built := filepath.Join(u.repo, "built.js")
	pcliWrite(t, built, "export const fee = (cents) => cents + 2\n")
	u.run(t, 0, "record", u.dir, "--module", built)
	againHas(t, u.run(t, 0, "drift", u.dir), "No recorded answer changed")
	pcliWrite(t, built, "export const fee = (cents) => cents + 3\n")
	againHas(t, u.run(t, 1, "drift", u.dir), "The original changed")
}

// tests/ask_again.rs `an_original_that_keeps_a_total_is_asked_in_recorded_order`.
func TestParityAskAgainAnOriginalWithStateIsAskedInRecordedOrder(t *testing.T) {
	u := againNode(t, "let total = 0\nexport function add(step: number): number {\n  total = (total + (Number.isFinite(step) ? Math.abs(step) % 1000 : 1)) % 100000\n  return total\n}\n", "", 80)
	againHas(t, u.run(t, 0, "drift", u.dir), "No recorded answer changed")
}

// tests/ask_again.rs `an_original_too_slow_to_ask_everything_says_how_much_was_asked`.
func TestParityAskAgainASlowOriginalSaysHowMuchWasAsked(t *testing.T) {
	u := againNode(t, againSlug, againInput("slug", "a⅞b"), 150)
	ask := func() *askagain.Outcome {
		t.Helper()
		o, err := harness.AskAgain(context.Background(), u.dir, askagain.Options{Limit: 1, Seed: 3})
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	now := ask().Original
	if now.Asked != askagain.Sample || now.Recorded <= 100 || now.Problem() != "" {
		t.Errorf("%+v", now)
	}
	againHas(t, now.Line(), fmt.Sprintf("asked again 50 of %d recorded inputs", now.Recorded), "go-anything drift")
	// One of the few that moved makes it ask them all, however long that takes.
	u.fold(t, "export const fold = (text) => text + '!'\n")
	if now := ask().Original; now.Asked != now.Recorded || now.Changed != now.Recorded {
		t.Errorf("%+v", now)
	}
}

// tests/ask_again.rs `a_python_package_update_is_found_and_the_original_is_named`.
func TestParityAskAgainAPythonPackageUpdateIsFound(t *testing.T) {
	pcliNeed(t, "python3", "go")
	repo := pcliProject(t, map[string]string{
		"elsewhere/tiny_fold.py": "def fold(text):\n    return text.replace(\" \", \"-\")\n",
		"app/pyproject.toml":     "[project]\nname = \"again\"\nversion = \"0.1.0\"\n",
		"app/unit.py":            "from tiny_fold import fold\n\n\ndef slug(text: str) -> str:\n    return \"/p/\" + fold(text)\n",
		"inputs.jsonl":           againInput("slug", "a⅞b"),
	})
	t.Setenv("PYTHONPATH", filepath.Join(repo, "elsewhere"))
	u := againUnit{repo: repo, dir: pcliBridge(t, filepath.Join(repo, "app"), "unit.py", "again-py-go")}
	u.run(t, 0, "record", u.dir, "--cases", "150", "--inputs", filepath.Join(repo, "inputs.jsonl"))
	u.port(t, againFaithful)
	u.run(t, 0, "gate", u.dir)
	pcliWrite(t, filepath.Join(repo, "elsewhere/tiny_fold.py"), "def fold(text):\n    return text.replace(\" \", \"-\").replace(\"⅞\", \"7-8\")\n")
	againHas(t, u.run(t, 1, "drift", u.dir), `now   "/p/a7-8b"`, "still gives the old answer")
	for _, seed := range []string{"1", "2", "3"} {
		againHas(t, againLine(t, u.run(t, 1, "gate", u.dir, "--held-out-seed", seed), "FAIL  held-out"), "the original changed since it was recorded")
	}
}

// gate asks TypeScript, JavaScript and Python originals; for the others it says so, and drift
// asks them.
func TestAskAgainDriftTakesALanguageGateDoesNotAsk(t *testing.T) {
	pcliNeed(t, "php", "go")
	repo := pcliProject(t, map[string]string{
		"composer.json": `{ "name": "again/again" }`,
		"slug.php":      "<?php\n\nrequire_once __DIR__ . '/fold.php';\n\nfunction slug(string $text): string\n{\n    return '/p/' . str_replace(' ', FOLD, $text);\n}\n",
		"fold.php":      "<?php\n\nconst FOLD = '-';\n",
		"inputs.jsonl":  againInput("slug", "a b") + againInput("slug", "ab"),
	})
	u := againUnit{repo: repo, dir: pcliBridge(t, repo, "slug.php", "again-php-go")}
	pcliRecord(t, u.dir, filepath.Join(repo, "inputs.jsonl"))
	u.port(t, againFaithful)
	againHas(t, u.run(t, 0, "drift", u.dir), "No recorded answer changed")
	out, _, _ := pcliExecute(t, "gate", u.dir)
	againHas(t, out, "so whether it changed is not known: gate asks TypeScript, JavaScript and Python originals; `go-anything drift ")
	pcliWrite(t, filepath.Join(repo, "fold.php"), "<?php\n\nconst FOLD = '_';\n")
	againHas(t, u.run(t, 1, "drift", u.dir), "The original changed: 1 of 2", `now   "/p/a_b"`, "still gives the old answer")
}

// tests/ask_again.rs `drift_without_a_recording_says_what_to_run`.
func TestParityAskAgainDriftWithoutARecording(t *testing.T) {
	repo := pcliProject(t, map[string]string{
		"package.json": `{ "type": "module" }`,
		"src/unit.ts":  "export function id(n: number): number {\n  return n\n}\n",
	})
	u := againUnit{repo: repo, dir: pcliBridge(t, repo, "src/unit.ts", "none-go")}
	againHas(t, u.run(t, 2, "drift", u.dir), "no recorded cases", "go-anything record")
}

// tests/ask_again.rs `both_drift_commands_name_the_other`.
func TestParityAskAgainBothDriftCommandsNameTheOther(t *testing.T) {
	againHas(t, paeHelp(t, "drift"), "app drift`")
	againHas(t, paeHelp(t, "app", "drift"), "`go-anything drift")
}

// A port that matches every recorded case and failed held-out is not switched on, until it is
// fixed or --force says so.
func TestAFailedGateOfThisPortStopsEnable(t *testing.T) {
	u := againNode(t, againSlug, againInput("slug", "a b"), 0)
	u.port(t, strings.Replace(againFaithful, "\treturn", "\tif len(text) > 3 {\n\t\treturn \"long\", nil\n\t}\n\treturn", 1))
	u.run(t, 0, "diff", u.dir)
	if failed := u.json(t, 1, "gate", u.dir, "--held-out-seed", "1")["failed"]; !strings.Contains(fmt.Sprint(failed), "held-out") {
		t.Fatalf("failed %v", failed)
	}
	unit := filepath.Join(u.repo, "src/unit.ts")
	before := ploopRead(t, unit)
	againHas(t, u.run(t, 2, "enable", u.dir), "the last `gate` of this port failed on held-out", "go-anything gate ", "--force")
	if ploopRead(t, unit) != before {
		t.Fatal("a refused enable edited the original")
	}
	againHas(t, u.run(t, 0, "enable", u.dir, "--force"), "FORCED past a failing check: the last `gate` of this port failed on held-out")
	u.run(t, 0, "disable", u.dir)

	// The verdict is about the old port, so the fixed one is not held by it.
	u.port(t, againFaithful)
	againHas(t, u.run(t, 0, "enable", u.dir), "no current `gate` result for this port")
}
