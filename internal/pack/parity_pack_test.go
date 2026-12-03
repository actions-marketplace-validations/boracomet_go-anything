package pack

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// Ports of rust-anything's src/package.rs and tests/package.rs tests that pack_test.go covers
// only in part.

// every_platform_has_a_unique_key
func TestParityEveryPlatformHasAUniqueKey(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range Platforms {
		if seen[p.Key] {
			t.Fatalf("%s twice", p.Key)
		}
		seen[p.Key] = true
	}
}

// package_refuses_invalid_version_in_dry_run: the version is checked before anything else, a dry
// run included.
func TestParityPackageRefusesAnInvalidVersionInADryRun(t *testing.T) {
	module := fresh(t, "ts-textkit")
	_, err := Package(context.Background(), Options{ModuleDir: module, DryRun: true, Version: "bogus"})
	if err == nil || !strings.Contains(err.Error(), "`bogus` is not a valid package version") {
		t.Fatalf("%v", err)
	}
}

// napi_package_without_a_fallback_says_so: an original that cannot be the fallback (TypeScript)
// ships no fallback/ and says so, and the loader throws where no library fits; `--fallback`
// with `--version` makes the loader require that module under that version.
func TestParityAnNPMPackageWithoutAFallbackSaysSo(t *testing.T) {
	module := fresh(t, "ts-textkit")
	out := filepath.Join(t.TempDir(), "out")
	o, err := Package(context.Background(), Options{ModuleDir: module, Out: out, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range o.Files {
		if strings.HasPrefix(f, "fallback/") {
			t.Fatalf("a fallback ships: %v", o.Files)
		}
	}
	if !hasNote(o, "No fallback") {
		t.Fatalf("%v", o.Notes)
	}
	if index := indexCJS("textkit-go", ""); !strings.Contains(index, "has no Go library") {
		t.Fatal(index)
	}
	with, err := Package(context.Background(), Options{ModuleDir: module, Out: out, DryRun: true, Fallback: "textkit", Version: "9.9.9"})
	if err != nil {
		t.Fatal(err)
	}
	if with.Version != "9.9.9" || hasNote(with, "No fallback") {
		t.Fatalf("%+v", with)
	}
	if index := indexCJS("textkit-go", "textkit"); !strings.Contains(index, `require("textkit")`) {
		t.Fatal(index)
	}
}
