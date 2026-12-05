package php

import (
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/risks"
)

func phpBlocker(t *testing.T, src string) string {
	t.Helper()
	fns, _ := Read("src/x.php", []byte(src))
	if len(fns) != 1 {
		t.Fatalf("%d functions read from %q", len(fns), src)
	}
	return fns[0].Blocker
}

// rust-anything src/lang/effects.rs: PHP's clock reads (#1419), shuffles and random picks
// (#1360), environment reads (#1478), a method through `->` or `::` that is not the global
// function (#1397), and a space before the parenthesis.
func TestPHPClockRandomnessAndEnvironment(t *testing.T) {
	for _, body := range []string{"sys_get_temp_dir() . $x", "getmypid() . $x", "get_current_user() . $x", "php_uname('n') . $x", "getenv ('HOME') . $x"} {
		if r := phpBlocker(t, "<?php\nfunction f($x) { return "+body+"; }\n"); !strings.Contains(r, "reads the environment") {
			t.Errorf("%s: %q", body, r)
		}
	}
	for _, body := range []string{"time()", "\\time()", "gmdate('Y')", "strtotime('tomorrow')", "mktime()", "getdate()[0]",
		"str_shuffle('abcdef')", "bin2hex(random_bytes(8))", "lcg_value()", "time ()", "idate('Y')"} {
		if r := phpBlocker(t, "<?php\nfunction stamp() { return "+body+"; }\n"); !strings.Contains(r, "reads the clock or randomness") {
			t.Errorf("%s: %q", body, r)
		}
	}
	for _, body := range []string{"Calendar::time()", "Calendar ::time()", "$this->clock-> time()"} {
		if r := phpBlocker(t, "<?php\nfunction stamp() { return "+body+"; }\n"); r != "" {
			t.Errorf("%s: %q", body, r)
		}
	}
	cases := []struct {
		code string
		risk risks.Risk
	}{
		{"<?php\nfunction f() { return gmdate('Y'); }\n", risks.ClockAndRandom},
		{"<?php\nfunction f() { return strtotime('tomorrow'); }\n", risks.ClockAndRandom},
		{"<?php\nfunction f(array $a) { return $a[array_rand($a)]; }\n", risks.ClockAndRandom},
		{"<?php\nfunction f(array $a) { shuffle($a); return $a; }\n", risks.ClockAndRandom},
		{"<?php\nfunction f() { return str_shuffle('abcdef'); }\n", risks.ClockAndRandom},
		{"<?php\nfunction f() { return lcg_value(); }\n", risks.ClockAndRandom},
		{"<?php\nfunction f() { return sys_get_temp_dir(); }\n", risks.SharedState},
	}
	for _, c := range cases {
		if facts := (Plugin{}).Scan("x.php", c.code); len(facts.Risks[c.risk]) == 0 {
			t.Errorf("%s: %v", c.code, facts.Risks)
		}
	}
	for _, c := range []struct {
		code string
		risk risks.Risk
	}{
		{"<?php\nfunction stamp(Request $request): string {\n    return $request->date('from')->format('Y-m-d');\n}\n", risks.ClockAndRandom},
		{"<?php\nfunction label(Config $config): string {\n    return $config->getenv('LABEL');\n}\n", risks.SharedState},
		{"<?php\nfunction stamp(Request $request): string {\n    return $request-> date('from');\n}\n", risks.ClockAndRandom},
		{"<?php\nfunction stamp(Request $request): string {\n    return $request\n        ->date('from');\n}\n", risks.ClockAndRandom},
	} {
		if facts := (Plugin{}).Scan("src/report.php", c.code); len(facts.Risks[c.risk]) != 0 {
			t.Errorf("%s: %v", c.code, facts.Risks)
		}
	}
}
