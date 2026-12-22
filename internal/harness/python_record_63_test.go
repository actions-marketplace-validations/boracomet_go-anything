package harness

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/recording"
)

// pyModule writes a Python unit m.py and the folder of its port module.
func pyModule(t *testing.T, src string, names ...string) (string, *core.Manifest) {
	t.Helper()
	if _, err := exec.LookPath(python()); err != nil {
		t.Skip("python not installed")
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "m.py"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "go", "m-go")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	m := &core.Manifest{Schema: core.ManifestSchema, Language: core.LangPython, Root: "../..", Unit: "m.py", ModuleName: "m-go", Kind: core.BridgeCShared}
	for _, n := range names {
		m.Exports = append(m.Exports, core.Export{Name: n, File: "m.py", Params: []core.Param{{Name: "n", TSType: "int"}}, Returns: "unknown"})
	}
	return dir, m
}

// harness_py.rs: a member of an enum with a value type equals its value and is not it. A port that
// returns the value must not match a recording of the member.
func TestAnEnumMemberIsNotRecordedAsItsValue(t *testing.T) {
	members := []struct{ name, base, value string }{
		{"int_enum", "enum.IntEnum", "2"},
		{"int_flag", "enum.IntFlag", "6"},
		{"str_enum", "str, enum.Enum", `"red"`},
		{"float_enum", "float, enum.Enum", "1.5"},
		{"path_enum", "Where, enum.Enum", `"/tmp"`},
		{"tuple_enum", "tuple, enum.Enum", "(1, 2)"},
		{"list_enum", "list, enum.Enum", "[1, 2]"},
		{"set_enum", "frozenset, enum.Enum", "frozenset({1, 2})"},
		{"bytes_enum", "bytes, enum.Enum", `b"\x01\x02"`},
		{"dict_enum", "dict, enum.Enum", `{"a": 1}`},
		{"date_enum", "datetime.date, enum.Enum", "(2026, 1, 2)"},
	}
	src := "import datetime\nimport enum\n\n\nclass Where(str):\n    def __fspath__(self):\n        return str(self)\n\n"
	var names []string
	for _, m := range members {
		src += "\nclass C_" + m.name + "(" + m.base + "):\n    A = " + m.value + "\n\n\ndef " + m.name + "(n):\n    return [C_" + m.name + ".A]\n"
		names = append(names, m.name)
	}
	dir, m := pyModule(t, src, names...)
	var inputs []recording.Input
	for _, n := range names {
		inputs = append(inputs, recording.Input{Fn: n, Args: []jsonv.Value{jsonv.IntValue(1)}})
	}
	outs, err := runSide(context.Background(), dir, m, original, inputs, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i, n := range names {
		ok, _ := outs[i].Result.Get("ok")
		if len(ok.Items()) != 1 {
			t.Errorf("%s: %s", n, outs[i].Result)
			continue
		}
		class, _ := ok.Items()[0].Get("$object")
		attrs, _ := ok.Items()[0].Get("attrs")
		name, _ := attrs.Get("_name_")
		if class.Str() != "C_"+n || name.Str() != "A" {
			t.Errorf("%s is recorded without its member: %s", n, ok)
		}
	}
}

// harness_py.rs: an input whose recorded line is over the limit is left out and named, and what the
// call left behind in the original does not reach the inputs after it.
func TestAnInputOverTheLineLimitIsDropped(t *testing.T) {
	dir, m := pyModule(t, `calls = []


def pad(n):
    calls.append(n)
    return [len(calls), "é" * n]
`, "pad")
	t.Setenv(EnvCaseMaxBytes, "2000")
	var inputs []recording.Input
	// 1100 two-byte characters are under the limit as characters and over it as bytes.
	for _, n := range []int64{1, 900, 5000, 2, 1100, 3} {
		inputs = append(inputs, recording.Input{Fn: "pad", Args: []jsonv.Value{jsonv.IntValue(n)}})
	}
	outs, err := runSide(context.Background(), dir, m, original, inputs, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"1", "2", "", "3", "", "4"} {
		if want == "" {
			if outs[i].Left != tooLarge {
				t.Errorf("input %d: %q %.80s", i, outs[i].Left, outs[i].Result)
			}
			continue
		}
		ok, _ := outs[i].Result.Get("ok")
		if len(ok.Items()) != 2 || ok.Items()[0].String() != want {
			t.Errorf("input %d: %q %.80s, want call %s", i, outs[i].Left, outs[i].Result, want)
		}
	}
}

// What the driver sends beside the recorded line does not count: the arguments as they are after the
// call, which `record` leaves out when the call did not change them.
func TestTheLineLimitCountsOnlyWhatIsRecorded(t *testing.T) {
	dir, m := pyModule(t, "def size(n):\n    return len(n)\n", "size")
	t.Setenv(EnvCaseMaxBytes, "2000")
	inputs := []recording.Input{{Fn: "size", Args: []jsonv.Value{jsonv.StringValue(strings.Repeat("x", 3000))}}}
	outs, err := runSide(context.Background(), dir, m, original, inputs, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ok, has := outs[0].Result.Get("ok"); !has || ok.String() != "3000" {
		t.Errorf("%q %.80s", outs[0].Left, outs[0].Result)
	}
}

// The limit fails `record` unless the loss is accepted, and the previous recording stays.
func TestRecordFailsOnAnInputOverTheLineLimit(t *testing.T) {
	dir, m := pyModule(t, "def pad(n):\n    return \"x\" * min(n, 5000)\n", "pad")
	if err := m.Write(dir); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvCaseMaxBytes, "4000")
	inputs := filepath.Join(t.TempDir(), "in.jsonl")
	if err := os.WriteFile(inputs, []byte(`{"fn":"pad","args":[5]}`+"\n"+`{"fn":"pad","args":[5000]}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := RecordOptions{Cases: 0, Inputs: inputs}
	_, err := Record(context.Background(), dir, opts)
	if err == nil || !strings.Contains(err.Error(), "1 of 2 generated inputs are not in the recording") || !strings.Contains(err.Error(), EnvCaseMaxBytes) {
		t.Fatalf("%v", err)
	}
	opts.AllowDropped = 1
	out, err := Record(context.Background(), dir, opts)
	if err != nil {
		t.Fatal(err)
	}
	if out.Cases != 1 || len(out.Dropped) != 1 || out.Dropped[0].Why != tooLarge {
		t.Errorf("%+v", out)
	}
}

// What `--inputs` holds is looked at for personal data; what `record` made up is not.
func TestRecordWarnsOfPersonalDataInSuppliedInputs(t *testing.T) {
	dir, m := pyModule(t, "OWNER = 'ann@corp-mail.com'\n\n\ndef same(n):\n    return n == 'ann@corp-mail.com'\n", "same")
	m.Exports[0].Params[0].TSType = "string"
	if err := m.Write(dir); err != nil {
		t.Fatal(err)
	}
	out, err := Record(context.Background(), dir, RecordOptions{Cases: 5})
	if err != nil {
		t.Fatal(err)
	}
	if out.PersonalData != nil {
		t.Errorf("nobody supplied an input: %+v", out.PersonalData)
	}
	inputs := filepath.Join(t.TempDir(), "in.jsonl")
	if err := os.WriteFile(inputs, []byte(`{"fn":"same","args":["x"]}`+"\n"+`{"fn":"same","args":["erika@corp-mail.com"]}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err = Record(context.Background(), dir, RecordOptions{Cases: 5, Inputs: inputs}); err != nil {
		t.Fatal(err)
	}
	if out.PersonalData == nil || out.PersonalData.Cases != 1 {
		t.Fatalf("%+v", out.PersonalData)
	}
	data, err := os.ReadFile(out.Path)
	if err != nil {
		t.Fatal(err)
	}
	if line := strings.Split(string(data), "\n")[out.PersonalData.Places[0].Line-1]; !strings.Contains(line, `"args":["erika@corp-mail.com"]`) {
		t.Errorf("the warning names line %d: %s", out.PersonalData.Places[0].Line, line)
	}
	if strings.Contains(out.PersonalData.Warning, "erika") {
		t.Error(out.PersonalData.Warning)
	}
}
