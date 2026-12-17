package php

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/risks"
)

func TestParity62PHPEffectsByRefDefaultsCommentsAndPreg(t *testing.T) {
	// Free function returning by reference stays in PHP (6.1.0).
	byRefSrc := "<?php\nfunction &getRef(array &$a): int { return $a[0]; }\n"
	fns, _ := Read("a.php", []byte(byRefSrc))
	if len(fns) != 1 || !strings.Contains(fns[0].Blocker, "returns by reference") {
		t.Fatalf("free function returning by reference should be blocked: %+v", fns)
	}

	// password_hash stays even with params; password_verify is bridged (#2206).
	pwSrc := "<?php\nfunction h(string $p): string { return password_hash($p, PASSWORD_DEFAULT); }\nfunction v(string $p, string $h): bool { return password_verify($p, $h); }\n"
	fns, _ = Read("pw.php", []byte(pwSrc))
	if !strings.Contains(fns[0].Blocker, "password_hash") {
		t.Errorf("password_hash should stay in PHP: %+v", fns[0])
	}
	if fns[1].Blocker != "" {
		t.Errorf("password_verify should be bridged: %+v", fns[1])
	}

	// Environment, shared state, clock, random, raw streams, vprintf (#2185, #1954, #1823, #1813, #1649, #1533).
	for _, tc := range []struct {
		name, code, want string
	}{
		{"mem_usage", "<?php\nfunction f(int $x): int { return memory_get_usage() + $x; }\n", "environment"},
		{"mem_peak", "<?php\nfunction f(int $x): int { return memory_get_peak_usage() + $x; }\n", "environment"},
		{"loadavg", "<?php\nfunction f(int $x): array { return sys_getloadavg(); }\n", "environment"},
		{"posix_groups", "<?php\nfunction f(int $x): array { return posix_getgroups(); }\n", "environment"},
		{"globals", "<?php\nfunction f(int $x): int { return $GLOBALS['k'] + $x; }\n", "environment"},
		{"realpath", "<?php\nfunction f(string $p): string { return realpath($p); }\n", "environment"},
		{"tz_get", "<?php\nfunction f(int $x): string { return date_default_timezone_get(); }\n", "environment"},
		{"strftime", "<?php\nfunction f(): string { return strftime('%Y'); }\n", "clock or randomness"},
		{"openssl_rand", "<?php\nfunction f(): string { return openssl_random_pseudo_bytes(4); }\n", "clock or randomness"},
		{"new_datetime", "<?php\nfunction f(): int { return (new DateTime())->getTimestamp(); }\n", "clock or randomness"},
		{"hrtime", "<?php\nfunction f(): int { return hrtime(true); }\n", "clock or randomness"},
		{"fwrite_stdout", "<?php\nfunction f(string $s): int { fwrite(STDOUT, $s); return 1; }\n", "prints"},
		{"fputs_stderr", "<?php\nfunction f(string $s): int { fputs(STDERR, $s); return 1; }\n", "prints"},
	} {
		fns, _ := Read("t.php", []byte(tc.code))
		if len(fns) != 1 || !strings.Contains(fns[0].Blocker, tc.want) {
			t.Errorf("%s: got %+v, want blocker containing %q", tc.name, fns, tc.want)
		}
	}

	// Non-matches: $_ENV_CACHE, $_SERVER_URL, $GLOBALS_X (#1969, #1954), $path->realpath, Foo::realpath (#1649),
	// fwrite($fh, $s) (#1813), vprintf captured stdout (#1813).
	pure := strings.Join([]string{
		"<?php",
		"function envLookalike(array $_ENV_CACHE, array $_SERVER_URL, array $GLOBALS_X): int { return count($_ENV_CACHE) + count($_SERVER_URL) + count($GLOBALS_X); }",
		"function memberRealpath(int $x): int { $y = $obj->realpath($x); return Foo::realpath($y); }",
		"function writeHandle(string $s): int { fwrite($fh, $s); return 1; }",
		"function show(string $s): int { vprintf('%s', [$s]); return 1; }",
		"function commented(/* a */ int $x): int { return $x; }",
		"function numDefaults($a = 1_000, $b = 1_000.5, $c = 0xff, $d = -0b1010, $e = 0o17) { return $a; }",
	}, "\n") + "\n"
	fns, _ = Read("pure.php", []byte(pure))
	byName := map[string]lang.Fn{}
	for _, f := range fns {
		byName[f.Name] = f
	}
	for _, nm := range []string{"envLookalike", "memberRealpath", "writeHandle", "show", "commented", "numDefaults"} {
		if byName[nm].Blocker != "" {
			t.Errorf("%s should be bridged, got blocker %q", nm, byName[nm].Blocker)
		}
	}
	if !byName["show"].Prints {
		t.Errorf("vprintf should set Prints=true: %+v", byName["show"])
	}
	wantNum := []string{"int", "number", "int", "int", "int"}
	for i, w := range wantNum {
		if got := byName["numDefaults"].Params[i].TSType; got != w {
			t.Errorf("numDefaults param %d: got %q, want %q", i, got, w)
		}
	}

	// Constant default on free function stays in PHP naming the constant (#1657).
	constSrc := "<?php\nconst LIMIT = 10;\nfunction clamp(int $x, int $max = LIMIT): int { return min($x, $max); }\n"
	fns, _ = Read("c.php", []byte(constSrc))
	if len(fns) != 1 || !strings.Contains(fns[0].Blocker, "LIMIT") {
		t.Errorf("file constant default should block naming LIMIT: %+v", fns)
	}

	// preg_* scanning (#1973): single-quoted $ is not dynamic; preg_quote/preg_last_error ignored; named `pattern:` read.
	pregSafe := "<?php\nfunction ok(string $s): bool {\n    $q = preg_quote($s);\n    $e = preg_last_error();\n    return (bool) preg_match(subject: $s, pattern: '/^[a-z]+$/');\n}\n"
	if facts := scan(pregSafe); len(facts.Risks[risks.DynamicRegex]) != 0 {
		t.Errorf("safe preg_quote + single-quoted named pattern should not flag DynamicRegex: %+v", facts.Risks)
	}
	pregDyn := "<?php\nfunction dyn(string $s, string $p): bool { return (bool) preg_match(subject: $s, pattern: $p); }\n"
	if facts := scan(pregDyn); len(facts.Risks[risks.DynamicRegex]) == 0 {
		t.Errorf("dynamic named pattern should flag DynamicRegex: %+v", facts.Risks)
	}
}

