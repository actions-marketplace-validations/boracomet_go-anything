package codegen

import (
	"fmt"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
)

// The Python side of the binary wire: per wired function, an encoder of its arguments (None
// when one does not have the declared type, and then the call goes through the JSON wire) and a
// decoder of its result; and per batch, its class.

// pyLines is Python source under construction, one statement per line, indented by depth.
type pyLines struct {
	b     strings.Builder
	fresh int
}

func (l *pyLines) line(depth int, format string, a ...any) {
	l.b.WriteString(strings.Repeat("    ", depth))
	fmt.Fprintf(&l.b, format, a...)
	l.b.WriteByte('\n')
}

func (l *pyLines) name(prefix string) string {
	l.fresh++
	return fmt.Sprintf("%s%d", prefix, l.fresh)
}

// enc writes statements appending x, of type t, to the bytearray o; they `return None` when x
// does not have the type, as rust-anything's `js_enc` returns false.
func (l *pyLines) enc(depth int, x string, t Type) {
	switch t.Kind {
	case Str:
		e := l.name("e")
		l.line(depth, "if type(%s) is not str:", x)
		l.line(depth+1, "return None")
		l.line(depth, "%s = %s.encode()", e, x)
		l.line(depth, "o += _I(len(%s))", e)
		l.line(depth, "o += %s", e)
	case Path:
		e := l.name("e")
		l.line(depth, "if type(%s) is str:", x)
		l.line(depth+1, "%s = %s.encode()", e, x)
		l.line(depth, "elif isinstance(%s, _os.PathLike):", x)
		// The name's bytes as the file system has them: one that is not UTF-8 keeps them.
		l.line(depth+1, "%s = _os.fsencode(%s)", e, x)
		l.line(depth, "else:")
		l.line(depth+1, "return None")
		l.line(depth, "o += _I(len(%s))", e)
		l.line(depth, "o += %s", e)
	case Float:
		l.line(depth, "if type(%s) is not float and type(%s) is not int:", x, x)
		l.line(depth+1, "return None")
		l.line(depth, "o += _D(%s)", x)
	case Int:
		l.line(depth, "if type(%s) is not int:", x)
		l.line(depth+1, "return None")
		l.line(depth, "o += _Q(%s)", x)
	case Bool:
		l.line(depth, "if type(%s) is not bool:", x)
		l.line(depth+1, "return None")
		l.line(depth, "o.append(1 if %s else 0)", x)
	case Bytes:
		e := l.name("e")
		l.line(depth, "if not isinstance(%s, (bytes, bytearray, memoryview)):", x)
		l.line(depth+1, "return None")
		l.line(depth, "%s = bytes(%s)", e, x)
		l.line(depth, "o += _I(len(%s))", e)
		l.line(depth, "o += %s", e)
	case Slice:
		v := l.name("x")
		l.line(depth, "if type(%s) is not list and type(%s) is not tuple:", x, x)
		l.line(depth+1, "return None")
		l.line(depth, "o += _I(len(%s))", x)
		l.line(depth, "for %s in %s:", v, x)
		l.enc(depth+1, v, *t.Elem)
	case Opt:
		if t.Elem.Kind == JSON {
			l.line(depth, "_wdyn(o, %s)", x)
			return
		}
		l.line(depth, "if %s is None or %s is _MISSING:", x, x)
		l.line(depth+1, "o.append(0)")
		l.line(depth, "else:")
		l.line(depth+1, "o.append(1)")
		l.enc(depth+1, x, *t.Elem)
	default:
		l.line(depth, "_wdyn(o, %s)", x)
	}
}

