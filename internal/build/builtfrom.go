package build

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/boracomet/go-anything/internal/builtfrom"
	"github.com/boracomet/go-anything/internal/core"
)

// wasmEnv is what a WASI module is built with: -buildmode=c-shared on wasip1 exports _initialize
// and the //go:wasmexport functions of main_wasip1.go; cgo is off, so main.go is left out.
var wasmEnv = []string{"GOOS=wasip1", "GOARCH=wasm", "CGO_ENABLED=0"}

func envOf(m *core.Manifest) []string {
	if m.Kind == core.BridgeWasm {
		return wasmEnv
	}
	return nil
}

// libraries are the paths of the libraries a build leaves and a replay loads.
func libraries(moduleDir string, m *core.Manifest) []string {
	libs := []string{Library(moduleDir, m)}
	if m.Language == core.LangC {
		libs = append(libs, CLibrary(moduleDir, m))
	}
	return libs
}

func digests(files []string) (map[string]string, error) {
	out := map[string]string{}
	for _, f := range files {
		sum, err := builtfrom.Digest(f)
		if err != nil {
			return nil, err
		}
		out[filepath.Base(f)] = sum
	}
	return out, nil
}

// RequireCurrent refuses a library that is not recorded as built from the port's sources as they
// are now: replaying it would test another port, and shipping it would ship one. A module with no
// library is left to the caller's own check.
func RequireCurrent(moduleDir string, m *core.Manifest) error {
	lib := Library(moduleDir, m)
	if _, err := os.Stat(lib); err != nil {
		return nil
	}
	libs := libraries(moduleDir, m)
	sums, err := digests(libs)
	if err != nil {
		return fmt.Errorf("no built library in %s (run `%s build %s` first): %w", filepath.Join(moduleDir, Dir), core.Name, moduleDir, err)
	}
	why, err := builtfrom.Stale(moduleDir, builtfrom.Host, envOf(m), sums)
	if err != nil {
		return err
	}
	if why == "" {
		return nil
	}
	return fmt.Errorf("%s %s, so this would not test the current port; run `%s build %s` first", lib, why, core.Name, moduleDir)
}

// Record records the library in place as built from the sources as they are now, for a caller that
// put it there itself: a stand-in for the library, in a test or in a package's own check.
func Record(moduleDir string) error {
	m, err := core.ReadManifest(moduleDir)
	if err != nil {
		return err
	}
	sums, err := digests([]string{Library(moduleDir, m)})
	if err != nil {
		return err
	}
	if m.Language == core.LangC {
		if sum, err := builtfrom.Digest(CLibrary(moduleDir, m)); err == nil {
			sums[filepath.Base(CLibrary(moduleDir, m))] = sum
		}
	}
	return builtfrom.Record(moduleDir, builtfrom.Host, envOf(m), sums)
}
