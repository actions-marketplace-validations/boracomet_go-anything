package recording

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// 5.3.0 (#1883, #1884): the closure of a TS unit's imports follows the tsconfig `paths` that apply
// to each import and the files the resolver tries (`./x.mjs` for `x.mts`, `./dir` for
// `dir/index.mts`), and lists each file once however many files import each other.
func TestParity62PostTypeScriptClosureFollowsPathsAndExtensions(t *testing.T) {
	root := t.TempDir()
	write := func(name, text string) {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("tsconfig.json", `{"compilerOptions":{"baseUrl":".","paths":{"@lib/*":["libs/*/src"]}}}`)
	write("src/unit.ts", "import { a } from '@lib/kit'\nimport { b } from './mod.mjs'\nimport { c } from './dir'\nexport const x = a + b + c\n")
	write("libs/kit/src/index.ts", "import { u } from '../../../src/unit'\nexport const a = 1\n")
	write("src/mod.mts", "export const b = 2\n")
	write("src/dir/index.mts", "export const c = 3\n")
	write("src/unrelated.ts", "export const z = 1\n")
	got := ImportedClosure(core.LangTS, root, []string{filepath.Join(root, "src/unit.ts")})
	var rel []string
	for _, f := range got {
		r, _ := filepath.Rel(root, f)
		rel = append(rel, filepath.ToSlash(r))
	}
	sort.Strings(rel)
	if want := "libs/kit/src/index.ts,src/dir/index.mts,src/mod.mts,src/unit.ts"; strings.Join(rel, ",") != want {
		t.Errorf("closure %v, want %s", rel, want)
	}
}
