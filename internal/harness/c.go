package harness

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/build"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	clang "github.com/boracomet/go-anything/internal/lang/c"
	"github.com/boracomet/go-anything/internal/mismatch"
)

// C (rust-anything's `harness_c.rs`): the original is compiled into a shared library with `cc`,
// and a Python ctypes driver calls it and the port's C library (build/lib<unit>, which exports the
// original's names and signatures, see codegen/c.go and build/c.go) with the same C signatures. The original runs one fork per
// case, so a case that crashes it (a signal: undefined behavior in C) is recorded as
// `crash: signal N` and the next case goes on. The port runs in the driver's own process: a Go
// runtime does not survive fork without exec; a port that aborts ends the driver, which the
// harness reports for that case and starts again. A call records its result and, in
// `args_after`, what it wrote into its `out` and buffer arguments; C records no printed text.

func init() { Drivers.Register(core.LangC, cDriver{}) }

type cDriver struct{}

func (cDriver) Script() (string, []byte) { return "driver_c.py", []byte(cDriverPy) }

func (cDriver) Env() []string { return nil }

// ErrorsAgree: a C original records no error but a crash, which only a crash agrees with.
func (cDriver) ErrorsAgree(expected, actual jsonv.Value, o mismatch.Options) bool {
	e, _ := expected.Get("error")
	a, _ := actual.Get("error")
	return strings.HasPrefix(e.Str(), "crash") && strings.HasPrefix(a.Str(), "crash")
}

var cDefinesMain = regexp.MustCompile(`(?m)^[ \t]*(?:int|void)[ \t]+main[ \t]*\(`)

// cSignatures writes the C signatures the driver calls with, and the original's sources, into
// the work folder: {"functions": {name: {"params": [{"name","kind","ctype","of"}], "ret"}},
// "sources": [...], "include": [...]}.
func cSignatures(r Run) (string, error) {
	root, err := r.Manifest.OriginalRoot(r.ModuleDir)
	if err != nil {
		return "", err
	}
	protos, err := clang.ProtoMap(root, r.Manifest)
	if err != nil {
		return "", err
	}
	kinds := map[clang.Kind]string{clang.Scalar: "scalar", clang.Str: "str", clang.Bytes: "bytes", clang.Buffer: "buffer", clang.Len: "len", clang.Out: "out"}
	functions := map[string]any{}
	dirs := map[string]bool{root: true}
	for _, e := range r.Manifest.Exports {
		p := protos[e.Name]
		var params []map[string]any
		for _, q := range p.Params {
			s, _ := clang.ScalarOf(q.Scalar)
			params = append(params, map[string]any{"name": q.Name, "kind": kinds[q.Kind], "ctype": s.Ctypes, "of": q.Of})
		}
		ret, _ := clang.ScalarOf(p.Ret)
		functions[e.Name] = map[string]any{"params": params, "ret": ret.Ctypes}
		dirs[filepath.Dir(filepath.Join(root, e.File))] = true
	}
	var sources, include []string
	for d := range dirs {
		include = append(include, d)
		if d == root && !hasExportIn(r.Manifest, root, d) {
			continue
		}
		entries, _ := os.ReadDir(d)
		for _, en := range entries {
			if !strings.HasSuffix(en.Name(), ".c") {
				continue
			}
			path := filepath.Join(d, en.Name())
			src, err := os.ReadFile(path)
			if err != nil || cDefinesMain.Match(src) {
				continue
			}
			sources = append(sources, path)
		}
	}
	sort.Strings(sources)
	sort.Strings(include)
	lib := build.CLibrary(r.ModuleDir, r.Manifest)
	data, err := json.Marshal(map[string]any{"functions": functions, "sources": sources, "include": include,
		"original": filepath.Join(r.ModuleDir, WorkDir, "original.so"), "port": lib})
	if err != nil {
		return "", err
	}
	path := filepath.Join(r.ModuleDir, WorkDir, "c-signatures.json")
	return path, writeAtomic(path, data)
}

func hasExportIn(m *core.Manifest, root, dir string) bool {
	for _, e := range m.Exports {
		if filepath.Dir(filepath.Join(root, e.File)) == dir {
			return true
		}
	}
	return false
}

// cForking refuses a C run on Windows: the driver runs each case of the original in a forked
// process, and Windows has no fork (rust-anything's harness_c `forking`).
func cForking(windows bool) error {
	if windows {
		return fmt.Errorf("recording and diffing a C unit needs Linux or macOS (WSL on Windows): the C driver runs each case in a forked process, and Windows has no fork")
	}
	return nil
}

