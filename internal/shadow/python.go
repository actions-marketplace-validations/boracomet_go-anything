package shadow

import (
	_ "embed"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable/block"
	"github.com/boracomet/go-anything/internal/harness"
)

func init() { Shadowers.Register(core.LangPython, pythonShadower{}) }

//go:embed python.py.tmpl
var pythonTemplate string

// pythonShadower writes <module>/shadow/<name>_shadow.py.
type pythonShadower struct{}

func (pythonShadower) File(stem string) string {
	return strings.ReplaceAll(stem, "-", "_") + "_shadow.py"
}

func (pythonShadower) Code(dir, root string, m *core.Manifest, shadowDir string) (string, error) {
	return pythonShadow(dir, root, m, shadowDir)
}

func (pythonShadower) codeWith(dir, root string, m *core.Manifest, shadowDir string, r resolved) (string, error) {
	return pythonShadowWith(dir, root, m, shadowDir, r)
}

func pythonShadow(dir, root string, m *core.Manifest, shadowDir string) (string, error) {
	return pythonShadowWith(dir, root, m, shadowDir, resolved{})
}

func pythonShadowWith(dir, root string, m *core.Manifest, shadowDir string, limits resolved) (string, error) {
	codec, err := harness.PythonCodec()
	if err != nil {
		return "", err
	}
	files := sources(m)
	var paths []string
	for _, f := range files {
		paths = append(paths, "os.path.join(_HERE, "+strconv.Quote(relative(shadowDir, filepath.Join(root, filepath.FromSlash(f))))+")")
	}
	set := "set()"
	if names := effectful(m); len(names) > 0 {
		set = "{" + strings.Join(quoteAll(names, strconv.Quote), ", ") + "}"
	}
	sample, until, side := limits.python()
	code := fill(pythonTemplate, map[string]string{
		"SAMPLE":       sample,
		"UNTIL":        until,
		"SIDE_EFFECTS": side,
		"MODE":         `"old" if os.environ.get("` + block.KillSwitch(m.ModuleName) + `") == "original" else os.environ.get("` + core.EnvMode + `", "shadow")`,
		"SOURCES":      strings.Join(paths, ", "),
		"PACKAGE_DIR":  strconv.Quote(relative(shadowDir, filepath.Join(dir, "python"))),
		"CODEC":        strings.TrimRight(codec, "\n"),
		"LIB":          strconv.Quote(codegen.LibName(m)),
		"EFFECTFUL":    set,
	})
	var b strings.Builder
	b.WriteString(code)
	for _, e := range m.Exports {
		fmt.Fprintf(&b, "\n\ndef %s(*args, **kwargs):\n    return _call(%d, %s, args, kwargs)\n", e.Name, indexOf(files, e.File), strconv.Quote(e.Name))
	}
	for _, c := range m.Classes {
		pythonClass(&b, c, indexOf(files, c.File))
	}
	for _, k := range m.Kept {
		fmt.Fprintf(&b, "\n\n# Stays in Python (%s).\n%s = _legacy[%d].%s\n", oneLine(k.Reason), k.Name, indexOf(files, k.File), k.Name)
	}
	return b.String(), nil
}

// pythonClass is a ported class in the shadow: each object holds an instance of the original and
// one of the port, callers get the original's results, and a constructor the port refuses or a
// method that answers differently is reported (rust-anything's shadow.rs, `python_shadow`).
func pythonClass(b *strings.Builder, c core.Class, module int) {
	name, quoted := c.Name, strconv.Quote(c.Name)
	fmt.Fprintf(b, `

class %[1]s:
    """A Python instance and a Go instance side by side; callers get the Python results."""

    def __init__(self, *args, **kwargs):
        self._legacy = None
        self._native = None
        if _MODE == "new" and _native is not None:
            self._native = _native.%[1]s(*args, **kwargs)
            return
        snapshot = _snapshot(kwargs)
        self._legacy = getattr(_legacy[%[2]d], %[3]s)(*args, **kwargs)
        if _native is None or _MODE == "old" or not _compared(%[3]s):
            return
        try:
            self._native = _native.%[1]s(*args, **kwargs)
        except (KeyboardInterrupt, SystemExit):
            raise
        except BaseException as e:  # noqa: BLE001
            stats["mismatches"] += 1
            _report(_entry(%[4]s, list(args), snapshot, {"ok": True}, {"error": error_text(e)}))

    def _call(self, method, args, kwargs):
        if self._legacy is None:
            return getattr(self._native, method)(*args, **kwargs)
        if self._native is None or not _compared(%[3]s, f"%[1]s.{method}"):
            return getattr(self._legacy, method)(*args, **kwargs)
        snapshot = _snapshot(kwargs)
        try:
            expected = getattr(self._legacy, method)(*args, **kwargs)
        except (KeyboardInterrupt, SystemExit):
            raise
        except BaseException as e:  # noqa: BLE001
            _check(f"%[1]s.{method}", list(args), snapshot, None, lambda: getattr(self._native, method)(*args, **kwargs), e)
            raise
        _check(f"%[1]s.{method}", list(args), snapshot, expected, lambda: getattr(self._native, method)(*args, **kwargs))
        return expected
`, name, module, quoted, strconv.Quote(name+" constructor"))
	for _, m := range c.Methods {
		fmt.Fprintf(b, "\n    def %s(self, *args, **kwargs):\n        return self._call(%s, args, kwargs)\n", m.Name, strconv.Quote(m.Name))
	}
}
