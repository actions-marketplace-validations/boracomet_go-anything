package cache_test

// Parity with rust-anything's src/cache.rs unit tests that have a Go meaning (see DECISIONS.md 8).

import (
	"path/filepath"
	"testing"

	"github.com/boracomet/go-anything/internal/cache"
)

// The reference's `sizes_read_as_people_write_them`, its values exactly.
func TestParitySizesReadAsPeopleWriteThem(t *testing.T) {
	for in, want := range map[int64]string{
		512: "512 B", 1536: "1.5 KB", 3 * 1024 * 1024 * 1024: "3.0 GB", 1_048_575: "1.0 MB",
		1_073_741_823: "1.0 GB", 1_048_000: "1023.4 KB", 1023: "1023 B", 1024: "1.0 KB",
	} {
		if got := cache.Human(in); got != want {
			t.Errorf("Human(%d) = %q, want %q", in, got, want)
		}
	}
}

// The reference's `clean_missing_folder_reports_not_exists_and_not_removed`: the folder only
// `--force` empties is GOCACHE here; when it does not exist, nothing is removed, with or without
// --force, and in a dry run.
func TestParityCleanOfAMissingGoCacheReportsNothingRemoved(t *testing.T) {
	repo, _ := repoWithBuilds(t)
	missing := filepath.Join(t.TempDir(), "missing-dir")
	t.Setenv("GOCACHE", missing)
	for _, opts := range []cache.Options{
		{Path: repo, Cache: true, DryRun: true},
		{Path: repo, Cache: true, Force: true, DryRun: true},
		{Path: repo, Cache: true, Force: true},
	} {
		c, err := cache.Clean(opts)
		if err != nil {
			t.Fatal(err)
		}
		if c.GoCache != nil || c.GoCacheKept != missing+" does not exist: nothing to remove" {
			t.Errorf("%+v: %+v", opts, c)
		}
		for _, it := range c.Items {
			if it.What == "go-cache" {
				t.Errorf("%+v: the missing cache is listed", opts)
			}
		}
	}
}