// dec writes statements reading a value of t from the bytes b at position p into v; a dict
// that may be a marker is noted in seen, and the result then goes through _dec, as the JSON
// wire's result always does.
func (l *pyLines) dec(depth int, v string, t Type) {
	switch t.Kind {
	case Str:
		n := l.name("n")
		l.line(depth, "%s = _uI(b, p)[0]", n)
		l.line(depth, "%s = b[p + 4:p + 4 + %s].decode()", v, n)
		l.line(depth, "p += 4 + %s", n)
	case Path:
		n := l.name("n")
		l.line(depth, "%s = _uI(b, p)[0]", n)
		l.line(depth, "import pathlib")
		l.line(depth, "%s = pathlib.Path(_os.fsdecode(bytes(b[p + 4:p + 4 + %s])))", v, n)
		l.line(depth, "p += 4 + %s", n)
	case Float:
		l.line(depth, "%s = _uD(b, p)[0]", v)
		l.line(depth, "p += 8")
	case Int:
		l.line(depth, "%s = _uQ(b, p)[0]", v)
		l.line(depth, "p += 8")
	case Bool:
		l.line(depth, "%s = b[p] != 0", v)
		l.line(depth, "p += 1")
	case Bytes:
		n := l.name("n")
		l.line(depth, "%s = _uI(b, p)[0]", n)
		l.line(depth, "%s = b[p + 4:p + 4 + %s]", v, n)
		l.line(depth, "p += 4 + %s", n)
	case Slice:
		x := l.name("v")
		l.line(depth, "%s = []", v)
		l.line(depth, "p += 4")
		l.line(depth, "for _ in range(_uI(b, p - 4)[0]):")
		l.dec(depth+1, x, *t.Elem)
		l.line(depth+1, "%s.append(%s)", v, x)
	case Opt:
		if t.Elem.Kind == JSON {
			l.line(depth, "%s, p = _rdyn(b, p, seen)", v)
			return
		}
		l.line(depth, "p += 1")
		l.line(depth, "if b[p - 1] == 0:")
		l.line(depth+1, "%s = None", v)
		l.line(depth, "else:")
		l.dec(depth+1, v, *t.Elem)
	case Map:
		k, x := l.name("k"), l.name("v")
		l.line(depth, "%s = {}", v)
		l.line(depth, "p += 4")
		l.line(depth, "for _ in range(_uI(b, p - 4)[0]):")
		l.dec(depth+1, k, Type{Kind: Str})
		l.dec(depth+1, x, *t.Elem)
		l.line(depth+1, "%s[%s] = %s", v, k, x)
		l.line(depth, "if len(%s) == 1 and next(iter(%s)).startswith(\"$\"):", v, v)
		l.line(depth+1, "seen.append(1)")
	default:
		l.line(depth, "%s, p = _rdyn(b, p, seen)", v)
	}
}

// pyWired writes the encoder and the decoder of a wired function, and returns the body of its
// wrapper.
func pyWired(b *strings.Builder, f Func, index int, args string) string {
	var l pyLines
	var params []string
	for i := range f.Params {
		params = append(params, fmt.Sprintf("a%d", i))
	}
	l.line(0, "")
	l.line(0, "")
	l.line(0, "def _w_%s(%s):", f.GoName, strings.Join(params, ", "))
	l.line(1, "o = bytearray()")
	for i, p := range f.Params {
		l.enc(1, params[i], p.Type)
	}
	l.line(1, "return bytes(o)")
	if f.Ret.Kind != Unit && GoType(f.Ret) != "" {
		l.line(0, "")
		l.line(0, "")
		l.line(0, "def _r_%s(b):", f.GoName)
		l.line(1, "p = 1")
		l.line(1, "seen = []")
		l.dec(1, "v", f.Ret)
		l.line(1, "return _dec(v) if seen else v")
	}
	b.WriteString(l.b.String())
	// The locals have a prefix no parameter of the original is likely to have: a parameter named
	// `a` must reach the JSON wire as the caller's value, not as the encoded bytes.
	ret := "None"
	if f.Ret.Kind != Unit && GoType(f.Ret) != "" {
		ret = "_r_" + f.GoName + "(_go_answer)"
	}
	return fmt.Sprintf("    try:\n        _go_args = _w_%s(%s)\n    except Exception:  # noqa: BLE001\n        _go_args = None\n    if _go_args is not None:\n        _go_answer = _wire(%d, _go_args)\n        if _go_answer is not None:\n            return %s\n",
		f.GoName, strings.TrimSuffix(args, ","), index, ret)
}

