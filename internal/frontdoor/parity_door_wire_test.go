package frontdoor

// rust-anything's front_door.rs tests of `app wire`: the lock one wire (or lift) holds at a
// time, wires running at once, two modules that would share a unit's name, and what a wire
// rewrites (helper files beside the glue survive).

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/boracomet/go-anything/internal/core"
)

// pdoorWireRepo is a CLI front door with the given commands and, under go/, port modules of the
// given folders (module path: pdoorModule of the folder), each with its manifest.
func pdoorWireRepo(t *testing.T, commands []string, modules ...string) string {
	t.Helper()
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	appDir := AppDirOf(repo)
	if err := os.MkdirAll(filepath.Join(appDir, "units"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := &State{Schema: schema, Name: "tcli", Commands: commands, Units: []WiredUnit{}, Module: "tcli", Binary: "tcli"}
	if err := s.save(repo); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "go.mod"), []byte("module tcli\n\ngo 1.25\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, m := range modules {
		dir := filepath.Join(repo, core.GoDir, m)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		mod := pdoorModule(m)
		if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module "+mod+"\n\ngo 1.25\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, core.ManifestFile), []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return repo
}

// pdoorModule is the module path of a port module's folder, as bridge names it: `x-go` is
// `x_go`; any other folder name is its own module path.
func pdoorModule(folder string) string {
	if base, ok := strings.CutSuffix(folder, core.ModuleSuffix); ok {
		return base + "_go"
	}
	return folder
}

func pdoorWireOne(repo, unit, command string) (*WireOutcome, error) {
	return Wire(WireOptions{Repo: repo, Unit: unit, Commands: []string{command}, SkipGate: true})
}

// pdoorBlocksWhileLocked says f did not finish while the repository's lock was held, and lets
// it finish once the lock is released.
func pdoorBlocksWhileLocked(t *testing.T, repo string, f func()) bool {
	t.Helper()
	unlock, err := Lock(repo)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		f()
		close(done)
	}()
	blocked := true
	select {
	case <-done:
		blocked = false
	case <-time.After(150 * time.Millisecond):
	}
	unlock()
	<-done
	return blocked
}

func TestParityAWireBeforeTheFrontDoorExistsStillWaitsForTheLock(t *testing.T) {
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !pdoorBlocksWhileLocked(t, repo, func() { _, _ = Wire(WireOptions{Repo: repo, Unit: "u-go", SkipGate: true}) }) {
		t.Fatal("the wire did not wait")
	}
}

// TestParityTheWireLockSurvivesACleanedBuildFolder: the lock is not in go/app/bin, the folder a
// clean removes.
func TestParityTheWireLockSurvivesACleanedBuildFolder(t *testing.T) {
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(AppDirOf(repo), binDir)
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	blocked := pdoorBlocksWhileLocked(t, repo, func() {
		_ = os.RemoveAll(bin)
		if unlock, err := Lock(repo); err == nil {
			unlock()
		}
	})
	if !blocked {
		t.Fatal("a second wire took the lock")
	}
}

func TestParityWiresRunningAtOnceAllLand(t *testing.T) {
	modules := []string{"u0-go", "u1-go", "u2-go", "u3-go", "u4-go", "u5-go"}
	commands := []string{"c0", "c1", "c2", "c3", "c4", "c5"}
	repo := pdoorWireRepo(t, commands, modules...)
	var wg sync.WaitGroup
	errs := make([]error, len(modules))
	for i := range modules {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = pdoorWireOne(repo, modules[i], commands[i])
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("%s: %v", modules[i], err)
		}
	}
	s, err := LoadState(repo)
	if err != nil {
		t.Fatal(err)
	}
	var wired []string
	for _, u := range s.Units {
		wired = append(wired, u.Module)
	}
	slices.Sort(wired)
	if want := []string{"u0_go", "u1_go", "u2_go", "u3_go", "u4_go", "u5_go"}; !slices.Equal(wired, want) {
		t.Fatalf("%v", wired)
	}
	gomod, _ := os.ReadFile(filepath.Join(AppDirOf(repo), "go.mod"))
	units, _ := os.ReadFile(filepath.Join(AppDirOf(repo), "units", "units.go"))
	for _, m := range wired {
		if !strings.Contains(string(gomod), "replace "+m+" => ../"+strings.ReplaceAll(m, "_", "-")) {
			t.Errorf("%s missing from\n%s", m, gomod)
		}
		if pkg := `"tcli/units/` + strings.TrimSuffix(m, "_go") + `"`; !strings.Contains(string(units), pkg) {
			t.Errorf("%s missing from\n%s", pkg, units)
		}
	}
}

func TestParityTwoModulesThatWouldShareAUnitNameAreRefused(t *testing.T) {
	for _, pair := range [][2]string{{"x", "x-go"}, {"foo-bar", "foo_bar"}} {
		first, second := pair[0], pair[1]
		repo := pdoorWireRepo(t, []string{"a", "b"}, first, second)
		if _, err := pdoorWireOne(repo, first, "a"); err != nil {
			t.Fatal(err)
		}
		_, err := pdoorWireOne(repo, second, "b")
		if err == nil || !strings.Contains(err.Error(), "rename one of the two modules") {
			t.Errorf("%s: %v", second, err)
		}
		s, err := LoadState(repo)
		if err != nil {
			t.Fatal(err)
		}
		if len(s.Units) != 1 || s.Units[0].Module != pdoorModule(first) {
			t.Errorf("%+v", s.Units)
		}
	}
}

// TestParityHelperFilesBesideTheGlueSurviveARewriteOfUnitsGo is
// `helper_modules_beside_the_glue_survive_a_rewrite_of_units_mod`: Go declares no modules, so
// what must survive is a helper file in units/ and one in a unit's glue package, through the
// next wire's rewrite of units/units.go; the glue itself is written once.
func TestParityHelperFilesBesideTheGlueSurviveARewriteOfUnitsGo(t *testing.T) {
	repo := pdoorWireRepo(t, []string{"a", "b"}, "alpha-go", "beta-go")
	first, err := pdoorWireOne(repo, "alpha-go", "a")
	if err != nil {
		t.Fatal(err)
	}
	units := filepath.Join(AppDirOf(repo), "units")
	helpers := map[string]string{
		filepath.Join(units, "helper.go"):          "package units\n\nfunc helper() {}\n",
		filepath.Join(units, "alpha", "shared.go"): "package alpha\n\nfunc shared() {}\n",
		first.Glue: "package alpha\n\n// Written by hand.\n",
	}
	for path, text := range helpers {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pdoorWireOne(repo, "beta-go", "b"); err != nil {
		t.Fatal(err)
	}
	if _, err := Wire(WireOptions{Repo: repo, Unit: "alpha-go", SkipGate: true}); err != nil {
		t.Fatal(err)
	}
	for path, text := range helpers {
		if got, err := os.ReadFile(path); err != nil || string(got) != text {
			t.Errorf("%s: %q %v", path, got, err)
		}
	}
	code, _ := os.ReadFile(filepath.Join(units, "units.go"))
	if strings.Count(string(code), `"tcli/units/alpha"`) != 1 || !strings.Contains(string(code), `"tcli/units/beta"`) {
		t.Errorf("%s", code)
	}
}
