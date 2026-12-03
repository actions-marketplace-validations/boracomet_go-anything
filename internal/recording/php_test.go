package recording

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/syntax"
)

// A required helper is part of what a recording was made from: change it and the recording is
// stale; change a file the unit does not require and it is not.
func TestAChangedPHPHelperMakesTheRecordingStale(t *testing.T) {
	root := t.TempDir()
	write := func(name, text string) {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("src/calc.php", "<?php\nrequire_once __DIR__ . '/helper.php';\nrequire 'lib/more.php';\nfunction calc(int $n): int { return double($n) + 1; }\n")
	write("src/helper.php", "<?php\nfunction double(int $n): int { return $n * 2; }\n")
	write("lib/more.php", "<?php\n")
	write("src/other.php", "<?php\n$x = 1;\n")
	moduleDir := filepath.Join(root, "go", "calc-go")
	if err := os.MkdirAll(moduleDir, 0o755); err != nil {
		t.Fatal(err)
	}
	m := &core.Manifest{Schema: core.ManifestSchema, Root: "../..", Unit: "src/calc.php", Language: core.LangPHP, ModuleName: "calc-go"}
	hash, files, ok := Fingerprint(moduleDir, m)
	if !ok || files != 2 {
		t.Fatalf("%d files hashed, want the unit and its helper (`lib/more.php` is relative to the include path, not the file)", files)
	}
	if err := SaveRecordedFrom(moduleDir, m, hash, files, RecordedFrom{}); err != nil {
		t.Fatal(err)
	}
	write("src/other.php", "<?php\n$x = 2;\n")
	if why := Stale(moduleDir, m); why != "" {
		t.Errorf("a file the unit does not require made it stale: %s", why)
	}
	write("src/helper.php", "<?php\nfunction double(int $n): int { return $n * 3; }\n")
	if Stale(moduleDir, m) == "" {
		t.Error("a changed helper left the recording fresh")
	}
}

func TestPHPSourceFacts(t *testing.T) {
	src, ok := Sources.Lookup(core.LangPHP)
	if !ok {
		t.Fatal("PHP has no Source")
	}
	if !src.UsesRegex("<?php preg_match('/a/', $s);") || src.UsesRegex("<?php strlen($s);") || src.KeywordArguments() || src.IntsForFloats() {
		t.Error("the regex, keyword and int facts of PHP")
	}
	if g, ok := Grammar("src/a.php"); !ok || g != syntax.PHP {
		t.Errorf("Grammar = %v, %v", g, ok)
	}
	if LangOfFile("x.PHP") != core.LangPHP {
		t.Error("LangOfFile")
	}
}