func TestParityComposerReadsPSR0AndSkipsEmptyAutoloadEntries(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "composer.json"), []byte(`{"name":"legacy/pkg","autoload":{"psr-0":{"Legacy\\":"lib/"}},"autoload-dev":{"psr-0":{"Legacy\\Tests\\":"tests/"}}}`), 0o644)
	ws, err := discover(root)
	if err != nil {
		t.Fatal(err)
	}
	p := ws.Packages[0]
	ns, _ := ownNamespaces.Load(namespaceKey(p))
	if p.SrcRoot != "lib" || !reflect.DeepEqual(ns, []string{"Legacy", `Legacy\Tests`}) {
		t.Errorf("%+v %v", p, ns)
	}
	root = t.TempDir()
	os.WriteFile(filepath.Join(root, "composer.json"), []byte(`{"name":"acme/multi","autoload":{"psr-4":{"Empty\\":"","Acme\\":["","src/"]}}}`), 0o644)
	ws, err = discover(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := ws.Packages[0].SrcRoot; got != "src" {
		t.Errorf("src root %q", got)
	}
}

func TestParityForeignNamespaceDoesNotResolveByBasename(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "composer.json"), []byte(`{"name":"acme/app","autoload":{"psr-4":{"App\\":"src/"}}}`), 0o644)
	os.MkdirAll(filepath.Join(root, "src"), 0o755)
	os.WriteFile(filepath.Join(root, "src", "Client.php"), []byte("<?php\nnamespace App;\nclass Client {}\n"), 0o644)
	ws, err := discover(root)
	if err != nil {
		t.Fatal(err)
	}
	ix := lang.NewIndex(ws)
	if r := (Plugin{}).Resolve("src/Fetch.php", `GuzzleHttp\Client`, ix); r.Kind != lang.ToExternal {
		t.Errorf("a foreign namespace: %+v", r)
	}
	if r := (Plugin{}).Resolve("src/Fetch.php", `App\Client`, ix); r.Kind != lang.ToFile {
		t.Errorf("the project's own: %+v", r)
	}
}
