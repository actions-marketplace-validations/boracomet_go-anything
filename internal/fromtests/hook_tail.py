
_OUT = os.environ.get("GO_ANYTHING_CAPTURE")
_WANT = json.loads(os.environ.get("GO_ANYTHING_CAPTURE_FUNCS") or "{}")
_MAX_SEEN = __MAX_SEEN__
_MAX_SEEN_BYTES = __MAX_SEEN_BYTES__
try:
    _CAP = int(os.environ.get("GO_ANYTHING_CAPTURE_MAX_BYTES") or __DEFAULT_CAP__)
    if _CAP <= 0:
        _CAP = __DEFAULT_CAP__
except ValueError:
    _CAP = __DEFAULT_CAP__
_LOCK = threading.Lock()
_SEEN = {}
_FH = None
_PID = None
_SEEN_BYTES = 0
_CAPPED = False


def _close():
    global _FH
    with _LOCK:
        if _FH is not None:
            try:
                _FH.flush()
                _FH.close()
            except Exception:
                pass
            _FH = None


atexit.register(_close)


def _record_line(name, line):
    global _FH, _PID, _SEEN_BYTES, _CAPPED
    with _LOCK:
        if _CAPPED or not _OUT:
            return
        pid = os.getpid()
        if _PID != pid:
            if _FH is not None:
                try:
                    _FH.close()
                except Exception:
                    pass
                _FH = None
            _PID = pid
        seen = _SEEN.get(name)
        if seen is None:
            seen = set()
            _SEEN[name] = seen
        if line in seen:
            return
        nbytes = len(line.encode("utf-8")) + 1
        if len(seen) < _MAX_SEEN and _SEEN_BYTES < _MAX_SEEN_BYTES:
            seen.add(line)
            _SEEN_BYTES += nbytes
        if _FH is None:
            _FH = open(_OUT, "a", encoding="utf-8", newline="\n", buffering=1)
        if os.fstat(_FH.fileno()).st_size + nbytes > _CAP:
            _CAPPED = True
            _FH.write('{"__ga_capped":true}\n')
            return
        _FH.write(line + "\n")


def _wrap(name, orig):
    try:
        sig = inspect.signature(orig)
    except (TypeError, ValueError):
        sig = None

    @functools.wraps(orig)
    def wrapped(*args, **kwargs):
        # Identical calls are kept once in memory; distinct calls are written through the open
        # handle up to `_CAP` bytes, and `record` samples a reservoir across the run.
        if sig is not None and not _CAPPED:
            try:
                bound = sig.bind(*args, **kwargs)
                # The case calls the original again, which takes an enum member's value.
                case = {"fn": name, "args": enc(list(bound.args), values=True)}
                # Keyword-only arguments, and those named after a skipped default.
                if bound.kwargs:
                    case["kwargs"] = {k: enc(v, values=True) for k, v in bound.kwargs.items()}
                line = json.dumps(case, ensure_ascii=False, allow_nan=False)
                _record_line(name, line)
            except Exception:
                pass
        return orig(*args, **kwargs)

    return wrapped


class _Loader(importlib.abc.Loader):
    def __init__(self, inner, names):
        self.inner = inner
        self.names = names

    def create_module(self, spec):
        return self.inner.create_module(spec)

    def exec_module(self, module):
        self.inner.exec_module(module)
        for name in self.names:
            orig = getattr(module, name, None)
            if callable(orig):
                setattr(module, name, _wrap(name, orig))


class _Finder(importlib.abc.MetaPathFinder):
    def find_spec(self, fullname, path, target=None):
        spec = importlib.machinery.PathFinder.find_spec(fullname, path)
        if spec is None or spec.origin is None or spec.loader is None:
            return None
        names = _WANT.get(os.path.realpath(spec.origin))
        if not names:
            return None
        spec.loader = _Loader(spec.loader, names)
        return spec


if _OUT and _WANT:
    sys.meta_path.insert(0, _Finder())
