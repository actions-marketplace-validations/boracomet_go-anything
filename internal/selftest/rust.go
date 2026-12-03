package selftest

import "github.com/boracomet/go-anything/internal/core"

func init() {
	registerOriginal(spec{
		lang: core.LangRust, dir: "rust", unit: "src/lib.rs", source: rustOriginal,
		scoreGo: "int64", scoreTS: "int", errPrefix: "Err: ", wrongPrefix: "panic: ", wholeFloats: true,
		project: "Cargo.toml", projectText: "[package]\nname = \"selftest-unit\"\nversion = \"0.1.0\"\nedition = \"2021\"\n",
		runtime: "cargo",
		toolchainMissing: func() string {
			for _, p := range []string{"cargo", "rustc"} {
				if !onPath(p) {
					return p + " missing (Rust)"
				}
			}
			return ""
		},
	})
}

// rustOriginal is the built-in original in Rust: an Err for the error paths, as a Rust library
// writes them (the driver records it as `Err: message`).
const rustOriginal = `pub fn shout(text: &str) -> Result<String, String> {
    if text.is_empty() {
        return Err("text must not be empty".to_string());
    }
    Ok(format!("{text}!"))
}

pub fn grade(score: i64) -> Result<String, String> {
    if score < 0 {
        return Err("score must not be negative".to_string());
    }
    if score >= 90 {
        return Ok("excellent result".to_string());
    }
    if score >= 60 {
        return Ok("passing result".to_string());
    }
    Ok("failing result".to_string())
}

pub fn half(x: f64) -> f64 {
    x / 2.0
}
`
