package harness

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/mismatch"
	"github.com/boracomet/go-anything/internal/pin"
)

func init() { Drivers.Register(core.LangPython, pythonDriver{}) }

//go:embed driver.py
var driverPy []byte

//go:embed coverage_py.py
var coveragePy []byte

// pythonDriver runs driver.py with python3, importing the original, or the port's package
// python/<name> (ctypes).
type pythonDriver struct{}

func (pythonDriver) Script() (string, []byte) {
	return "driver.py", bytes.Replace(driverPy, []byte("# "+pin.DriverMarker+"\n"), []byte(pin.DriverCode(core.LangPython)), 1)
}

func (pythonDriver) Command(r Run) (string, []string) {
	args := append(append([]string(nil), r.Before...), r.Script, r.Inputs, r.Mode)
	switch r.Mode {
	case "port":
		args = append(args, filepath.Join(r.ModuleDir, "python"), codegen.LibName(r.Manifest))
	case "bench":
		args = append(args, filepath.Join(r.ModuleDir, "python"), codegen.LibName(r.Manifest), r.MinMs)
	}
	return python(), args
}

func (pythonDriver) Env() []string {
	return []string{"PYTHONHASHSEED=0", "PYTHONDONTWRITEBYTECODE=1", "PYTHONUTF8=1"}
}

// ErrorsAgree: the same class (and message with --messages), or the bindings refusing an
// argument of the wrong type, which agrees with any error of the original handed the same value
// (rust-anything's rule for PyO3).
func (pythonDriver) ErrorsAgree(expected, actual jsonv.Value, o mismatch.Options) bool {
	eText, _ := expected.Get("error")
	aText, _ := actual.Get("error")
	if strings.HasPrefix(aText.Str(), "TypeError: argument '") {
		return true
	}
	if o.Messages {
		return eText.Str() == aText.Str()
	}
	return mismatch.ErrorClass(expected) == mismatch.ErrorClass(actual)
}

// CoverageRun runs the driver under coverage_py.py, a line tracer (`sys.monitoring` or
// `sys.settrace`) that writes one report per process into dir.
func (pythonDriver) CoverageRun(work, dir string, files []string) (extras, error) {
	list, err := json.Marshal(files)
	if err != nil {
		return extras{}, err
	}
	listFile := filepath.Join(work, "coverage-sources.json")
	wrapper := filepath.Join(work, "coverage_py.py")
	if err := writeAtomic(listFile, list); err != nil {
		return extras{}, err
	}
	if err := writeAtomic(wrapper, coveragePy); err != nil {
		return extras{}, err
	}
	return extras{before: []string{wrapper}, env: []string{"GO_ANYTHING_COVERAGE=" + dir, "GO_ANYTHING_COVERAGE_FILES=" + listFile}}, nil
}

func (pythonDriver) CoverageReport(dir, root string, _ []string) *core.Coverage {
	return pythonCoverage(dir, root)
}

func python() string {
	if _, err := exec.LookPath("python3"); err == nil {
		return "python3"
	}
	return "python"
}

// pythonCoverage merges the reports the Python wrapper wrote, one per driver process
// (`python-<pid>.json`: for each file, the lines that hold code and the ones that ran). A line
// counts as reached when any run reached it.
func pythonCoverage(dir, root string) *core.Coverage {
	type fileLines struct{ lines, reached, block map[int]bool }
	merged := map[string]*fileLines{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), "python-") || strings.HasSuffix(e.Name(), ".tmp") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		var report map[string]struct {
			Lines   []int `json:"lines"`
			Reached []int `json:"reached"`
		}
		if json.Unmarshal(data, &report) != nil {
			continue
		}
		for path, f := range report {
			name := relativeTo(root, path)
			fl := merged[name]
			if fl == nil {
				fl = &fileLines{lines: map[int]bool{}, reached: map[int]bool{}, block: blockLinesOf(path)}
				merged[name] = fl
			}
			for _, n := range f.Lines {
				if !fl.block[n] {
					fl.lines[n] = true
				}
			}
			for _, n := range f.Reached {
				fl.reached[n] = true
			}
		}
	}
	var out core.Coverage
	for name, fl := range merged {
		fc := core.FileCoverage{File: name, Lines: len(fl.lines)}
		var missed []int
		for n := range fl.lines {
			if fl.reached[n] {
				fc.Reached++
			} else {
				missed = append(missed, n)
			}
		}
		fc.Missed = core.Spans(missed)
		out.Lines += fc.Lines
		out.Reached += fc.Reached
		out.Files = append(out.Files, fc)
	}
	return finish(&out)
}
