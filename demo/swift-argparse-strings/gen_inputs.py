"""The calls `record --inputs` is given: the examples from the library's own documentation and the
edges of each function (grapheme clusters, canonical equivalence, Unicode case, the calls on
which Swift stops). Run: python3 gen_inputs.py > inputs.jsonl"""
import json

TEXTS = [
    "", "a", "hello world", "the quick brown fox jumps over the lazy dog", "line one\nline two\n\nline four",
    "emoji 👍🏽 and 🇹🇷 flags", "éclair au café", "日本語のテキスト です", "a  b   c", "x" * 40,
    "trailing space ", " leading", "tab\tseparated words here", "a\r\nb c\r\nd", "ünïcödé straße",
]


def call(fn, *args):
    print(json.dumps({"fn": fn, "args": list(args)}, ensure_ascii=False))


for text in TEXTS:
    for columns, indent in [(10, 0), (5, 2), (80, 0), (12, 4), (1, 0), (3, 3), (0, 0), (-1, 0), (6, 6)]:
        call("wrapped", text, columns, indent)
    for n in [0, 2, 4, -1]:
        call("indentingEachLine", text, n)
        call("hangingIndentingEachLine", text, n)

for text in ["", "a", "myProperty", "myURLProperty", "URLSession", "HTTPServer2Go", "ABC", "already_snake", "Hello World",
             "ÄpfelÖl", "İstanbul", "ΣΑΣ", "camelCase_withUnderscore", "x-Y", "NSURLConnection", "éAccent"]:
    call("convertedToSnakeCase", text, "_")
    call("convertedToSnakeCase", text, "-")
    call("convertedToSnakeCase", text, "")
    call("convertedToSnakeCase", text, "😀")

PAIRS = [("kitten", "sitting"), ("bar", "baz"), ("", ""), ("", "abc"), ("abc", ""), ("same", "same"), ("flaw", "lawn"),
         ("é", "é"), ("👍🏽", "👍"), ("🇹🇷", "🇹🇷🇹🇷"), ("ünï", "uni"), ("日本語", "日本"), ("Saturday", "Sunday"),
         ("a" * 30, "b" * 30), ("prefix-common-suffix", "prefix-other-suffix"), ("ΣΑΣ", "σασ")]
for a, b in PAIRS:
    call("editDistance", a, b)
    call("editDistance", b, a)

for text in ["", "hello", "hello_there", "hello-there", "helloThere", "Hello", "HELLO", "a_b-c", "éclair", "ÉCLAIR", "1abc"]:
    for prefix in ["my", "", "X", "é"]:
        call("addingPrefixWithAutodetectedStyle", text, prefix)