// pyBatches writes the batch classes of the wrapper.
func pyBatches(b *strings.Builder, plans []BatchPlan) {
	for i, p := range plans {
		var l pyLines
		fixed := p.Fixed()
		var params, names []string
		for j, q := range fixed {
			params = append(params, fmt.Sprintf("a%d", j))
			names = append(names, q.Name)
		}
		l.line(0, "")
		l.line(0, "")
		l.line(0, "def _wb_%s(%s):", p.Class, strings.Join(params, ", "))
		l.line(1, "o = bytearray(b\"\\x00\")")
		for j, q := range fixed {
			l.enc(1, params[j], q.Type)
		}
		l.line(1, "return o")
		b.WriteString(l.b.String())
		item := map[Kind]string{Str: "str", Float: "float", Int: "int", Bool: "bool"}[p.ItemType().Kind]
		ret := map[Kind]string{Str: "str", Float: "float", Int: "int", Bool: "bool"}[p.Func.Ret.Kind]
		least := "min"
		for _, n := range names {
			if n == least {
				least = "min_"
			}
		}
		fmt.Fprintf(b, "\n\nclass %s:\n    \"\"\"`%s` over many `%s` values kept in Go: `run` maps them all in one call, on all\n    cores", p.Class, p.Func.Export.Name, p.Batch.Param)
		if p.Ranks() {
			fmt.Fprintf(b, "; `rank` returns the indexes of the results at least `min`, best first")
		}
		fmt.Fprintf(b, ".\"\"\"\n\n    def __init__(self, items):\n        self._go_batch = None\n        self._go_batch = _batch_new(%d, _items_%s(items, %s, %s))\n\n    def __del__(self):\n        _batch_drop(self)\n",
			i, item, pyStr(p.Class), pyStr(p.Batch.Param))
		self := append([]string{"self"}, names...)
		fmt.Fprintf(b, "\n    def run(%s):\n        \"\"\"The result of `%s` for every item, in order.\"\"\"\n        return _results_%s(_batch_call(self, -4, _wb_%s, (%s)))\n",
			strings.Join(self, ", "), p.Func.Export.Name, ret, p.Class, tuple(names))
		if p.Ranks() {
			fmt.Fprintf(b, "\n    def rank(%s):\n        \"\"\"The indexes of the items whose result is at least `%s`, highest result first.\"\"\"\n        return _results_rank(_batch_call(self, -5, _wb_%s, (%s), %s))\n",
				strings.Join(append(self, least), ", "), least, p.Class, tuple(names), least)
		}
	}
}

func tuple(names []string) string {
	if len(names) == 1 {
		return names[0] + ","
	}
	return strings.Join(names, ", ")
}

