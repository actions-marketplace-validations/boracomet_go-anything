package mutate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/equiv"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/recording"
)

// thresholdPort compares with 41, and no recorded call comes near.
const thresholdPort = `package port

func F(n int64) bool {
	return n > 41
}
`

// played answers as the one comparison in a copy's port does, without a build: the fake harness
// lets every change survive.
func played(t *testing.T, m *core.Manifest, over string) func(dir string) equiv.Side {
	return func(dir string) equiv.Side {
		data, err := os.ReadFile(filepath.Join(dir, core.PortFile))
		if err != nil {
			t.Fatal(err)
		}
		code := string(data)
		return equiv.Side{M: m, Ask: func(_ context.Context, inputs []recording.Input) ([]harness.Answer, error) {
			out := make([]harness.Answer, len(inputs))
			for i, in := range inputs {
				n, _ := in.Args[0].Int()
				says := `{"ok":false}`
				switch {
				case strings.Contains(code, "n > 41"):
					if n > 41 {
						says = `{"ok":true}`
					}
				case over != "":
					if n >= 41 {
						says = over
					}
				case n >= 41 && strings.Contains(code, "n >= 41"), n > 42 && strings.Contains(code, "n > 42"), n > 40 && strings.Contains(code, "n > 40"):
					says = `{"ok":true}`
				}
				v, err := jsonv.Parse([]byte(says))
				if err != nil {
					t.Fatal(err)
				}
				out[i].Result = v
			}
			return out, nil
		}}
	}
}

func hunted(t *testing.T, over string) (string, *Report) {
	t.Helper()
	mod := makeModule(t, thresholdPort)
	manifest := filepath.Join(mod, core.ManifestFile)
	data, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	typed := strings.Replace(string(data), `{"name":"f"}`, `{"name":"f","params":[{"name":"n","ts_type":"int"}]}`, 1)
	if err := os.WriteFile(manifest, []byte(typed), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := core.ReadManifest(mod)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := Run(context.Background(), Options{ModuleDir: mod, Harness: fakeHarness{}, Hunt: true, side: played(t, m, over)})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Survived == 0 {
		t.Fatalf("every change survives this harness: %s", Text(rep))
	}
	return mod, rep
}

func TestAHuntFindsTheInputThatTellsASurvivorApart(t *testing.T) {
	mod, rep := hunted(t, "")
	recording, _ := os.ReadFile(filepath.Join(mod, core.CasesFile))
	if string(recording) != `{"fn":"f","args":[1],"ok":2}`+"\n" {
		t.Errorf("the recording was changed: %s", recording)
	}
	data, err := os.ReadFile(rep.HuntInputs)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	found := 0
	for _, m := range rep.Mutants {
		if m.Status != StatusSurvived || m.Hunt == nil {
			t.Fatalf("no hunt for %+v", m)
		}
		if m.Hunt.Outcome != HuntFound {
			continue
		}
		found++
		if want := `{"fn":"f","args":[41]}`; strings.Contains(m.Description, "> -> >=") && lines[m.Hunt.Line-1] != want {
			t.Errorf("%s: line %d is %s, not %s", m.Description, m.Hunt.Line, lines[m.Hunt.Line-1], want)
		}
	}
	if found == 0 {
		t.Fatalf("nothing found: %s", Text(rep))
	}
	if seen := map[string]bool{}; true {
		for _, l := range lines {
			if seen[l] {
				t.Errorf("%s is there twice", l)
			}
			seen[l] = true
		}
	}
	text := Text(rep)
	for _, want := range []string{"told apart by the input on line 1", "The recording is unchanged.", "--explore-states 0 --keep=all"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
}

func TestAChangeThatOnlyPanicsIsSaidToFail(t *testing.T) {
	_, rep := hunted(t, `{"error":"GoPanic: boom"}`)
	for _, m := range rep.Mutants {
		if m.Hunt.Outcome != HuntOnlyFails || m.Hunt.Line == 0 {
			t.Errorf("%s: %+v", m.Description, m.Hunt)
		}
	}
	if !strings.Contains(Text(rep), "where the port answers") {
		t.Error(Text(rep))
	}
}

func TestAnEquivalentChangeIsNotToldApartAndAnOldFileGoes(t *testing.T) {
	mod := makeModule(t, thresholdPort)
	m, err := core.ReadManifest(mod)
	if err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(mod, HuntInputs)
	if err := os.MkdirAll(filepath.Dir(old), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	same := func(string) equiv.Side {
		return equiv.Side{M: m, Ask: func(_ context.Context, in []recording.Input) ([]harness.Answer, error) {
			out := make([]harness.Answer, len(in))
			for i := range out {
				out[i].Result = jsonv.ObjectValue(jsonv.Member{Key: "ok", Value: jsonv.IntValue(1)})
			}
			return out, nil
		}}
	}
	rep, err := Run(context.Background(), Options{ModuleDir: mod, Harness: fakeHarness{}, Hunt: true, side: same})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range rep.Mutants {
		if m.Hunt == nil || m.Hunt.Outcome != HuntNotFound && m.Hunt.Outcome != HuntInconclusive {
			t.Errorf("%+v", m.Hunt)
		}
	}
	if _, err := os.Stat(old); !errors.Is(err, os.ErrNotExist) || rep.HuntInputs != "" || rep.Keep != "" {
		t.Errorf("the inputs of an earlier hunt stay: %v %q", err, rep.HuntInputs)
	}
}

func TestAHuntThatCannotCompareSaysWhyAndIsNotANotFound(t *testing.T) {
	mod := makeModule(t, thresholdPort)
	broken := func(string) equiv.Side {
		return equiv.Side{Ask: func(context.Context, []recording.Input) ([]harness.Answer, error) {
			return nil, errors.New("no such library")
		}}
	}
	rep, err := Run(context.Background(), Options{ModuleDir: mod, Harness: fakeHarness{}, Hunt: true, side: broken})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range rep.Mutants {
		if m.Hunt.Outcome != HuntInconclusive || m.Hunt.Why == "" {
			t.Errorf("%+v", m.Hunt)
		}
	}
}

func TestAHuntRefusesALanguageItCannotReplayAndPlainMutateDoesNotHunt(t *testing.T) {
	mod := makeModule(t, thresholdPort)
	manifest := filepath.Join(mod, core.ManifestFile)
	data, _ := os.ReadFile(manifest)
	if err := os.WriteFile(manifest, []byte(strings.Replace(string(data), `"python"`, `"ruby"`, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(context.Background(), Options{ModuleDir: mod, Harness: fakeHarness{}, Hunt: true}); err == nil || !strings.Contains(err.Error(), "mutate --hunt supports") {
		t.Errorf("%v", err)
	}
	rep, err := Run(context.Background(), Options{ModuleDir: mod, Harness: fakeHarness{}})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range rep.Mutants {
		if m.Hunt != nil {
			t.Errorf("%+v", m)
		}
	}
}
