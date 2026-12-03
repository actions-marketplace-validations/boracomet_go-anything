package fromtests

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/process"
)

func init() { Capturers.Register(core.LangPython, pythonCapturer{}) }

//go:embed hook_head.py
var pyHookHead string

//go:embed hook_tail.py
var pyHookTail string

// pythonCapturer puts a sitecustomize.py on PYTHONPATH that wraps the unit's functions when
// their module loads; the original's files are not touched.
type pythonCapturer struct{}

func (pythonCapturer) Run(r TestRun) (*os.ProcessState, error) {
	hook := filepath.Join(r.Dir, "hook-"+r.ID)
	if err := os.MkdirAll(hook, 0o755); err != nil {
		return nil, err
	}
	defer os.RemoveAll(hook)
	text, err := pythonHook()
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(hook, "sitecustomize.py"), []byte(text), 0o644); err != nil {
		return nil, err
	}
	want := map[string][]string{}
	for _, e := range r.Manifest.Exports {
		path, err := filepath.Abs(filepath.Join(r.Root, e.File))
		if err != nil {
			return nil, err
		}
		if real, err := filepath.EvalSymlinks(path); err == nil {
			path = real
		}
		want[path] = append(want[path], e.Name)
	}
	funcs, err := json.Marshal(want)
	if err != nil {
		return nil, err
	}
	pythonPath := hook
	if old := os.Getenv("PYTHONPATH"); old != "" {
		pythonPath += string(os.PathListSeparator) + old
	}
	r.Cmd.Env = append(r.Env, "PYTHONPATH="+pythonPath, envFuncs+"="+string(funcs), "PYTHONDONTWRITEBYTECODE=1")
	state, err := process.Status(r.Cmd, process.Tests)
	if err != nil {
		return nil, fmt.Errorf("running `%s`: %w", r.Shown, err)
	}
	return state, nil
}

// pythonHook is the sitecustomize.py that wraps the unit's functions when their module loads,
// with the `enc` of the Python driver.
func pythonHook() (string, error) {
	codec, err := harness.PythonCodec()
	if err != nil {
		return "", err
	}
	return pyHookHead + "\n" + codec + "\n" + limits(pyHookTail, nil), nil
}
