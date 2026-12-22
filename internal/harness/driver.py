"""go-anything's Python driver: runs calls on the original or on the Go port (through its wrapper
package) and writes what each did, one JSON line per call, to file descriptor 3.

    python3 driver.py <inputs.json> original
    python3 driver.py <inputs.json> port <package_dir> <package_name>
    python3 driver.py <inputs.json> bench <package_dir> <package_name> <min_ms>

inputs.json is {"sources": [unit files], "cases": [{"fn", "module", "args", "kwargs"} or {"class",
"module", "ctor", "calls"}]}. Before a call it writes {"start": i}; after it {"i": i, "ok" |
"error", "args_after", "kwargs_after", "stdout", "now"}, or for a class scenario {"i": i,
"results": [one {"ok"} or {"error"} per step, the constructor first], "state" when "snapshot"
asked for it}. Either has "instances" when a result held one (`instances_in`): the class names, or for
a scenario {method: the class names}. In bench mode it times the cases on the original and on the port and writes one line,
{"rows": [{"fn", "cases", "original_ns", "go_ns", "speedup"}]}. Values use the record codec (go-anything's docs/wire.md). Written by
go-anything; it is rust-anything's DRIVER_PY with the comparison moved to Go.
"""
import asyncio
import contextlib
import dataclasses
import enum
import importlib
import inspect
import io
import json
import math
import os
import pathlib
import sys
import time

BIG = 2 ** 53
OUT = os.fdopen(3, "w", encoding="utf-8")

# go-anything: pinned clock goes here


def enc(v, stack=(), values=False):
    if v is None or isinstance(v, bool):
        return v
    # A member of an IntEnum, a StrEnum or an enum with any other value type equals its value but is
    # not it: a caller reads its name and repr, so it is kept as an object, as a member of a plain
    # Enum is, past every shortcut below. `values` is for arguments that go back to the original,
    # which takes the value.
    member = not values and isinstance(v, enum.Enum)
    if isinstance(v, str) and not member:
        return enc_str(v)
    if isinstance(v, int) and not member:
        return v if -BIG <= v <= BIG else {"$int": str(v)}
    if isinstance(v, float) and not member:
        if math.isnan(v):
            return {"$num": "NaN"}
        if math.isinf(v):
            return {"$num": "Infinity" if v > 0 else "-Infinity"}
        if v == 0 and math.copysign(1, v) < 0:
            return {"$num": "-0"}
        # 1.0 and 1 are different Python values: keep floats distinguishable.
        return {"$float": float.__repr__(v)} if v.is_integer() else v
    if isinstance(v, os.PathLike) and not member:
        text = os.fsdecode(v)
        try:
            text.encode("utf-8")
        except UnicodeEncodeError:
            return {"$path": {"$bytes": list(os.fsencode(v))}}
        return {"$path": text}
    if any(v is s for s in stack):
        return {"$cycle": True}
    stack = stack + (v,)
    if isinstance(v, list) and not member:
        return [enc(x, stack, values) for x in v]
    if isinstance(v, tuple) and not member:
        return {"$tuple": [enc(x, stack, values) for x in v]}
    if isinstance(v, (set, frozenset)) and not member:
        return {"$set": sorted((enc(x, stack, values) for x in v), key=json.dumps)}
    if isinstance(v, (bytes, bytearray, memoryview)) and not member:
        return {"$bytes": list(bytes(v))}
    if isinstance(v, dict) and not member:
        keys = [enc(k, stack, values) for k in v]
        if all(isinstance(k, str) for k in keys):
            return {k: enc(x, stack, values) for k, x in zip(keys, v.values())}
        return {"$dict": [[k, enc(x, stack, values)] for k, x in zip(keys, v.values())]}
    by_value = None if member else standard_value(v, stack)
    if by_value is not None:
        return by_value
    if hasattr(v, "__dict__"):
        return {"$object": type(v).__name__, "attrs": enc(vars(v), stack, values)}
    try:
        text = repr(v)
    except Exception:  # noqa: BLE001
        return {"$repr": type(v).__name__}
    return {"$repr": type(v).__name__} if " at 0x" in text else {"$repr": type(v).__name__, "text": text}


def enc_str(v):
    try:
        v.encode("utf-8")
    except UnicodeEncodeError:
        raw = v.encode("utf-16-le", "surrogatepass")
        if raw.decode("utf-16-le", "surrogatepass") != v:
            # A high then a low surrogate code point: their units read back as one character, so
            # "\udc00\ud800\udc00" and "\udc00\U00010000" would record alike.
            return {"$codepoints": [ord(c) for c in v]}
        return {"$utf16": [int.from_bytes(raw[i:i + 2], "little") for i in range(0, len(raw), 2)]}
    return v


