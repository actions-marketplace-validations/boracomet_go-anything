"""Prints the inputs `go-anything record --inputs` reads for textkit: one call per line.

textkit's parameters carry no type annotations, so `record`'s own generator cannot know that
`text` is a string. These are the inputs a caller would really send, plus the edges of each
function: every kind of whitespace and line break Python knows, case mappings that change a
string's length, integers too large for a float, and the wrong types the original answers with
an error of its own.

    python3 gen_inputs.py > inputs.jsonl
"""

import itertools
import json

NAN, INF = float("nan"), float("inf")

TEXTS = [
    "", " ", "   ", "x", "the", "THE of AND", "the lord of the rings", "HELLO world",
    "a tale of two cities", "of mice and men", "to be or not to be", "in the heat of the night",
    "an", "an apple a day", "war and peace and", "The The the THE",
    "o'neil mc-donald 123abc éCOLE", "ß straße OF the ΟΔΟΣ ǆ ﬁ İSTANBUL ŉ", "ΑΣ ΣΑΣ Σ",
    "ǅ ǈ ᾳ ᾼ", "😀 a", "naïve café", "ǰ ΐ ΰ և ẖ ẗ ẘ ẙ ẚ ﬀ ﬃ ﬆ", "ⅰ ⅱ Ⅲ", "ａｂｃ ＤＥＦ",
    "a\x1cb the of\x85x​y", "tab\tseparated\nlines\r\nand\x0bmore\x0cfeeds",
    "  leading and trailing  ", "a  b   c", "in　the of a x", "\x1d\x1e\x1f",
    "日本語のテキスト", "é É", "İ i̇ I ı", "στιγμας ΣΤΙΓΜΑΣ", "ǆungla Ǆ", "1st 2ND 3rd",
]

NUMBERS = [
    0, 1, -1, 7, 12, 999, 1000, -1000, 1234567, -1234567, 10**15, 10**16, 2**53, 2**53 + 1,
    10**22, -(10**22), 10**30, 12345678901234567890, 10**400,
    0.0, -0.0, 0.5, 1.5, 2.5, 3.5, -0.4, -1e-9, 0.125, 0.005, 1.005, 2.675, 1234.5, -1234.5,
    1234567.891, 999.995, 999999.9999999, 1e15, 1e16, 1e21, 1e22, 1e300, 5e-324, 1.7976931348623157e308,
    NAN, INF, -INF,
]
PLACES = [0, 1, 2, 3, 7, 20, 21, -1, 100, True, False, 2.0, 2.5, NAN, 25.5, 1e16, -1e-7, 10**30, None, "2", [2], {}]
SEPS = [",", " ", "", "_", ".", "'", "$1,", "١", None, 7, [1], 2.5, True]
NOT_NUMBERS = [True, False, None, "12", "", [1], {"a": 1}, []]

KV = [
    "a=1\nb = 'two'\n# c=3", "novalue", "", "\n\n", "# only a comment", "a=1", "a = 1", " a=1 ", "a==1",
    "a=", "=x", "a b=1", "9a=1", "_=1", "_9=1", "a9_=1", "it's=1", "x\"y'=1", "a'\"=1", "a\tb=1",
    "k='", "k=''", "k=\"\"", "k='v'", "k=\"v\"", "k='v\"", "k=\"it's\"", "k=' v '", "k='v'x", "k=''''",
    "a=1\na=2\nb=3\na=4", "a=1\r\nb=\"2\"\x0bc=3\x1cd=4\x85e=5 f='", "a=1\rb=2\x0cc=3\x1dd=4\x1ee=5 f=6",
    "a=1\x1fb=2", "  # c\n\n k = v = w ", "a=1\n\nnovalue\nb=2", "a=1\n9=2", "a=1\n  \n# x\nbad key=2",
    "é='q'", "a·b=1", "ℂ=1", "ﱞ=1", "aͺ=1", "ª=1", "ａ=1", "\x00=1", "\x7f=1", "​=1",
    "퟿=1", "\U0001f600=1", "\xad=1", "a =1", " a = v ", "á=1", "́a=1",
    "a‌=1", "a‿=1", "℘=1", "a·=1", "ำ=1", "aำ=1", "゛=1", "a゛=1",
    "日本=語", "πλάτος=3", "a=#not a comment", "#a=1\nb=2", "a=1 # trailing", "a\n\\=1", "class=1", "a-b=1",
    "a.b=1", "$a=1", "a=b=c='d'", "K=V", "k=v\nK=V",
]

WRAP_TEXTS = [
    "", " ", "x", "abc", "ab", "abcdefghij", "the quick brown fox", "the quick brown fox jumps over the lazy dog",
    "a b c d e f", "aa bb cc", "a  b\tc\nd", "日本語のテキスト です", "😀😀😀 😀😀", "ééé x",
    "one two three", "supercalifragilistic is long", "a\x1cb", " lead", "trail ", "abc def",
]
WIDTHS = [1, 2, 3, 4, 5, 9, 10, 11, 80, 0, -1, True, False, 2.0, 2.5, 1.0, 0.5, NAN, INF, -INF, 10**30, None, "3", [1], {}]


def wire(value):
    """NaN and the infinities are not JSON: they cross as the markers docs/wire.md lists."""
    if isinstance(value, float) and value != value:
        return {"$num": "NaN"}
    if isinstance(value, float) and value in (INF, -INF):
        return {"$num": "Infinity" if value > 0 else "-Infinity"}
    if isinstance(value, list):
        return [wire(v) for v in value]
    if isinstance(value, dict):
        return {k: wire(v) for k, v in value.items()}
    return value


def emit(fn, *args):
    print(json.dumps({"fn": fn, "args": [wire(a) for a in args]}, ensure_ascii=False, allow_nan=False))


for text in TEXTS:
    emit("title_case", text)
for bad in [None, 5, 2.5, True, ["a"], {"a": 1}]:
    emit("title_case", bad)
    emit("parse_kv", bad)

for value in NUMBERS:
    emit("format_number", value)
    for places in PLACES:
        emit("format_number", value, places)
for value, places, sep in itertools.product([1234567.891, -1234.5, 1000, 0, 10**22, 999, NAN], [0, 2, 21, None], SEPS):
    emit("format_number", value, places, sep)
for value in NOT_NUMBERS:
    emit("format_number", value)
    emit("format_number", value, 99, None)

for text in KV:
    emit("parse_kv", text)

for text, width in itertools.product(WRAP_TEXTS, WIDTHS):
    emit("wrap", text, width)
for bad in [None, 5, 2.5, True, ["a"], {"a": 1}]:
    for width in [3, 0, None, "3"]:
        emit("wrap", bad, width)
