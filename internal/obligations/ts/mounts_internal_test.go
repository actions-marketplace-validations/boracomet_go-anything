package ts

import "testing"

// Port of the unit tests of rust-anything's ts/mounts.rs (`join_tests`): how each framework joins a
// prefix and a path, and how fastify composes plugin prefixes. They are pure functions.

func joined(t *testing.T, k rtKit, prefix, path string) (string, bool) {
	t.Helper()
	return rtJoin(k, prefix, path)
}

func TestEachFrameworkJoinsItsOwnWay(t *testing.T) {
	for _, c := range []struct {
		kit    rtKit
		prefix string
		path   string
		want   string
		ok     bool
	}{
		{rtKitExpress, "/api", "/users", "/api/users", true},
		{rtKitExpress, "/api/", "/users", "/api/users", true},
		{rtKitExpress, "/api", "/", "/api", true},
		{rtKitExpress, "/api", "*", "", false},
		{rtKitKoa, "/api", "/", "/api", true},
		{rtKitKoa, "/api/", "/x", "/api//x", true},
		{rtKitFastify, "/v1", "/", "/v1", true},
		{rtKitFastify, "/v1/", "/b", "/v1/b", true},
		{rtKitFastify, "/v1", "*", "", false},
		{rtKitFastify, "v1", "/b", "/v1/b", true},
		{rtKitFastify, "v1", "/", "/v1", true},
		{rtKitFastify, "", "/", "/", true},
		{rtKitHono, "/books", "/", "/books", true},
		{rtKitHono, "/api", "*", "/api/*", true},
		{rtKitKoa, "", "/x", "/x", true},
	} {
		got, ok := joined(t, c.kit, c.prefix, c.path)
		if got != c.want || ok != c.ok {
			t.Errorf("join(%v, %q, %q) = %q, %v; want %q, %v", c.kit, c.prefix, c.path, got, ok, c.want, c.ok)
		}
	}
	if got := rtMergePath("api", "x"); got != "/api/x" {
		t.Errorf("merge_path(api, x) = %q", got)
	}
	if got := rtMergePath("/api/", "/x"); got != "/api/x" {
		t.Errorf("merge_path(/api/, /x) = %q", got)
	}
}

// nested is the path of a route under fastify plugins, given from the inside to the outside.
func nested(path string, innerToOuter ...string) (string, bool) {
	trail := rtTrail{path: path}
	for _, prefix := range innerToOuter {
		var ok bool
		if trail, ok = trail.under(rtKitFastify, prefix); !ok {
			return "", false
		}
	}
	return trail.render(), true
}

func TestFastifyComposesPluginPrefixesBeforeJoiningTheRoute(t *testing.T) {
	for _, c := range []struct {
		path   string
		prefix []string
		want   string
		ok     bool
	}{
		{"/c", []string{"x", "v1"}, "/v1/x/c", true},
		{"/c", []string{"/x", "/v1"}, "/v1/x/c", true},
		{"/c", []string{"/x", "/v1/"}, "/v1/x/c", true},
		{"/c", []string{"/x/", "v1"}, "/v1/x/c", true},
		// An inner plugin under `/`: the trailing slash stays, fastify serves `/v1/` not `/v1`.
		{"/", []string{"/", "v1"}, "/v1/", true},
		{"/", []string{"/", "/v1"}, "/v1/", true},
		{"/c", []string{"/", "/v1"}, "/v1/c", true},
		{"/", []string{"x", "v1"}, "/v1/x", true},
		// A plugin without a prefix changes nothing, wherever it is.
		{"/c", []string{"", "x", "", "v1", ""}, "/v1/x/c", true},
		{"/", []string{"", ""}, "/", true},
		{"/", []string{"/"}, "/", true},
		// fastify 4 and 5 do not join `/v1/` and `x` the same way: no path is composed.
		{"/c", []string{"x", "/v1/"}, "", false},
		{"/c", []string{"x/", "/"}, "", false},
		{"/c", []string{"x", "", "v1/"}, "", false},
		{"*", []string{"v1"}, "", false},
		{"*", []string{""}, "*", true},
	} {
		got, ok := nested(c.path, c.prefix...)
		if got != c.want || ok != c.ok {
			t.Errorf("nested(%q, %q) = %q, %v; want %q, %v", c.path, c.prefix, got, ok, c.want, c.ok)
		}
	}
	if got := rtFastifyPath([]string{"/a/", "/b"}, "/c"); got != "/a/b/c" {
		t.Errorf("fastify_path = %q", got)
	}
}