def well_formed_text(v):
    # As JS's `toWellFormed`: join surrogate pairs and replace each lone surrogate with U+FFFD.
    return v.encode("utf-16", "surrogatepass").decode("utf-16", "replace")


def standard_value(v, stack):
    import datetime
    import decimal
    import fractions
    import uuid
    if isinstance(v, datetime.datetime):
        return {"$datetime": v.isoformat()}
    if isinstance(v, datetime.date):
        return {"$date": v.isoformat()}
    if isinstance(v, datetime.time):
        return {"$time": v.isoformat()}
    if isinstance(v, datetime.timedelta):
        return {"$timedelta": [v.days, v.seconds, v.microseconds]}
    if isinstance(v, decimal.Decimal):
        return {"$decimal": str(v)}
    if isinstance(v, fractions.Fraction):
        return {"$fraction": [str(v.numerator), str(v.denominator)]}
    if isinstance(v, uuid.UUID):
        return {"$uuid": str(v)}
    if isinstance(v, complex):
        return {"$complex": [enc(v.real, stack), enc(v.imag, stack)]}
    if isinstance(v, range):
        return {"$range": [str(v.start), str(v.stop), str(v.step)]}
    return None


def dec(v, hashable=False):
    if isinstance(v, list):
        return [dec(x) for x in v]
    if not isinstance(v, dict):
        return v
    if len(v) == 1:
        (key, inner), = v.items()
        if key == "$undefined":
            return None
        if key == "$num":
            return {"NaN": math.nan, "Infinity": math.inf, "-Infinity": -math.inf, "-0": -0.0}[inner]
        if key == "$float":
            return float(inner)
        if key == "$int":
            return int(inner)
        if key == "$tuple":
            return tuple(dec(x, hashable) for x in inner)
        if key == "$set":
            items = (dec(x, True) for x in inner)
            return frozenset(items) if hashable else set(items)
        if key == "$bytes":
            return bytes(inner)
        if key == "$path":
            if isinstance(inner, dict):
                return pathlib.Path(os.fsdecode(bytes(inner["$bytes"])))
            return pathlib.Path(inner)
        if key == "$dict":
            return {dec(k, True): dec(x) for k, x in inner}
        if key == "$utf16" and isinstance(inner, list) and all(isinstance(u, int) and not isinstance(u, bool) and 0 <= u <= 0xFFFF for u in inner):
            return b"".join(u.to_bytes(2, "little") for u in inner).decode("utf-16-le", "surrogatepass")
        if key == "$codepoints" and isinstance(inner, list) and all(isinstance(c, int) and not isinstance(c, bool) and 0 <= c <= 0x10FFFF for c in inner):
            return "".join(chr(c) for c in inner)
    if set(v) == {"$object", "attrs"} and isinstance(v["attrs"], dict):
        cls = dataclass_named(v["$object"])
        if cls is not None:
            return cls(**{k: dec(x) for k, x in v["attrs"].items()})
    return {k: dec(x) for k, x in v.items()}


def dataclass_named(name):
    for module in list(sys.modules.values()):
        cls = getattr(module, name, None)
        if isinstance(cls, type) and dataclasses.is_dataclass(cls):
            return cls
    return None


def import_root(path):
    """The folder a source file is imported from, with its package context, and its module name."""
    path = os.path.abspath(path)
    directory, filename = os.path.split(path)
    parts = [os.path.splitext(filename)[0]]
    while os.path.exists(os.path.join(directory, "__init__.py")):
        directory, package = os.path.split(directory)
        parts.insert(0, package)
    if parts[-1] == "__init__":
        parts.pop()
    return directory, ".".join(parts)


def load(path):
    directory, module = import_root(path)
    if directory not in sys.path:
        sys.path.insert(0, directory)
    return importlib.import_module(module)


def error_text(e):
    return well_formed_text(f"{type(e).__name__}: {e}")


def instances_in(v):
    """The classes of the values in a result that the port's wrapper does not give back as that
    class (its `_dec`): callers get an instance as a dict and a named tuple as a plain tuple. The
    recording cannot tell all of them: a named tuple is a `$tuple` there, and a dict can look like
    an instance. What an instance holds is not looked at."""
    found, seen, left = set(), set(), [v]
    while left:
        v = left.pop()
        kind = type(v)
        if kind in (type(None), bool, int, float, str, bytes, bytearray, memoryview) or issubclass(kind, pathlib.PurePath):
            continue
        if kind not in (list, tuple, set, frozenset, dict):
            found.add(kind.__name__)
        elif id(v) not in seen:
            seen.add(id(v))
            left.extend(v)
            if kind is dict:
                left.extend(v.values())
    return sorted(found)


