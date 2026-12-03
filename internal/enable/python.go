package enable

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable/block"
)

func init() { Switches.Register(core.LangPython, pythonSwitch{}) }

// pythonSwitch rebinds a Python file's top-level functions with `globals().update`.
type pythonSwitch struct{}

func (pythonSwitch) Declared(text, name string) bool {
	return regexp.MustCompile(`(?m)^(async\s+)?def\s+` + regexp.QuoteMeta(name) + `\s*\(`).MatchString(text)
}

func (pythonSwitch) Block(r *resolved, dir, _, _ string, names []string) (string, block.Lang) {
	return pythonBlock(r, dir, names), block.Python
}

// SwitchedOn: only the names in the generated list were switched on. The word `old` also stands
// in the block (`mode == "old"`), so an export of that name must not be read as switched on from
// anywhere else in it.
func (pythonSwitch) SwitchedOn(blk, _, name string) bool {
	names, ok := pythonNameList(blk)
	return ok && strings.Contains(names, strconv.Quote(name))
}

func (pythonSwitch) Probe(ctx context.Context, r *resolved, names []string) (*exec.Cmd, string) {
	pkg := filepath.Join(r.dir, "python")
	args := append([]string{"-I", "-B", "-c", pythonProbe, pkg, codegen.LibName(r.m)}, names...)
	return exec.CommandContext(ctx, python(), args...), codegen.LibName(r.m) + " in " + pkg
}

// pythonNameList is the names listed in a Python block's generated `globals().update(...)`, as
// written there. The whole generated prefix is the marker, so nothing else in the block (the
// package path it joins, say) can be mistaken for the list.
func pythonNameList(blk string) (string, bool) {
	_, after, ok := strings.Cut(blk, "globals().update({name: getattr(native, name) for name in [")
	if !ok {
		return "", false
	}
	list, _, _ := strings.Cut(after, "]")
	return list, true
}

// pythonBlock is the block of a Python file: it puts the port module's folder on the import path
// for the one import, falls back to the original when the module or its library does not load
// (the wrapper loads the library on its first call, so the block asks it to now), and rebinds the
// names in the file's globals.
func pythonBlock(r *resolved, dir string, names []string) string {
	start, end := markers("#", r, dir)
	rel := relative(dir, filepath.Join(r.dir, "python"))
	fun := "_go_anything_" + block.Ident(r.m.ModuleName)
	quoted := make([]string, len(names))
	for i, n := range names {
		quoted[i] = strconv.Quote(n)
	}
	return fmt.Sprintf("%s\n"+
		"def %s():\n"+
		"    import importlib, os, sys\n"+
		"    mode = os.environ.get(\"%s\")\n"+
		"    if mode == \"old\" or os.environ.get(\"%s\") == \"original\":\n"+
		"        return\n"+
		"    at = os.path.normpath(os.path.join(os.path.dirname(os.path.abspath(__file__)), %s))\n"+
		"    sys.path.insert(0, at)\n"+
		"    try:\n"+
		"        native = importlib.import_module(%s)\n"+
		"        load = getattr(native, \"_library\", None)\n"+
		"        if load is not None:\n"+
		"            load()\n"+
		"    except (ImportError, OSError):\n"+
		"        if mode == \"new\":\n"+
		"            raise\n"+
		"        return\n"+
		"    finally:\n"+
		"        sys.path.remove(at)\n"+
		"    globals().update({name: getattr(native, name) for name in [%s]})\n"+
		"\n\n"+
		"%s()\n"+
		"del %s\n"+
		"%s\n",
		start, fun, core.EnvMode, block.KillSwitch(r.m.ModuleName), strconv.Quote(rel), strconv.Quote(codegen.LibName(r.m)),
		strings.Join(quoted, ", "), fun, fun, end)
}

func python() string {
	if _, err := exec.LookPath("python3"); err == nil {
		return "python3"
	}
	return "python"
}

// pythonProbe: argv[1] is the folder with the package, argv[2] its name, the rest the functions
// it must provide.
const pythonProbe = `import importlib, sys
sys.path.insert(0, sys.argv[1])
try:
    m = importlib.import_module(sys.argv[2])
    load = getattr(m, "_library", None)
    if load is not None:
        load()
except (ImportError, OSError) as e:
    print("cannot import " + sys.argv[2] + ": " + str(e), file=sys.stderr)
    sys.exit(4)
missing = [n for n in sys.argv[3:] if not hasattr(m, n)]
if missing:
    print("the module does not provide " + ", ".join(missing), file=sys.stderr)
    sys.exit(5)
`
