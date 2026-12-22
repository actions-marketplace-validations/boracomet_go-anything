"""Runs driver.py under a line tracer, for `gate`'s coverage line.

usage: coverage_py.py <driver.py> <the driver's own arguments...>

GO_ANYTHING_COVERAGE is the folder the report goes to (`python-<pid>.json`: for each watched
file, the lines that hold code and the ones that ran) and GO_ANYTHING_COVERAGE_FILES a JSON list
of the files to watch. Standard library only: `sys.monitoring` from 3.12, `sys.settrace` before.
The report is written after each case, so a driver stopped on a case that timed out keeps what
the cases before it reached.
"""
import ast
import importlib.util
import json
import os
import sys
import types


def code_lines(path):
    """The lines of `path` that hold code, from its code objects rather than its text, so blank
    lines and comments do not count. A docstring is text, not code, and the `__annotate__`
    functions of Python 3.14 run only when something reads the annotations: both are left out."""
    try:
        with open(path, "rb") as f:
            source = f.read()
        code = compile(source, path, "exec", dont_inherit=True)
        tree = ast.parse(source, path)
    except (OSError, SyntaxError, ValueError):
        return None
    docs = set()
    for node in ast.walk(tree):
        body = getattr(node, "body", None)
        if (
            isinstance(node, (ast.Module, ast.ClassDef, ast.FunctionDef, ast.AsyncFunctionDef))
            and body
            and isinstance(body[0], ast.Expr)
            and isinstance(body[0].value, ast.Constant)
            and isinstance(body[0].value.value, str)
        ):
            docs.add(body[0])
    starts = {n.lineno for n in ast.walk(tree) if isinstance(n, ast.stmt) and n not in docs}
    doc_lines = {n for d in docs for n in range(d.lineno, d.end_lineno + 1)} - starts
    lines, todo = set(), [code]
    while todo:
        c = todo.pop()
        if c.co_name == "__annotate__":
            continue
        if hasattr(c, "co_lines"):
            lines.update(n for _, _, n in c.co_lines() if n is not None and n > 0)
        else:  # before 3.10
            import dis

            lines.update(n for _, n in dis.findlinestarts(c) if n is not None and n > 0)
        todo.extend(k for k in c.co_consts if isinstance(k, types.CodeType))
    return lines - doc_lines


def coverage_start():
    out_dir = os.environ.get("GO_ANYTHING_COVERAGE")
    files_path = os.environ.get("GO_ANYTHING_COVERAGE_FILES")
    if not out_dir or not files_path:
        return None
    import atexit

    with open(files_path, encoding="utf-8") as f:
        files = {os.path.realpath(p) for p in json.load(f)}
    hit = {f: set() for f in files}
    names = {}

    def watched(filename):
        if filename not in names:
            real = os.path.realpath(filename) if filename and filename[0] != "<" else None
            names[filename] = real if real in files else None
        return names[filename]

    monitoring = getattr(sys, "monitoring", None)
    if monitoring is not None:
        free = [t for t in range(6) if monitoring.get_tool(t) is None]
        if not free:
            return None
        tool = monitoring.COVERAGE_ID if monitoring.COVERAGE_ID in free else free[0]
        monitoring.use_tool_id(tool, "go-anything")

        def line(code, number):
            f = watched(code.co_filename)
            if f is not None:
                hit[f].add(number)
            return monitoring.DISABLE

        monitoring.register_callback(tool, monitoring.events.LINE, line)
        monitoring.set_events(tool, monitoring.events.LINE)
    else:
        import threading

        def calls(frame, event, arg):
            f = watched(frame.f_code.co_filename)
            if f is None:
                return None

            def lines(frame, event, arg):
                if event == "line":
                    hit[f].add(frame.f_lineno)
                return lines

            return lines

        sys.settrace(calls)
        threading.settrace(calls)

    known = {}
    saved = [-1]

    def save():
        count = sum(len(h) for h in hit.values())
        if count == saved[0]:
            return
        report = {}
        for f in sorted(files):
            if f not in known:
                known[f] = code_lines(f)
            lines = known[f]
            if lines is not None:
                report[f] = {"lines": sorted(lines), "reached": sorted(hit[f] & lines)}
        path = os.path.join(out_dir, "python-%d.json" % os.getpid())
        try:
            os.makedirs(out_dir, exist_ok=True)
            with open(path + ".tmp", "w", encoding="utf-8") as out:
                json.dump(report, out)
            os.replace(path + ".tmp", path)
        except OSError:
            return
        saved[0] = count

    atexit.register(save)
    return save


def main():
    driver_path, *rest = sys.argv[1:]
    save = coverage_start()
    sys.argv = [driver_path] + rest
    spec = importlib.util.spec_from_file_location("go_anything_driver", driver_path)
    driver = importlib.util.module_from_spec(spec)
    sys.modules["go_anything_driver"] = driver
    spec.loader.exec_module(driver)
    if save:
        emit = driver.emit

        def emit_and_save(line, *limit):
            written = emit(line, *limit)
            if "i" in line:
                save()
            return written

        driver.emit = emit_and_save
    driver.main()


if __name__ == "__main__":
    main()