def required_count(fn):
    try:
        params = inspect.signature(fn).parameters.values()
    except (TypeError, ValueError):
        return 0
    count = 0
    for p in params:
        if p.kind not in (p.POSITIONAL_ONLY, p.POSITIONAL_OR_KEYWORD) or p.default is not p.empty:
            break
        count += 1
    return count


def call_args(args, fn=None):
    """Trailing `undefined` arguments are omitted, so Python defaults apply; a parameter without
    a default always gets its argument (`undefined` there is `None`)."""
    args = list(args)
    keep = required_count(fn) if fn is not None else 0
    while len(args) > keep and args[-1] == {"$undefined": True}:
        args.pop()
    return [dec(a) for a in args]


def fields_of(instance, ignore=()):
    """A state for state exploration (rust-anything's `fields_of`): the instance's `__dict__` and
    its `__slots__` (a private slot by its mangled name), read without calling the class's
    `__getattribute__`; the `ignore` fields left out; over 20,000 characters of JSON, its
    SHA-256. None when they cannot be read."""
    try:
        try:
            fields = dict(object.__getattribute__(instance, "__dict__"))
        except AttributeError:
            fields = {}
        for klass in type(instance).__mro__:
            own = klass.__dict__
            slots = own.get("__slots__", ())
            for name in (slots,) if isinstance(slots, str) else slots:
                prefix = klass.__name__.lstrip("_")
                if name.startswith("__") and not name.endswith("__") and prefix:
                    name = f"_{prefix}{name}"
                slot = own.get(name)
                if name in fields or not inspect.ismemberdescriptor(slot):
                    continue
                try:
                    fields[name] = slot.__get__(instance, klass)
                except AttributeError:
                    pass
        for name in ignore or ():
            fields.pop(name, None)
        text = json.dumps(enc(fields), ensure_ascii=False)
        if len(text) <= 20000:
            return json.loads(text)
        import hashlib
        return {"$sha256": hashlib.sha256(text.encode("utf-8", "surrogatepass")).hexdigest()}
    except Exception:  # noqa: BLE001
        return None


def run_scenario(mod, c):
    """A class scenario: construct, then call each method in turn; every step's result is kept.
    A constructor that throws ends the scenario. With "snapshot" set, the instance's fields before
    that call (after the last one when it is the number of calls) come back as "state"."""
    cls = getattr(mod, c["class"], None)
    if not isinstance(cls, type):
        return {"missing": True}
    results = []
    snapshot = c.get("snapshot")
    state = {}
    instances = {}
    try:
        instance = cls(*call_args(c["ctor"], cls))
        results.append({"ok": True})
    except (KeyboardInterrupt, SystemExit):
        raise
    except BaseException as e:  # noqa: BLE001
        results.append({"error": error_text(e)})
        return {"results": results}
    with contextlib.redirect_stdout(io.StringIO()):
        for i, call in enumerate(c["calls"]):
            if snapshot == i:
                state["state"] = fields_of(instance, c.get("ignore"))
            try:
                method = getattr(instance, call["method"])
                out = method(*call_args(call["args"], method))
                results.append({"ok": enc(out)})
                for name in instances_in(out):
                    instances.setdefault(call["method"], set()).add(name)
            except (KeyboardInterrupt, SystemExit):
                raise
            except BaseException as e:  # noqa: BLE001
                results.append({"error": error_text(e)})
        if snapshot == len(c["calls"]):
            state["state"] = fields_of(instance, c.get("ignore"))
    del instance
    if instances:
        state["instances"] = {method: sorted(names) for method, names in instances.items()}
    return {"results": results, **state}


def run_case(mod, c):
    if c.get("class"):
        return run_scenario(mod, c)
    kwargs = {k: dec(v) for k, v in (c.get("kwargs") or {}).items()}
    fn = getattr(mod, c["fn"], None)
    if fn is None:
        return {"missing": True}
    args = before = buffer = None
    try:
        args = call_args(c["args"], fn)
        before = json.dumps([[enc(a) for a in args], {k: enc(v) for k, v in kwargs.items()}])
        buffer = io.StringIO()
        with contextlib.redirect_stdout(buffer):
            out = fn(*args, **kwargs)
            if inspect.iscoroutine(out):
                out = asyncio.run(out)
            result = {"ok": enc(out)}
            instances = instances_in(out)
            if instances:
                result["instances"] = instances
    except (KeyboardInterrupt, SystemExit):
        raise
    except BaseException as e:  # noqa: BLE001
        result = {"error": error_text(e)}
    if args is not None:
        after = [enc(a) for a in args]
        kw = {k: enc(v) for k, v in kwargs.items()}
        was_args, was_kwargs = json.loads(before)
        # Compare canonical JSON text so dictionary insertion order and int-vs-bool (`1` vs `True`)
        # mutations are preserved.
        if json.dumps(after, ensure_ascii=False) != json.dumps(was_args, ensure_ascii=False):
            result["args_after"] = after
        if json.dumps(kw, ensure_ascii=False) != json.dumps(was_kwargs, ensure_ascii=False):
            result["kwargs_after"] = kw
        printed = well_formed_text(buffer.getvalue()) if buffer is not None else ""
        if printed:
            result["stdout"] = printed
        result["now"] = {"args_after": after, "kwargs_after": kw}
    return result


