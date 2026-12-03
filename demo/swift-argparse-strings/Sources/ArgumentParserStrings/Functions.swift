// Free-function entry points over the string helpers of apple/swift-argument-parser
// (`StringExtensions.swift` next to this file, copied unchanged: Apache License 2.0 with Runtime
// Library Exception, see LICENSE-swift-argument-parser.txt).
//
// The helpers are methods of an extension of `StringProtocol`, and a go-anything unit is a file
// of top-level functions, so each function here calls the helper of the same name and does
// nothing else. These are what the Go port replaces.
//
// One thing is added: an indent above `maxIndent` spaces stops the program at once. Without it,
// `String(repeating: " ", count: 2_147_483_647)` makes Swift allocate gigabytes and run for tens of
// seconds, which neither `record` nor `gate`'s time limits can tell from a hang.

let maxIndent = 1_000_000

/// Wraps `text` to `columns` columns, indenting every wrapped line by `wrappingIndent`.
public func wrapped(_ text: String, to columns: Int, wrappingIndent: Int = 0) -> String {
    precondition(wrappingIndent <= maxIndent, "the indent is above \(maxIndent) spaces")
    return text.wrapped(to: columns, wrappingIndent: wrappingIndent)
}

/// `text` with the camel-case words split by `separator`: `myURLProperty` is `my_url_property`.
public func convertedToSnakeCase(_ text: String, separator: String = "_") -> String {
    return text.convertedToSnakeCase(separator: separator.first ?? "_")
}

/// The Levenshtein distance between two strings, counted in characters.
public func editDistance(_ text: String, to target: String) -> Int {
    return text.editDistance(to: target)
}

/// `text` prefixed in the style (kebab, snake or camel case) it is written in.
public func addingPrefixWithAutodetectedStyle(_ text: String, prefix: String) -> String {
    return text.addingPrefixWithAutodetectedStyle(prefix)
}

/// `text` with every non-empty line indented by `n` spaces.
public func indentingEachLine(_ text: String, by n: Int) -> String {
    precondition(n <= maxIndent, "the indent is above \(maxIndent) spaces")
    return text.indentingEachLine(by: n)
}

/// `text` with every line but the first indented by `n` spaces.
public func hangingIndentingEachLine(_ text: String, by n: Int) -> String {
    precondition(n <= maxIndent, "the indent is above \(maxIndent) spaces")
    return text.hangingIndentingEachLine(by: n)
}
