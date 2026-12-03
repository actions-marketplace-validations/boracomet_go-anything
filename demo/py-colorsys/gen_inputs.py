"""Prints the inputs `go-anything record --inputs` reads for colorsys: one call per line.

colorsys has no type annotations, so `record`'s own generator cannot tell that the arguments are
numbers: on its own it records almost only TypeError traps. These are the values a caller sends,
and the edges of each formula: floats inside and outside [0, 1], ints (Python callers pass them,
and an int can come back out of `hsv_to_rgb`, `hls_to_rgb` and `rgb_to_hsv`), 0, 1, -0.0, NaN and
both infinities (as the wire markers of docs/wire.md), and the triples that take every branch:
max at r, g or b and ties, `minc == maxc`, `l <= 0.5`, `hue` falling below 1/6, between 1/6 and
1/2, between 1/2 and 2/3 and above, a negative hue for the floored `%`, each of the six `i % 6`
cases, and a value that pushes a YIQ clamp past 0 or 1.

    python3 gen_inputs.py > inputs.jsonl
"""

import itertools
import json

NAN, INF = float("nan"), float("inf")


def wire(value):
    """NaN, the infinities and -0.0 are not JSON: they cross as the markers docs/wire.md lists."""
    if isinstance(value, float):
        if value != value:
            return {"$num": "NaN"}
        if value in (INF, -INF):
            return {"$num": "Infinity" if value > 0 else "-Infinity"}
        if value == 0.0 and str(value)[0] == "-":
            return {"$num": "-0"}
    return value


def emit(fn, *args):
    print(json.dumps({"fn": fn, "args": [wire(a) for a in args]}, allow_nan=False))


# The RGB triples: equal channels, each channel the maximum, ties, out-of-range values, the
# boundary of the `l <= 0.5` split, and floats that make a NaN or an infinity show through.
RGB = [
    (0.0, 0.0, 0.0), (1.0, 1.0, 1.0), (0.5, 0.5, 0.5), (-0.0, -0.0, -0.0),
    (NAN, NAN, NAN), (INF, INF, INF), (-INF, -INF, -INF), (0, 0, 0), (7, 7, 7),
    (1.0, 0.0, 0.0), (0.0, 1.0, 0.0), (0.0, 0.0, 1.0), (1, 0, 0), (0, 1, 0), (0, 0, 1),
    (1.0, 1.0, 0.0), (1.0, 0.0, 1.0), (0.0, 1.0, 1.0), (1, 1, 0), (1, 0, 1), (0, 1, 1),
    (0.5, 0.2, 0.1), (0.2, 0.5, 0.1), (0.2, 0.1, 0.5),
    (0.5, 0.5, 0.1), (0.5, 0.1, 0.5), (0.1, 0.5, 0.5),
    (0.75, 0.25, 0.5), (0.25, 0.75, 0.5), (0.25, 0.5, 0.75),
    (1.0, 0.5, 0.0), (1.0, 0.0, 0.5), (0.0, 1.0, 0.5), (0.0, 0.5, 1.0), (0.5, 1.0, 0.0), (0.5, 0.0, 1.0),
    (2.0, 2.0, 0.0), (2.0, 0.0, 2.0), (0.0, 2.0, 2.0), (2.0, 1.0, 0.0), (1.0, 2.0, 0.0), (0.0, 1.0, 2.0),
    (-1.0, 0.5, 0.0), (-0.0, 1.0, 0.5), (0.5, -1.0, 2.0), (1.5, 0.2, 0.9), (0.1, 0.2, 0.3), (0.3, 0.2, 0.1),
    (NAN, 0.0, 0.0), (0.0, NAN, 0.0), (0.0, 0.0, NAN), (0.5, NAN, 0.5),
    (INF, 0.0, 0.0), (0.0, INF, 0.0), (0.0, 0.0, INF), (INF, 0.5, 0.0),
    (-INF, 0.5, 0.0), (0.5, -INF, 0.0), (0.5, 0.0, -INF),
    (1e21, 0.5, 0.0), (0.5, 1e21, 0.0), (0.5, 0.0, 1e21),
    (5e-324, 0.5, 0.0), (1.7976931348623157e308, 0.5, 0.0), (9007199254740992.0, 0.5, 0.0),
    (0.30000000000000004, 0.1, 1e-7), (1e-7, 0.30000000000000004, 0.1),
]
for triple in RGB:
    emit("rgb_to_yiq", *triple)
    emit("rgb_to_hls", *triple)
    emit("rgb_to_hsv", *triple)

