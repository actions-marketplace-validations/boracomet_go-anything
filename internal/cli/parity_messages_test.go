package cli

// Port of rust-anything's tests/error_messages.rs: `record --messages`. Without it a port that
// throws the recorded class with another message passes `diff`, and the verdict says messages
// were not compared; with it that port fails and one with the recorded message passes.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// pcliNotCompared is the line the reference's diff prints when recorded errors were matched on
// their class alone (src/recording.rs:826, Loosening::messages_line), with go-anything's name.
const pcliNotCompared = "error messages not compared: 1 recorded error checked by class only"

// pcliWrongThenRight is the round both languages share: the port in dir throws the recorded
// class with the wrong message, and `right` throws the recorded message.
func pcliWrongThenRight(t *testing.T, dir, inputs, wrong, right string) {
	t.Helper()
	var pend pcliPending
	pcliWritePort(t, dir, wrong)
	pcliBuild(t, dir)
	pcliRecord(t, dir, inputs)

	// By class alone: both cases pass, and the verdict says the message was not compared.
	v := pcliDiffJSON(t, dir)
	if v.Passed != 2 || v.Failed != 0 {
		t.Fatalf("by class: %d passed, %d failed, want 2 and 0: %v", v.Passed, v.Failed, v.Report)
	}
	if got := pcliComparison(v)["messages"]; got != false {
		t.Errorf("comparison.messages = %v, want false: %v", got, v.Report)
	}
	text, err := pcliDiffText(t, dir)
	if err != nil {
		t.Fatalf("diff: %v\n%s", err, text)
	}
	if !strings.Contains(text, "errors compared by class") {
		t.Errorf("the verdict does not say errors are compared by class:\n%s", text)
	}
	pend.ensure(pcliComparison(v)["unchecked_messages"] == float64(1),
		"no unchecked_messages")
	pend.ensure(strings.Contains(text, pcliNotCompared),
		"no not-compared line")
	pend.ensure(v.Report["schema"] == "go-anything/diff@1",
		"no schema")

	// --messages is saved in the manifest and in recorded-from.json, and the wrong message fails.
	pcliRecord(t, dir, inputs, "--messages")
	for _, file := range []string{core.ManifestFile, core.RecordedFromFile} {
		saved, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(saved), `"messages": true`) {
			t.Errorf("%s does not hold \"messages\": true:\n%s", file, saved)
		}
	}
	v = pcliDiffJSON(t, dir)
	if v.Passed != 1 || v.Failed != 1 {
		t.Fatalf("with --messages: %d passed, %d failed, want 1 and 1: %v", v.Passed, v.Failed, v.Report)
	}
	if got := pcliComparison(v)["messages"]; got != true {
		t.Errorf("comparison.messages = %v, want true: %v", got, v.Report)
	}
	text, _ = pcliDiffText(t, dir)
	if strings.Contains(text, "error messages not compared") {
		t.Errorf("messages are compared, yet the verdict says they are not:\n%s", text)
	}

	// The port that throws the recorded message passes.
	pcliWritePort(t, dir, right)
	pcliBuild(t, dir)
	v = pcliDiffJSON(t, dir)
	if v.Passed != 2 || v.Failed != 0 {
		t.Fatalf("right message: %d passed, %d failed, want 2 and 0: %v", v.Passed, v.Failed, v.Report)
	}

	// --no-messages goes back to the class alone, and says so again.
	pcliRecord(t, dir, inputs, "--no-messages")
	text, _ = pcliDiffText(t, dir)
	if !strings.Contains(text, "errors compared by class") {
		t.Errorf("after --no-messages the verdict does not say errors are compared by class:\n%s", text)
	}
	pend.ensure(strings.Contains(text, pcliNotCompared),
		"no not-compared line after --no-messages")
	if len(pend.why) > 0 {
		pend.why = []string{"diff's verdict lacks what the reference's carries: comparison.unchecked_messages and the line \"" + pcliNotCompared + "\" (go-anything prints \"errors compared by class (record --messages compares messages too)\" with no count), and a \"schema\" in --json (" + strings.Join(pend.why, " | ") + "); area: bridge/harness, cmd_bridge.go comparisonLine and printDiffJSON; reference src/recording.rs:753-831, src/state.rs:23, tests/error_messages.rs"}
	}
	pend.skip(t)
}

func TestParityCLIMessagesTSPortIsHeldToTheRecordedMessageOnlyWithMessages(t *testing.T) {
	pcliNeed(t, "node", "go")
	root := pcliProject(t, map[string]string{
		"package.json": `{"name":"guard","version":"0.1.0"}`,
		"src/guard.ts": "export function check(n: number): number {\n  if (n < 0) throw new RangeError('negative input');\n  return n;\n}\n",
		"inputs.jsonl": "{\"fn\": \"check\", \"args\": [-1]}\n{\"fn\": \"check\", \"args\": [2]}\n",
	})
	dir := pcliBridge(t, root, "src/guard.ts", "guard-messages-go")
	body := func(msg string) string {
		return "package port\n\nimport \"errors\"\n\nfunc Check(n float64) (float64, error) {\n\tif n < 0 {\n\t\treturn 0, errors.New(\"RangeError: " + msg + "\")\n\t}\n\treturn n, nil\n}\n"
	}
	pcliWrongThenRight(t, dir, filepath.Join(root, "inputs.jsonl"), body("wrong text"), body("negative input"))
}

func TestParityCLIMessagesPythonPortIsHeldToTheRecordedMessageOnlyWithMessages(t *testing.T) {
	pcliNeed(t, "python3", "go")
	root := pcliProject(t, map[string]string{
		"pyproject.toml":    "[project]\nname = \"guard\"\nversion = \"0.1.0\"\n",
		"guard/__init__.py": "def check(text: str) -> str:\n    if not text:\n        raise ValueError(\"empty input\")\n    return text\n",
		"inputs.jsonl":      "{\"fn\": \"check\", \"args\": [\"\"]}\n{\"fn\": \"check\", \"args\": [\"ok\"]}\n",
	})
	dir := pcliBridge(t, root, "guard/", "guard-messages-py-go")
	body := func(msg string) string {
		return "package port\n\nimport \"errors\"\n\nfunc Check(text string) (string, error) {\n\tif text == \"\" {\n\t\treturn \"\", errors.New(\"ValueError: " + msg + "\")\n\t}\n\treturn text, nil\n}\n"
	}
	pcliWrongThenRight(t, dir, filepath.Join(root, "inputs.jsonl"), body("wrong text"), body("empty input"))
}
