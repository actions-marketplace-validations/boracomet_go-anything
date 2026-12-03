//! Words: counts, the first one, frequencies. Strings are UTF-8 and indexed by bytes.
use std::collections::BTreeMap;

/// How many words, split on whitespace.
pub fn word_count(text: &str) -> usize {
    text.split_whitespace().count()
}

/// The first word, if any.
pub fn first_word(text: &str) -> Option<String> {
    text.split_whitespace().next().map(|w| w.to_string())
}

/// How often each lower-cased word appears.
pub fn word_freq(text: &str) -> BTreeMap<String, i64> {
    let mut out = BTreeMap::new();
    for w in text.split_whitespace() {
        *out.entry(w.to_lowercase()).or_insert(0) += 1;
    }
    out
}

/// The first `n` bytes of the text: panics when `n` is not on a character boundary.
pub fn prefix(text: &str, n: usize) -> String {
    text[..n.min(text.len())].to_string()
}

/// Kept in Rust: prints.
pub fn shout(text: &str) {
    println!("{}", text.to_uppercase());
}
