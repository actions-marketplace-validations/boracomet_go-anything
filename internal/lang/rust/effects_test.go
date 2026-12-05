package rust

import (
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/risks"
)

func keptOf(t *testing.T, src string) string {
	t.Helper()
	fns, err := Functions([]byte(src))
	if err != nil || len(fns) != 1 {
		t.Fatalf("%v: %d functions in %q", err, len(fns), src)
	}
	return fns[0].Kept
}

// Rust's clock, randomness and environment reads, after rust-anything's Go lists: a function that
// reads the environment stays in Rust, and so does one that takes nothing and reads the clock.
func TestRustClockRandomnessAndEnvironment(t *testing.T) {
	for _, body := range []string{`std::env::var("HOME").unwrap_or_default() + x`, `env::temp_dir().display().to_string() + x`,
		`format!("{}{}", std::process::id(), x)`, `format!("{:?}{}", std::env::current_dir (), x)`} {
		if r := keptOf(t, "pub fn f(x: String) -> String {\n    "+body+"\n}\n"); !strings.Contains(r, "reads the environment") {
			t.Errorf("%s: %q", body, r)
		}
	}
	for _, body := range []string{"SystemTime::now().duration_since(UNIX_EPOCH).unwrap().as_secs()", "std::time::Instant::now().elapsed().as_secs()",
		"rand::random::<u64>()", "rand::thread_rng().gen()", "chrono::Utc::now().timestamp() as u64", "SystemTime::now ().elapsed().unwrap().as_secs()"} {
		if r := keptOf(t, "pub fn f() -> u64 {\n    "+body+"\n}\n"); !strings.Contains(r, "reads the clock or randomness") {
			t.Errorf("%s: %q", body, r)
		}
	}
	for _, src := range []string{
		"pub fn f(x: u64) -> u64 {\n    x + SystemTime::now().elapsed().unwrap().as_secs()\n}\n",
		"pub fn f() -> u64 {\n    // Instant::now() is not called here\n    let s = \"env::var(\";\n    s.len() as u64\n}\n",
		"pub fn f() -> u64 {\n    myenv::var(1)\n}\n",
		"pub fn f() -> u64 {\n    let s = r#\"SystemTime::now()\"#;\n    s.len() as u64\n}\n",
	} {
		if r := keptOf(t, src); r != "" {
			t.Errorf("%s: %q", src, r)
		}
	}
	facts := (Plugin{}).Scan("lib.rs", "pub fn f() -> u64 {\n    let a = std::env::var(\"A\").is_ok() as u64;\n    a + Instant::now().elapsed().as_secs()\n}\n")
	if len(facts.Risks[risks.SharedState]) == 0 || len(facts.Risks[risks.ClockAndRandom]) == 0 {
		t.Errorf("the scan lists %v", facts.Risks)
	}
}
