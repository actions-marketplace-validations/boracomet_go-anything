package app

import (
	"os"
	"path/filepath"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/state"
)

// PassingBuild is where a port written by hand keeps the build of its last full `app replay
// --build` that passed, for `gate` to replay when it is given no --build. It is in the module's
// `.go-anything/`, as gate's own last result is: the command may name a path of this machine.
const PassingBuild = ".go-anything/app-replay-build.json"

// SavedBuild is a full `app replay --build` that passed.
type SavedBuild struct {
	// Build is the command line as --build takes it.
	Build string `json:"build"`
	// Port and TimeoutSecs are what the replay was given besides, when it was.
	Port        int     `json:"port,omitempty"`
	TimeoutSecs *uint64 `json:"timeout_secs,omitempty"`
	Passed      int     `json:"passed"`
	Total       int     `json:"total"`
	At          string  `json:"at"`
}

// PortModule is the Go module at go/ of a port written by hand and checked against the app's
// recorded cases (rust-anything's `port_crate`): go/go.mod next to go/app-cases, with no
// go-anything.json from `bridge` in it and no front door at go/app. "" when the repository is not
// one.
func PortModule(repo string) string {
	repo, err := filepath.Abs(repo)
	if err != nil {
		return ""
	}
	module := filepath.Join(repo, core.GoDir)
	cases, err := os.Stat(filepath.Join(repo, filepath.FromSlash(CasesDir)))
	if err != nil || !cases.IsDir() || IsNewApp(repo) {
		return ""
	}
	if mod, err := os.Stat(filepath.Join(module, "go.mod")); err != nil || !mod.Mode().IsRegular() {
		return ""
	}
	for _, other := range []string{core.ManifestFile, "app/" + core.ManifestFile} {
		if _, err := os.Lstat(filepath.Join(module, filepath.FromSlash(other))); err == nil {
			return ""
		}
	}
	return module
}

// SavePassingBuild saves the build of a full replay that passed every case, when the repository
// is a port written by hand (PortModule). It says where, or "" when nothing was saved.
func SavePassingBuild(opts ReplayOptions, out *ReplayOutcome) string {
	build := opts.Build
	if build == "" && len(opts.Command) > 0 {
		build = shellLine(opts.Command)
	}
	if build == "" || opts.Case != "" || out.Selection != nil || len(out.Failures) > 0 || out.Passed == 0 {
		return ""
	}
	module := PortModule(opts.Repo)
	if module == "" {
		return ""
	}
	KeepStateOutOfGit(module)
	state.Save(module, PassingBuild, SavedBuild{Build: build, Port: opts.Port, TimeoutSecs: opts.TimeoutSecs,
		Passed: out.Passed, Total: out.Total, At: state.Now()})
	path := filepath.Join(module, filepath.FromSlash(PassingBuild))
	if _, err := os.Stat(path); err != nil {
		return ""
	}
	return path
}

// ReadPassingBuild is the build SavePassingBuild saved for the module, or nil.
func ReadPassingBuild(module string) *SavedBuild {
	var saved SavedBuild
	if !state.Load(module, PassingBuild, &saved) || saved.Build == "" {
		return nil
	}
	return &saved
}

// KeepStateOutOfGit makes `.go-anything/` of a module written by hand ignore itself: `bridge`
// writes a .gitignore for the modules it makes, and nobody writes one here. Committed, the state
// would make every fresh clone look like the machine it was written on. A folder that has its own
// is left alone, and one that cannot be written is only a missing convenience.
func KeepStateOutOfGit(module string) {
	dir := filepath.Join(module, ".go-anything")
	file := filepath.Join(dir, ".gitignore")
	if _, err := os.Lstat(file); err == nil {
		return
	}
	if os.MkdirAll(dir, 0o755) == nil {
		_ = os.WriteFile(file, []byte("*\n"), 0o644)
	}
}
