// A caller of the library's functions, unchanged: compiled with the original sources it prints
// what the original answers, compiled with the generated wrapper in place of Functions.swift it
// prints what the Go port answers. check.sh compares the two.

let texts = ["", "hello world this is a test", "line one\nline two\n\nline four", "emoji 👍🏽 and 🇹🇷 flags", "e\u{301}clair au cafe\u{301}", "myURLProperty", "helloThere"]

for text in texts {
    print("wrapped", wrapped(text, to: 10).debugDescription, wrapped(text, to: 8, wrappingIndent: 2).debugDescription)
    print("snake", convertedToSnakeCase(text).debugDescription, convertedToSnakeCase(text, separator: "-").debugDescription)
    print("prefix", addingPrefixWithAutodetectedStyle(text, prefix: "my").debugDescription)
    print("indent", indentingEachLine(text, by: 3).debugDescription, hangingIndentingEachLine(text, by: 3).debugDescription)
}
for (a, b) in [("kitten", "sitting"), ("é", "e\u{301}"), ("👍🏽", "👍"), ("", "abc")] {
    print("distance", editDistance(a, to: b))
}
