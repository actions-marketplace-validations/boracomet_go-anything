"""A caller of colorsys, unchanged by the port.

Reads one JSON call per line ({"fn": ..., "args": [...]}) and prints one JSON answer per line:
the tuple the function returned, or the error it raised. The wire markers for the floats JSON
lacks are turned back into the numbers they stand for, as record's driver does.
"""

import json
import math
import sys

import colorsys

NUMBERS = {"NaN": math.nan, "Infinity": math.inf, "-Infinity": -math.inf, "-0": -0.0}


def plain(value):
    if isinstance(value, dict) and list(value) == ["$num"]:
        return NUMBERS[value["$num"]]
    if isinstance(value, list):
        return [plain(v) for v in value]
    return value


for line in sys.stdin:
    if not line.strip():
        continue
    call = json.loads(line)
    function = getattr(colorsys, call["fn"])
    try:
        answer = function(*[plain(a) for a in call["args"]])
        print(json.dumps(answer))
    except Exception as error:  # noqa: BLE001 - the caller prints what it caught
        print(json.dumps({"error": type(error).__name__, "message": str(error)}))