func (cDriver) Command(r Run) (string, []string) {
	if err := cForking(runtime.GOOS == "windows"); err != nil {
		return "sh", []string{"-c", `printf '%s\n' "$1" >&2; exit 2`, "go-anything", err.Error()}
	}
	sigs, err := cSignatures(r)
	if err != nil {
		return "sh", []string{"-c", `printf '%s\n' "$1" >&2; exit 2`, "go-anything", err.Error()}
	}
	args := append(append([]string(nil), r.Before...), r.Script, r.Inputs, r.Mode, sigs)
	if r.Mode == "bench" {
		args = append(args, r.MinMs)
	}
	return python(), args
}

// cDriverPy runs cases on the original (compiled here, one fork per case) or on the port's
// library, both through ctypes with the same C signatures (docs/wire.md, "The drivers").
const cDriverPy = `"""go-anything's C driver: calls the original C library or the Go port's library through ctypes.
Generated by go-anything; do not edit."""
import ctypes
import json
import math
import os
import subprocess
import sys
import time

BIG = 2 ** 53
OUT = os.fdopen(3, "w", encoding="utf-8")


def emit(line):
    OUT.write(json.dumps(line, ensure_ascii=False) + "\n")
    OUT.flush()


def dec(v):
    if isinstance(v, list):
        return [dec(x) for x in v]
    if isinstance(v, dict) and len(v) == 1:
        (key, inner), = v.items()
        if key in ("$bytes", "$buffer"):
            return bytes(inner)
        if key == "$num":
            return {"NaN": math.nan, "Infinity": math.inf, "-Infinity": -math.inf, "-0": -0.0}[inner]
        if key == "$int":
            return int(inner)
        if key == "$float":
            return float(inner)
        if key == "$undefined":
            return None
        if key == "$utf16":
            return b"".join(u.to_bytes(2, "little") for u in inner).decode("utf-16-le", "surrogatepass")
    return v


def enc(v):
    if v is None or isinstance(v, bool):
        return v
    if isinstance(v, int):
        return v if -BIG <= v <= BIG else {"$int": str(v)}
    if isinstance(v, float):
        if math.isnan(v):
            return {"$num": "NaN"}
        if math.isinf(v):
            return {"$num": "Infinity" if v > 0 else "-Infinity"}
        if v == 0 and math.copysign(1, v) < 0:
            return {"$num": "-0"}
        return {"$float": float.__repr__(v)} if v.is_integer() else v
    if isinstance(v, (bytes, bytearray)):
        return {"$bytes": list(bytes(v))}
    if isinstance(v, str):
        return v
    if isinstance(v, list):
        return [enc(x) for x in v]
    return {"$repr": type(v).__name__, "text": repr(v)}


def ctype(name):
    return None if name == "None" else getattr(ctypes, name)


def as_bytes(v):
    if isinstance(v, (bytes, bytearray)):
        return bytes(v)
    if isinstance(v, str):
        return v.encode("utf-8", "surrogatepass")
    if isinstance(v, list):
        return bytes(v)
    raise TypeError("expected bytes, got %s" % type(v).__name__)


def call(lib, name, sig, args):
    fn = getattr(lib, name)
    fn.restype = ctype(sig["ret"])
    params = sig["params"]
    shown = [i for i, p in enumerate(params) if p["kind"] != "len"]
    values = [dec(a) for a in args]
    cargs = [None] * len(params)
    held = {}
    for k, i in enumerate(shown):
        p = params[i]
        v = values[k] if k < len(values) else None
        kind = p["kind"]
        if kind == "scalar":
            cargs[i] = ctype(p["ctype"])(v)
        elif kind == "str":
            cargs[i] = ctypes.c_char_p(as_bytes(v))
        elif kind in ("bytes", "buffer"):
            data = as_bytes(v)
            buf = ctypes.create_string_buffer(data, len(data))
            cargs[i] = buf
            held[k] = ("buffer", buf)
            cargs[p["of"]] = ctype(params[p["of"]]["ctype"])(len(data))
        elif kind == "out":
            cell = ctype(p["ctype"])(v)
            cargs[i] = ctypes.byref(cell)
            held[k] = ("out", cell)
    before = json.dumps([enc(v) for v in values])
    out = fn(*cargs)
    after = []
    for k, v in enumerate(values):
        h = held.get(k)
        if h and h[0] == "buffer":
            after.append(enc(h[1].raw))
        elif h and h[0] == "out":
            after.append(enc(h[1].value))
        else:
            after.append(enc(v))
    result = {"ok": enc(out)}
    if json.dumps(after) != before:
        result["args_after"] = after
    result["now"] = {"args_after": after, "kwargs_after": {}}
    return result


def run_case(lib, sigs, c):
    sig = sigs.get(c["fn"])
    if sig is None or not hasattr(lib, c["fn"]):
        return {"missing": True}
    try:
        return call(lib, c["fn"], sig, c["args"])
    except (TypeError, ValueError, OverflowError, ctypes.ArgumentError) as e:
        return {"error": "%s: %s" % (type(e).__name__, e), "error_type": type(e).__name__}


def forked(lib, sigs, c):
    """Runs a case in a child process: a signal there is a crash of the original, not of the driver."""
    r, w = os.pipe()
    pid = os.fork()
    if pid == 0:
        os.close(r)
        try:
            data = json.dumps(run_case(lib, sigs, c)).encode()
        except BaseException as e:  # noqa: BLE001
            data = json.dumps({"error": "%s: %s" % (type(e).__name__, e)}).encode()
        while data:
            data = data[os.write(w, data):]
        os._exit(0)
    os.close(w)
    chunks = []
    while True:
        chunk = os.read(r, 65536)
        if not chunk:
            break
        chunks.append(chunk)
    os.close(r)
    _, status = os.waitpid(pid, 0)
    if os.WIFSIGNALED(status) or not chunks:
        sig = os.WTERMSIG(status) if os.WIFSIGNALED(status) else 0
        return {"error": "crash: signal %d" % sig, "error_type": "crash"}
    return json.loads(b"".join(chunks))


def compile_original(conf):
    out = conf["original"]
    tmp = "%s.%d" % (out, os.getpid())
    cmd = [os.environ.get("CC", "cc"), "-shared", "-fPIC", "-O1", "-w", "-o", tmp]
    # -iquote: a project header named like a standard one (ffmpeg's time.h) must not shadow <time.h>.
    for d in conf["include"]:
        cmd += ["-iquote", d]
    cmd += os.environ.get("CFLAGS", "").split()
    cmd += conf["sources"] + ["-lm"]
    done = subprocess.run(cmd, capture_output=True, text=True)
    if done.returncode != 0:
        sys.stderr.write("cc (the original's sources) failed:\n" + done.stderr)
        sys.exit(2)
    os.replace(tmp, out)
    return ctypes.CDLL(out)


def bench(conf, inputs, min_ms):
    original = compile_original(conf)
    port = ctypes.CDLL(conf["port"])
    sigs = conf["functions"]
    by_fn = {}
    for c in inputs["cases"]:
        by_fn.setdefault(c["fn"], []).append(c)
    rows = []
    for name, cases in by_fn.items():
        sig = sigs.get(name)
        if sig is None:
            continue
        timing = {}
        for side, lib in (("original", original), ("go", port)):
            calls, start = 0, time.perf_counter_ns()
            while True:
                for c in cases:
                    try:
                        call(lib, name, sig, c["args"])
                    except Exception:  # noqa: BLE001
                        pass
                    calls += 1
                spent = time.perf_counter_ns() - start
                if spent >= min_ms * 1_000_000:
                    break
            timing[side] = spent / calls
        rows.append({"fn": name, "cases": len(cases), "original_ns": timing["original"], "go_ns": timing["go"],
                     "speedup": timing["original"] / timing["go"] if timing["go"] else 0})
    emit({"rows": rows})


def main():
    inputs_path, side, sigs_path, *rest = sys.argv[1:]
    with open(inputs_path, encoding="utf-8") as f:
        inputs = json.load(f)
    with open(sigs_path, encoding="utf-8") as f:
        conf = json.load(f)
    if side == "bench":
        bench(conf, inputs, int(rest[0]))
        return
    if side == "original":
        lib = compile_original(conf)
    else:
        lib = ctypes.CDLL(conf["port"])
    for index, c in enumerate(inputs["cases"]):
        emit({"start": index})
        result = forked(lib, conf["functions"], c) if side == "original" else run_case(lib, conf["functions"], c)
        result["i"] = index
        emit(result)


if __name__ == "__main__":
    main()
`