def emit(line, limit=0):
    """Writes one line; False when what `record` keeps of it is over limit bytes. A character is at
    least one byte and at most four, so only a long line is measured."""
    text = json.dumps(line, ensure_ascii=False)
    if limit and 4 * len(text) > limit:
        kept = json.dumps({k: v for k, v in line.items() if k not in ("now", "instances")}, ensure_ascii=False)
        if len(kept) > limit or len(kept.encode("utf-8", "surrogatepass")) > limit:
            return False
    OUT.write(text + "\n")
    OUT.flush()
    return True


class _Sink:
    """Standard output while timing: what the calls print is thrown away."""

    def write(self, text):
        return len(text)

    def flush(self):
        pass


def bench(inputs, port, min_ms):
    """Times whole passes over each function's recorded arguments (decoded once: only the calls
    are timed) and each class's scenarios, on the original and on the port, until min_ms has
    passed on each side. Errors count as calls."""
    groups = {}
    for c in inputs["cases"]:
        groups.setdefault(("class", c["class"]) if c.get("class") else ("fn", c["fn"]), []).append(c)
    rows = []
    for (kind, key), cases in groups.items():
        old = load(cases[0]["module"])
        if not hasattr(port, key) or not hasattr(old, key):
            continue

        def timed(mod):
            if kind == "class":
                def once():
                    for c in cases:
                        run_scenario(mod, c)
            else:
                fn = getattr(mod, key)
                prepared = [(call_args(c["args"], fn), {k: dec(v) for k, v in (c.get("kwargs") or {}).items()}) for c in cases]

                def once():
                    for args, kwargs in prepared:
                        try:
                            out = fn(*args, **kwargs)
                            if inspect.iscoroutine(out):
                                asyncio.run(out)
                        except (KeyboardInterrupt, SystemExit):
                            raise
                        except BaseException:  # noqa: BLE001
                            pass
            with contextlib.redirect_stdout(_Sink()):
                once()
                passes, start = 0, time.perf_counter()
                while True:
                    once()
                    passes += 1
                    elapsed = time.perf_counter() - start
                    if elapsed * 1000 >= min_ms:
                        return elapsed * 1e9 / (passes * len(cases))

        original_ns, go_ns = timed(old), timed(port)
        label = "class " + key if kind == "class" else key
        rows.append({"fn": label, "cases": len(cases), "original_ns": original_ns, "go_ns": go_ns, "speedup": original_ns / go_ns})
    emit({"rows": rows})


def main():
    # Before the original is imported: `from time import time` must get the pinned one.
    pin_clock()
    inputs_path, side, *rest = sys.argv[1:]
    with open(inputs_path, encoding="utf-8") as f:
        inputs = json.load(f)
    # The original's packages stay importable, as they are in the app: the port's wrapper
    # raises the original's own exception classes by importing them.
    for source in inputs.get("sources", []):
        directory = import_root(source)[0]
        if directory not in sys.path:
            sys.path.insert(0, directory)
    port = None
    if side in ("port", "bench"):
        package_dir, name = rest[:2]
        sys.path.insert(0, package_dir)
        port = importlib.import_module(name)
    if side == "bench":
        bench(inputs, port, int(rest[2]))
        return
    modules = {}
    limit = int(os.environ.get("GO_ANYTHING_CASE_MAX_BYTES") or 0) if side == "original" else 0
    for index, c in enumerate(inputs["cases"]):
        if port is not None:
            mod = port
        else:
            if c["module"] not in modules:
                modules[c["module"]] = load(c["module"])
            mod = modules[c["module"]]
        # The per-case time limit runs from here: importing the module is not the call.
        emit({"start": index})
        if PIN_CASE:
            PIN_CASE(index)
        result = run_case(mod, c)
        result["i"] = index
        if not emit(result, limit):
            # The next driver runs only the recorded inputs again, so this call changes nothing
            # the later ones see.
            emit({"i": index, "too_large": True})
            return


if __name__ == "__main__":
    main()