# YIQ: the clamps at 0 and 1, NaN passing through a clamp, and in-range triples.
YIQ = [
    (0.0, 0.0, 0.0), (1.0, 1.0, 1.0), (0.5, 0.5, 0.5), (0.0, 1.0, 0.0), (0.0, -1.0, 0.0),
    (1.0, 0.0, 1.0), (1.0, 0.0, -1.0), (0.5, 0.3, -0.2), (1.0, -1.0, 1.0),
    (-1.0, 0.0, 0.0), (1.0, 0.0, 0.0), (0.5, 0.0, 0.0), (0.0, 0.0, 0.0),
    (0.5, 0.9468822170900693, 0.6235565819861433), (0.5, -0.9468822170900693, -0.6235565819861433),
    (0.5, 0.5, 0.5), (0.2, 0.3, 0.4), (0.8, -0.2, 0.1),
    (NAN, 0.0, 0.0), (0.0, NAN, 0.0), (0.0, 0.0, NAN), (0.5, NAN, 0.5),
    (INF, 0.0, 0.0), (0.0, INF, 0.0), (0.0, 0.0, -INF), (-INF, 0.0, 0.0),
    (0, 0, 0), (1, 1, 1), (7, -7, 7), (-0.0, 0.0, -0.0),
]
for triple in YIQ:
    emit("yiq_to_rgb", *triple)

# HLS: every hue band of `_v`, a negative hue, and both `l <= 0.5` branches.
HUES = [
    0.0, 1.0 / 6.0, 0.5, 2.0 / 3.0, 1.0, -1.0 / 3.0, -0.0, 1.0 / 3.0,
    0.25, 0.75, 1e-7, 0.9999999999999999, 1.0 / 6.0 - 1e-16, 1.0 / 6.0 + 1e-16,
    2.0 / 3.0 - 1e-16, 2.0 / 3.0 + 1e-16, 2.0, -2.0, 5.0, -5.0,
    NAN, INF, -INF,
]
LIGHTS = [0.0, 0.25, 0.5, 0.5000000000000001, 0.75, 1.0, -0.5, 2.0, -0.0, NAN, INF, -INF, 0, 1]
SATURATIONS = [0.0, 0.5, 1.0, -0.5, 2.0, -0.0, 0, 1]
for h, l, s in itertools.product(HUES, LIGHTS, SATURATIONS):
    emit("hls_to_rgb", h, l, s)
for h, l in itertools.product(HUES, LIGHTS):
    emit("hls_to_rgb", h, l, NAN)
    emit("hls_to_rgb", h, l, INF)

# HSV: the same hue bands, `i % 6` reached six ways, s == 0 with an int and a float v.
SATURATIONS_V = [0.0, 0.5, 1.0, -0.5, 2.0, -0.0, NAN, INF, -INF, 0, 1, 0.25]
VALUES = [0.0, 1.0, 0.5, -0.5, 2.0, -0.0, NAN, INF, -INF, 0, 1, 7]
for h, s, v in itertools.product(HUES, SATURATIONS_V, VALUES):
    emit("hsv_to_rgb", h, s, v)
# h*6 kept inside the six integer parts, including a negative one.
for h, s, v in [(i / 6.0, 0.5, 1.0) for i in range(-3, 15)]:
    emit("hsv_to_rgb", h, s, v)
