package cli

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable/enabletest"
)

// switchRun executes the command line and returns what it printed and the error it ended with.
func switchRun(args ...string) (string, error) {
	root := NewRoot()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), err
}

// The commands as a person types them, on a real port of each language.
func TestEnableDisableAndShadowOnTheCommandLine(t *testing.T) {
	defer enabletest.Cleanup()
	for _, lang := range []core.Lang{core.LangPython, core.LangTS} {
		t.Run(string(lang), func(t *testing.T) {
			u := enabletest.New(t, lang)
			before := u.Read()

			// One recorded case differs, so the unit does not go on.
			out, err := switchRun("enable", u.Module)
			if err == nil || !strings.Contains(err.Error(), "recorded cases match") {
				t.Fatalf("enable: %v\n%s", err, out)
			}
			if u.Read() != before {
				t.Fatal("a refused enable edited the file")
			}

			out, err = switchRun("enable", u.Module, "--only", u.Match+","+u.Mutate)
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			for _, want := range []string{"comparison: exact", "On: ", " in Go", u.File, "- side: not selected (--only), kept in the original",
				"GO_ANYTHING_UNIT_UTIL=original (or GO_ANYTHING_MODE=old) runs the original for one run;", "go-anything disable " + u.Module} {
				if !strings.Contains(out, want) {
					t.Errorf("enable printed no %q:\n%s", want, out)
				}
			}

			out, err = switchRun("enable", u.Module, "--only", u.Match+","+u.Mutate)
			if err != nil || !strings.Contains(out, "util-go was already on; nothing changed") || strings.Contains(out, "On: ") {
				t.Fatalf("enabling twice: %v\n%s", err, out)
			}

			out, err = switchRun("disable", u.Module, "--json")
			if err != nil || !strings.Contains(out, `"on": false`) || !strings.Contains(out, `"schema": "go-anything/disable@1"`) {
				t.Fatalf("disable --json: %v\n%s", err, out)
			}
			if u.Read() != before {
				t.Fatal("disable did not give the file back byte for byte")
			}
			out, err = switchRun("disable", u.Module)
			if err != nil || !strings.Contains(out, "util-go was not on; nothing changed") {
				t.Fatalf("disabling twice: %v\n%s", err, out)
			}

			if out, err = switchRun("enable", u.Module, "--force"); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			log, err := switchRun("log", u.Repo)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"enable  go/util-go  switched on (it was already on)", "switched on, FORCED", "note: FORCED past a failing diff", "disable  go/util-go  switched off"} {
				if !strings.Contains(log, want) {
					t.Errorf("`log` lacks %q:\n%s", want, log)
				}
			}
			if _, err := switchRun("disable", u.Module); err != nil {
				t.Fatal(err)
			}

			out, err = switchRun("shadow", u.Module)
			if err != nil || !strings.Contains(out, "Wrote "+filepath.Join(u.Module, "shadow")) || !strings.Contains(out, "GO_ANYTHING_MODE=new") {
				t.Fatalf("shadow: %v\n%s", err, out)
			}
			if _, err := switchRun("shadow", u.Module); err == nil || !strings.Contains(err.Error(), "exists; remove it first or pass --out") {
				t.Fatalf("a second shadow: %v", err)
			}
		})
	}
}
