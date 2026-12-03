//! A caller of strsim: ranks names by similarity to a query. It is the same source whether
//! `strsim` is the original crate or its Go port (check.sh switches the dependency).
use strsim::{jaro_winkler, levenshtein, normalized_levenshtein};

fn main() {
    let names = ["Friedrich", "Frederick", "Fritz", "Freddie", "Federico", "Friederike", "Frida", "Fiedler"];
    for query in ["Friedrick", "Freddy", "Rick", "frida", ""] {
        let mut ranked: Vec<(&str, f64, usize, f64)> = names
            .iter()
            .map(|n| (*n, jaro_winkler(query, n), levenshtein(query, n), normalized_levenshtein(query, n)))
            .collect();
        ranked.sort_by(|a, b| b.1.partial_cmp(&a.1).unwrap().then(a.0.cmp(b.0)));
        for (name, jw, lev, norm) in ranked {
            println!("{query:>10} {name:<11} jaro_winkler={jw:.17} levenshtein={lev} normalized={norm:.17}");
        }
    }
}
