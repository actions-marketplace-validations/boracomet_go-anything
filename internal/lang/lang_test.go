package lang

import "testing"

func pkg(dir, src string) Package { return Package{Name: "pkg", Dir: dir, SrcRoot: src} }

// Issue #786: the id becomes the unit's name and its column in the plan, so a file one folder
// deeper has to keep its folder.
func TestAUnitIsItsFolderUnderTheSourceRoot(t *testing.T) {
	p := pkg("packages/app", "packages/app/src")
	for file, want := range map[string]string{
		"packages/app/src/text/a.ts":      "packages/app/src/text/",
		"packages/app/src/text/deep/a.ts": "packages/app/src/text/deep/",
		// A file at the source root is its own unit, never an empty id.
		"packages/app/src/a.ts": "packages/app/src/a.ts",
	} {
		if got := UnitID(p, file); got != want {
			t.Errorf("UnitID(%q) = %q, want %q", file, got, want)
		}
	}
}

func TestAUnitFallsBackToThePackageFolder(t *testing.T) {
	if got := UnitID(pkg("packages/app", "packages/app"), "packages/app/text/a.ts"); got != "packages/app/text/" {
		t.Errorf("got %q", got)
	}
	// A file at the repository root has no folder and stays itself.
	if got := UnitID(pkg("", ""), "a.ts"); got != "a.ts" {
		t.Errorf("got %q", got)
	}
}

func TestNormalizesPaths(t *testing.T) {
	if got, ok := Normalize("a/./b/../c"); !ok || got != "a/c" {
		t.Errorf("got %q %v", got, ok)
	}
	if _, ok := Normalize("../x"); ok {
		t.Error("a path that leaves the root normalized")
	}
}
