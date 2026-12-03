package frontdoor

// rust-anything's lift.rs tests of what the lift generates in the front door: the lifted
// routing, and which main.go the lift may replace.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParityLiftedRoutingHasNoKillSwitch(t *testing.T) {
	s := &State{Schema: schema, Name: "tcli", Commands: []string{"words"}, Lifted: true, Module: "tcli", Binary: "tcli",
		Units: []WiredUnit{{Name: "wordcount", Module: "wordcount_go", Path: "../wordcount-go", Commands: []string{"words", "tcli"}, Switch: "GO_ANYTHING_UNIT_WORDCOUNT"}}}
	code := liftedUnitsGo(s)
	pdoorHas(t, code, "\tcase \"words\", \"tcli\":\n\t\treturn wordcount.Run(command, matches), true\n")
	if strings.Contains(code, "GO_ANYTHING_UNIT") || strings.Contains(code, "sentToOriginal") {
		t.Errorf("%s", code)
	}
	for _, main := range []string{liftedCLIMainGo, liftedHTTPMainGo} {
		if strings.Contains(main, "original") {
			t.Errorf("%s", main)
		}
	}
}

// TestParityAFrontDoorMainWithOtherSpacingIsStillGenerated is
// `a_front_door_main_from_before_the_mode_guard_is_still_generated`: go-anything's front doors
// had the mode guard from the start, so the earlier form is not there to accept; what is kept is
// that spacing alone does not make main.go hand-written, and that added code does.
func TestParityAFrontDoorMainWithOtherSpacingIsStillGenerated(t *testing.T) {
	for _, s := range []*State{{Name: "tcli", Module: "tcli"}, {Name: "srv", Module: "srv", Kind: HTTP}} {
		main := GeneratedMain(s)
		if !strings.Contains(main, ModeEnv) && !s.isHTTP() {
			t.Fatalf("the CLI main has no mode guard:\n%s", main)
		}
		if !IsGeneratedMain(main, s) || !IsGeneratedMain(strings.ReplaceAll(main, "\n", "\n\n  "), s) {
			t.Errorf("%s: spacing made main.go hand-written", s.Name)
		}
		if IsGeneratedMain(main+"\nfunc extra() { original.Run(nil) }\n", s) {
			t.Errorf("%s: added code is not the generated main", s.Name)
		}
	}
}

// TestParityTheLiftReplacesARespacedGeneratedMain: LiftApp writes the lifted main.go over one
// that differs from the generated one in spacing only.
func TestParityTheLiftReplacesARespacedGeneratedMain(t *testing.T) {
	appDir := t.TempDir()
	s := &State{Schema: schema, Name: "tcli", Module: "tcli", Binary: "tcli", Units: []WiredUnit{}}
	main := filepath.Join(appDir, "main.go")
	if err := os.WriteFile(main, []byte(strings.ReplaceAll(GeneratedMain(s), "\n", "\n\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := LiftApp(appDir, s); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(main); strings.Contains(string(got), "original") || !strings.Contains(string(got), "lifted by") {
		t.Errorf("%s", got)
	}
}
