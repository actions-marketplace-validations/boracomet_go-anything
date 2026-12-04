package gate

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
)

// appDir is the front door's folder in the repository (internal/frontdoor's AppDir, which imports
// this package).
const appDir = core.GoDir + "/app"

// liftedInto is the name of the app a port module was lifted into by `app lift`, or "" when it
// was not (rust-anything's `lifted_into`): go/app/go-anything.json says lifted and lists the
// module as one of its units.
func liftedInto(moduleDir string) string {
	repo := filepath.Dir(filepath.Dir(moduleDir))
	app := filepath.Join(repo, filepath.FromSlash(appDir))
	data, err := os.ReadFile(filepath.Join(app, core.ManifestFile))
	if err != nil {
		return ""
	}
	var state struct {
		Name   string `json:"name"`
		Lifted bool   `json:"lifted"`
		Units  []struct {
			Path string `json:"path"`
		} `json:"units"`
	}
	if json.Unmarshal(data, &state) != nil || !state.Lifted {
		return ""
	}
	for _, u := range state.Units {
		if u.Path != "" && filepath.Clean(filepath.Join(app, filepath.FromSlash(u.Path))) == filepath.Clean(moduleDir) {
			return state.Name
		}
	}
	return ""
}

// liftedProblems are why the lifted flag is not believed (rust-anything's `lifted_problems`):
// the flag is a file anyone can edit, so it holds only while the app has no way back to the
// original: no go/app/original package, and no unit file that hands cases to it.
func liftedProblems(moduleDir string) []string {
	repo := filepath.Dir(filepath.Dir(moduleDir))
	app := filepath.Join(repo, filepath.FromSlash(appDir))
	var problems []string
	if _, err := os.Stat(filepath.Join(app, "original")); err == nil {
		problems = append(problems, appDir+"/original still exists, so the app can still run the original: it is not lifted")
	}
	entries, _ := os.ReadDir(filepath.Join(app, "units"))
	for _, e := range entries {
		text, err := os.ReadFile(filepath.Join(app, "units", e.Name()))
		if err == nil && strings.Contains(string(text), "original.") {
			problems = append(problems, appDir+"/units/"+e.Name()+" still hands cases to the original (`original.`): it is not lifted")
		}
	}
	return problems
}

// liftedCheck is the verdict on a lifted unit: what ran, and that its behavior is the app's
// replay to check.
func liftedCheck(moduleDir, app string, ran []Check) Check {
	if problems := liftedProblems(moduleDir); len(problems) > 0 {
		return Check{Name: "lifted", Status: Fail, Detail: strings.Join(problems, "\n"),
			Fix: fmt.Sprintf("run `%s app lift` again, or wire the unit back with `%s app wire`", core.Name, core.Name)}
	}
	var names []string
	for _, c := range ran {
		names = append(names, c.Name)
	}
	return pass("lifted", fmt.Sprintf("lifted into %s (%s): its bindings are gone, so `build`, `api` and `behavior` did not run here. "+
		"Ran: %s. What it does is checked by `%s app replay` on the app's recorded cases, which gate does not run",
		appDir, app, strings.Join(names, ", "), core.Name))
}