// pyWireRuntime is what every wrapper carries for the binary wire and the batches.
func pyWireRuntime(table string) string {
	return `

# ---- the binary wire (go-anything's docs/wire.md) -------------------------------------------

import itertools as _itertools
import struct as _struct
import threading as _threading

_I = _struct.Struct("<I").pack
_D = _struct.Struct("<d").pack
_Q = _struct.Struct("<q").pack
_uI = _struct.Struct("<I").unpack_from
_uD = _struct.Struct("<d").unpack_from
_uQ = _struct.Struct("<q").unpack_from
# What the library answers when it was built from the same signatures as this wrapper.
_WIRE_TABLE = ` + pyStr(table) + `
_wire_lib = None
_wire_checked = False
_tls = _threading.local()
_OUT = 1 << 16


def _wire_library():
    """The library, when its binary wire is the one this wrapper was generated for; else None,
    and every call goes through the JSON wire."""
    global _wire_lib, _wire_checked
    if not _wire_checked:
        lib = _library()
        try:
            fn = lib.GoAnythingWire
        except AttributeError:
            fn = None
        if fn is not None:
            fn.restype = _ctypes.c_int64
            fn.argtypes = [_ctypes.c_int64, _ctypes.c_int64, _ctypes.c_char_p, _ctypes.c_size_t, _ctypes.c_void_p, _ctypes.c_size_t]
            out = _ctypes.create_string_buffer(_OUT)
            n = fn(-2, 0, None, 0, out, _OUT)
            if 0 < n <= _OUT and _ctypes.string_at(out, n)[1:] == _WIRE_TABLE.encode():
                _wire_lib = lib
        _wire_checked = True
    return _wire_lib


def _wire(op, data, handle=0):
    """Runs one call of the binary wire: the answer's bytes (its status 0 first), or None when the
    call goes through the JSON wire instead."""
    lib = _wire_lib if _wire_checked else _wire_library()
    if lib is None:
        return None
    out = getattr(_tls, "out", None)
    if out is None:
        out = _tls.out = _ctypes.create_string_buffer(_OUT)
    n = lib.GoAnythingWire(op, handle, data, len(data), out, _OUT)
    if n < 0:
        size = -n
        big = _ctypes.create_string_buffer(size)
        n = lib.GoAnythingWire(-1, 0, _ctypes.string_at(out, 8), 8, big, size)
        answer = _ctypes.string_at(big, n)
    else:
        answer = _ctypes.string_at(out, n)
    status = answer[0]
    if status == 0:
        return answer
    if status == 3:
        return None
    text = answer[1:].decode("utf-8", "replace")
    if status == 1:
        raise _error(text)
    raise _GoPanic(text)


def _wjson(o, v):
    """Writes a value as json.dumps sees it (what _enc returns)."""
    if isinstance(v, str):
        e = v.encode()
        o.append(6)
        o += _I(len(e))
        o += e
    elif v is None:
        o.append(1)
    elif v is True:
        o.append(3)
    elif v is False:
        o.append(2)
    elif isinstance(v, (int, float)):
        e = (int.__repr__(v) if isinstance(v, int) else float.__repr__(v)).encode()
        o.append(5)
        o += _I(len(e))
        o += e
    elif isinstance(v, (list, tuple)):
        o.append(7)
        o += _I(len(v))
        for x in v:
            _wjson(o, x)
    elif isinstance(v, dict):
        o.append(8)
        o += _I(len(v))
        for k, x in v.items():
            if not isinstance(k, str):
                raise TypeError("a key that is not a string")
            e = k.encode()
            o += _I(len(e))
            o += e
            _wjson(o, x)
    else:
        raise TypeError("a value json cannot write")


def _wdyn(o, v):
    """Writes any value as the JSON wire would send it: the common types directly, the rest
    through _enc's markers."""
    t = type(v)
    if t is str:
        e = v.encode()
        o.append(6)
        o += _I(len(e))
        o += e
    elif t is int:
        if -_BIG <= v <= _BIG:
            o.append(4)
            o += _Q(v)
        else:
            _wjson(o, _enc(v))
    elif t is float:
        if v - v == 0.0 and (v != 0.0 or _math.copysign(1.0, v) > 0):
            e = repr(v).encode()
            o.append(5)
            o += _I(len(e))
            o += e
        else:
            _wjson(o, _enc(v))
    elif v is None:
        o.append(1)
    elif t is bool:
        o.append(3 if v else 2)
    elif t is list:
        o.append(7)
        o += _I(len(v))
        for x in v:
            _wdyn(o, x)
    elif t is dict and all(isinstance(k, str) for k in v):
        o.append(8)
        o += _I(len(v))
        for k, x in v.items():
            e = k.encode()
            o += _I(len(e))
            o += e
            _wdyn(o, x)
    else:
        _wjson(o, _enc(v))


def _rdyn(b, p, seen):
    """Reads a tagged value at p: (value, next position). A dict that may be a marker is noted in
    seen."""
    t = b[p]
    p += 1
    if t == 6 or t == 5:
        n = _uI(b, p)[0]
        s = b[p + 4:p + 4 + n].decode()
        p += 4 + n
        if t == 6:
            return s, p
        return (float(s) if ("." in s or "e" in s or "E" in s) else int(s)), p
    if t == 1:
        return None, p
    if t == 3:
        return True, p
    if t == 2:
        return False, p
    if t == 7:
        out = []
        p += 4
        for _ in range(_uI(b, p - 4)[0]):
            x, p = _rdyn(b, p, seen)
            out.append(x)
        return out, p
    if t == 8:
        out = {}
        n = _uI(b, p)[0]
        p += 4
        k = ""
        for _ in range(n):
            m = _uI(b, p)[0]
            k = b[p + 4:p + 4 + m].decode()
            p += 4 + m
            x, p = _rdyn(b, p, seen)
            out[k] = x
        if n == 1 and k.startswith("$"):
            seen.append(1)
        return out, p
    if t == 4:
        return _uQ(b, p)[0], p + 8
    seen.append(1)
    return {"$undefined": True}, p


def _batch_wire(op, data, handle=0):
    answer = _wire(op, data, handle)
    if answer is None and _wire_library() is None:
        raise ImportError("the Go library has no binary wire for this wrapper's batches: run ` + "`go-anything build`" + ` again")
    return answer


def _batch_new(index, items):
    return _uQ(_batch_wire(-3, _I(index) + items), 1)[0]


def _batch_drop(obj):
    """Releases the items of a collected batch. At interpreter exit the library may be gone."""
    handle = obj.__dict__.get("_go_batch")
    obj.__dict__["_go_batch"] = None
    if handle is not None:
        try:
            _wire(-6, b"", handle)
        except Exception:  # noqa: BLE001
            pass


def _batches_live():
    """How many batches the Go side holds: made and not released yet."""
    return _uQ(_batch_wire(-7, b""), 1)[0]


def _batch_call(obj, op, encode, args, least=_MISSING):
    """A run (op -4) or rank (op -5) of a batch: its arguments over the binary wire, or as JSON
    when they do not have the declared types, so a wrong one is refused with the JSON wire's
    message."""
    handle = obj.__dict__.get("_go_batch")
    if handle is None:
        raise _GoPanic("go-anything: this batch holds no items in Go (its constructor failed)")
    try:
        data = encode(*args)
    except Exception:  # noqa: BLE001
        data = None
    if data is not None and least is not _MISSING:
        if type(least) is float or type(least) is int:
            data += _D(least)
        else:
            data = None
    answer = _batch_wire(op, bytes(data), handle) if data is not None else None
    if answer is None:
        sent = [_enc(a) for a in args] + ([] if least is _MISSING else [_enc(least)])
        answer = _batch_wire(op, b"\x01" + _json.dumps(sent, ensure_ascii=False).encode("utf-8"), handle)
    return answer


def _list_of(items, cls, what):
    if not isinstance(items, (list, tuple)):
        raise TypeError("%s: items must be a list of %s" % (cls, what))
    return items


def _items_str(items, cls, param):
    for x in _list_of(items, cls, "str"):
        if not isinstance(x, str):
            raise TypeError("%s: items must be a list of str" % cls)
    try:
        data = "".join(items).encode()
    except UnicodeEncodeError:
        raise TypeError("argument '%s': the string holds a lone surrogate, which a Go string cannot hold" % param) from None
    ends = list(_itertools.accumulate(len(x) for x in items))
    return _I(len(items)) + _struct.pack("<%dI" % len(items), *ends) + _I(len(data)) + data


def _as_float(x):
    try:
        return float(x)
    except OverflowError:
        return _math.inf if x > 0 else -_math.inf


def _items_float(items, cls, param):
    for x in _list_of(items, cls, "numbers"):
        if not isinstance(x, (int, float)) or isinstance(x, bool):
            raise TypeError("%s: items must be a list of numbers" % cls)
    return _I(len(items)) + _struct.pack("<%dd" % len(items), *(_as_float(x) for x in items))


def _items_int(items, cls, param):
    for x in _list_of(items, cls, "int"):
        if not isinstance(x, int) or isinstance(x, bool):
            raise TypeError("%s: items must be a list of int" % cls)
        if not -(1 << 63) <= x < (1 << 63):
            raise TypeError("argument '%s': integer %d does not fit int64" % (param, x))
    return _I(len(items)) + _struct.pack("<%dq" % len(items), *items)


def _items_bool(items, cls, param):
    for x in _list_of(items, cls, "bool"):
        if not isinstance(x, bool):
            raise TypeError("%s: items must be a list of bool" % cls)
    return _I(len(items)) + bytes(1 if x else 0 for x in items)


def _results_float(b):
    return list(_struct.unpack_from("<%dd" % _uI(b, 1)[0], b, 5))


def _results_int(b):
    return list(_struct.unpack_from("<%dq" % _uI(b, 1)[0], b, 5))


def _results_bool(b):
    return [x != 0 for x in b[5:5 + _uI(b, 1)[0]]]


def _results_rank(b):
    return list(_struct.unpack_from("<%dI" % _uI(b, 1)[0], b, 5))


def _results_str(b):
    n = _uI(b, 1)[0]
    ends = _struct.unpack_from("<%dI" % n, b, 5)
    at = 5 + 4 * n
    size = _uI(b, at)[0]
    text = b[at + 4:at + 4 + size].decode()
    out = []
    start = 0
    for end in ends:
        out.append(text[start:end])
        start = end
    return out
`
}

// pyFuncBody is the body of a Python wrapper function: over the binary wire when the function
// is wired, else (and whenever the arguments do not fit it) through the JSON wire.
func pyFuncBody(b *strings.Builder, m *core.Manifest, f Func, wiredIndex map[string]int, args, changed string) string {
	body := ""
	for _, p := range f.Params {
		path, optional := p.Type.Kind == Path, false
		if p.Type.Kind == Opt && p.Type.Elem.Kind == Path {
			path, optional = true, true
		}
		if path && !p.Rest {
			pyOptional := "False"
			if optional || p.Optional {
				pyOptional = "True"
			}
			body += fmt.Sprintf("    _need_path(%s, %s, %s)\n", p.Name, pyStr(p.Name), pyOptional)
		}
	}
	if i, ok := wiredIndex[f.Export.Name]; ok {
		body += pyWired(b, f, i, args)
	}
	return body + fmt.Sprintf("    return _call(%s, (%s), (%s))\n", pyStr(f.Export.Name), args, changed)
}
