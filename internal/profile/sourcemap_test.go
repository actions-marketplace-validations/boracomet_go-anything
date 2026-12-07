package profile

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func parseMap(t *testing.T, json string) *sourceMap {
	t.Helper()
	m, err := parseSourceMap(json, "/repo/dist")
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestVLQNumbersDecode(t *testing.T) {
	for in, want := range map[string]int64{"A": 0, "C": 1, "D": -1, "gB": 16, "2H": 123, "+/D": 2047, "//D": -2047} {
		got, rest, err := vlq(in)
		if err != nil || got != want || rest != "" {
			t.Errorf("%s: %d %q %v, want %d", in, got, rest, err, want)
		}
	}
	if _, _, err := vlq("g"); err == nil {
		t.Error("a number that ends inside itself is an error")
	}
}

func TestAPositionMapsToTheGreatestSegmentAtOrBeforeIt(t *testing.T) {
	// Line 0: column 0 -> src/a.ts 0:0, column 9 -> 2:4. Line 1: nothing. Line 2: column 2 maps
	// to no source.
	m := parseMap(t, `{"version":3,"sources":["../src/a.ts"],"names":[],"mappings":"AAAA,SAEI;;E"}`)
	at := func(line, col int) (int, int, bool) {
		o, ok := m.original(line, col)
		return o.line, o.column, ok
	}
	for _, c := range []struct {
		line, col, wl, wc int
		ok                bool
	}{
		{0, 0, 0, 0, true}, {0, 8, 0, 0, true}, {0, 9, 2, 4, true}, {0, 40, 2, 4, true},
		{1, 3, 2, 4, true},  // a line with no segment takes the line above
		{2, 0, 2, 4, true},  // before the line's first segment
		{2, 5, 0, 0, false}, // a segment that maps to no source
	} {
		l, col, ok := at(c.line, c.col)
		if ok != c.ok || l != c.wl || col != c.wc {
			t.Errorf("(%d,%d): %d:%d %v, want %d:%d %v", c.line, c.col, l, col, ok, c.wl, c.wc, c.ok)
		}
	}
	if o, _ := m.original(0, 9); o.file != filepath.FromSlash("/repo/src/a.ts") {
		t.Errorf("file %s", o.file)
	}
}

func TestSourcesJoinTheSourceRootAndLeaveURLsOut(t *testing.T) {
	m := parseMap(t, `{"version":3,"sourceRoot":"../src/","sources":["a.ts","webpack://app/b.ts",null,"c%20d.ts"],"mappings":"AAAA,CCAA,CEAA"}`)
	want := []string{filepath.FromSlash("/repo/src/a.ts"), "", "", filepath.FromSlash("/repo/src/c d.ts")}
	for i, w := range want {
		if m.sources[i] != w {
			t.Errorf("source %d = %q, want %q", i, m.sources[i], w)
		}
	}
	if _, ok := m.original(0, 1); ok {
		t.Error("a source that is not a file maps to nothing")
	}
}

func TestMapsThisCannotReadSayWhy(t *testing.T) {
	for json, why := range map[string]string{
		`{"version":3,"sections":[]}`:                           "index map",
		`{"version":2,"sources":[],"mappings":""}`:              "version 2",
		`{"version":3,"sources":["a.ts"],"mappings":"AACA,AA"}`: "2 fields",
		`{"version":3,"sources":["a.ts"],"mappings":"ACAA"}`:    "source 1 of a list of 1",
		"not json": "not JSON",
	} {
		if _, err := parseSourceMap(json, "/repo"); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: %v, want %q", json, err, why)
		}
	}
}

func TestSourcesOnTheIgnoreListAreMarked(t *testing.T) {
	m := parseMap(t, `{"version":3,"sources":["a.ts","vendor/lib.js"],"ignoreList":[1],"mappings":"AAAA,CCAA"}`)
	if o, _ := m.original(0, 0); o.ignored {
		t.Error("a.ts is not ignored")
	}
	if o, _ := m.original(0, 1); !o.ignored {
		t.Error("vendor/lib.js is on the ignore list")
	}
}

func TestTheCrossSitePrefixIsSkipped(t *testing.T) {
	m := parseMap(t, ")]}'\n{\"version\":3,\"sources\":[\"a.ts\"],\"mappings\":\"AAAA\"}")
	if _, ok := m.original(0, 0); !ok {
		t.Error("the map is read past its prefix")
	}
}

func TestAScriptNamesItsMapInItsLastComment(t *testing.T) {
	for in, want := range map[string]string{
		"x();\n//# sourceMappingURL=a.js.map\n":                                     "a.js.map",
		"//@ sourceMappingURL=old.map":                                              "old.map",
		"//# sourceMappingURL=first.map\ny();\n  //# sourceMappingURL=last.map  \n": "last.map",
		"const s = '//# sourceMappingURL=x';":                                       "",
		"x();":                                                                      "",
	} {
		if got := mappingURL(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAnInlineMapIsRead(t *testing.T) {
	dir := tmp(t)
	json := `{"version":3,"sources":["../src/a.ts"],"sourcesContent":["export const a = 1;\n"],"mappings":"AAAA"}`
	put(t, filepath.Join(dir, "dist/a.js"), "exports.a = 1;\n//# sourceMappingURL=data:application/json;charset=utf-8;base64,"+
		base64.StdEncoding.EncodeToString([]byte(json))+"\n")
	put(t, filepath.Join(dir, "src/a.ts"), "export const a = 1;\n")
	m, err := sourceMapForScript(filepath.Join(dir, "dist/a.js"))
	if err != nil || m == nil {
		t.Fatalf("%v %v", m, err)
	}
	o, ok := m.original(0, 0)
	if !ok || o.file != filepath.Join(dir, "src/a.ts") {
		t.Fatalf("%+v", o)
	}
	if c, known := m.changed(o.source); !known || c {
		t.Errorf("unchanged source: changed=%v known=%v", c, known)
	}
	put(t, filepath.Join(dir, "src/a.ts"), "export const a = 2;\n")
	if c, known := m.changed(o.source); !known || !c {
		t.Errorf("edited source: changed=%v known=%v", c, known)
	}
}

func TestAScriptWithoutACommentHasNoMapEvenBesideOne(t *testing.T) {
	dir := tmp(t)
	put(t, filepath.Join(dir, "a.js"), "exports.a = 1;\n")
	put(t, filepath.Join(dir, "a.js.map"), `{"version":3,"sources":["a.ts"],"mappings":"AAAA"}`)
	put(t, filepath.Join(dir, "b.js"), "//# sourceMappingURL=missing.map\n")
	put(t, filepath.Join(dir, "c.js"), "//# sourceMappingURL=https://cdn.example/c.map\n")
	if m, err := sourceMapForScript(filepath.Join(dir, "a.js")); m != nil || err != nil {
		t.Errorf("no comment, no map: %v %v", m, err)
	}
	if _, err := sourceMapForScript(filepath.Join(dir, "b.js")); err == nil || !strings.Contains(err.Error(), "its map `missing.map` cannot be read") {
		t.Errorf("missing: %v", err)
	}
	if _, err := sourceMapForScript(filepath.Join(dir, "c.js")); err == nil || !strings.Contains(err.Error(), "not in a file") {
		t.Errorf("remote: %v", err)
	}
}

func TestPathsNormaliseWithoutTheFileSystem(t *testing.T) {
	if got := normalizePath("/repo/dist/../src/./a.ts"); got != filepath.FromSlash("/repo/src/a.ts") {
		t.Error(got)
	}
}

// cpuNodeAt is a `.cpuprofile` node at a 1-based line.
func cpuNodeAt(id uint64, name, url string, line, col int64, children ...uint64) cpuNode {
	n := cpuNode{ID: id, HitCount: 1, Children: children}
	n.CallFrame.FunctionName, n.CallFrame.URL, n.CallFrame.LineNumber, n.CallFrame.ColumnNumber = name, url, line-1, col
	return n
}

func TestCompiledFramesAreReportedAtTheSourceTheirMapNames(t *testing.T) {
	root := tmp(t)
	// dist/a.js: one source, which changed since the build; line 1 of the script is line 2 of
	// src/a.ts (0-based).
	put(t, filepath.Join(root, "dist/a.js"), "\"use strict\";\nfunction f() {}\n//# sourceMappingURL=a.js.map\n")
	put(t, filepath.Join(root, "dist/a.js.map"), `{"version":3,"sources":["../src/a.ts"],"sourcesContent":["// as built\n"],"mappings":";AAEA"}`)
	put(t, filepath.Join(root, "src/a.ts"), "// edited since\n\nexport function f() {}\n")
	// dist/bundle.js: its own source and a library on the ignore list.
	put(t, filepath.Join(root, "dist/bundle.js"), "function own() {}\nfunction lib() {}\n//# sourceMappingURL=bundle.js.map\n")
	put(t, filepath.Join(root, "dist/bundle.js.map"), `{"version":3,"sources":["../src/b.ts","../vendor/lib.js"],"ignoreList":[1],"mappings":"AAAA;ACAA"}`)
	put(t, filepath.Join(root, "src/b.ts"), "export function own() {}\n")
	put(t, filepath.Join(root, "vendor/lib.js"), "function lib() {}\n")
	// dist/c.js names a map that is not there.
	put(t, filepath.Join(root, "dist/c.js"), "function c() {}\n//# sourceMappingURL=gone.map\n")
	url := func(f string) string { return "file://" + filepath.ToSlash(filepath.Join(root, f)) }
	p := &cpuProfile{StartTime: 0, EndTime: 5000, Samples: make([]int, 5), Nodes: []cpuNode{
		cpuNodeAt(1, "(root)", "", 0, 0, 2, 4, 6),
		cpuNodeAt(2, "", url("dist/a.js"), 1, 0, 3),
		cpuNodeAt(3, "f", url("dist/a.js"), 2, 2),
		cpuNodeAt(4, "own", url("dist/bundle.js"), 1, 1, 5),
		cpuNodeAt(5, "lib", url("dist/bundle.js"), 2, 1),
		cpuNodeAt(6, "c", url("dist/c.js"), 1, 1),
	}}
	functions := map[key]*acc{}
	maps := &scriptMaps{}
	mergeCPUProfileMapped(root, p, functions, new(float64), maps)
	got := map[key]bool{}
	for k := range functions {
		got[k] = true
	}
	for _, k := range []key{{"dist/c.js", "c", 1}, {"src/a.ts", "(anonymous):1", 1}, {"src/a.ts", "f", 3}, {"src/b.ts", "own", 1}} {
		if !got[k] {
			t.Errorf("missing %+v in %v", k, got)
		}
		delete(got, k)
	}
	if len(got) != 0 {
		t.Errorf("the library on the ignore list is dropped, nothing else is left over: %v", got)
	}
	sum := maps.summary()
	if len(sum) != 3 {
		t.Fatalf("%+v", sum)
	}
	a, b, c := sum[0], sum[1], sum[2]
	if a.Script != "dist/a.js" || len(a.Sources) != 1 || a.Sources[0] != "src/a.ts" || len(a.ChangedSinceBuild) != 1 || a.ChangedSinceBuild[0] != "src/a.ts" || a.Unmapped != "" {
		t.Errorf("an edited source is named: %+v", a)
	}
	if b.Script != "dist/bundle.js" || len(b.Sources) != 1 || b.Sources[0] != "src/b.ts" || len(b.ChangedSinceBuild) != 0 {
		t.Errorf("a library is not a source: %+v", b)
	}
	if c.Script != "dist/c.js" || len(c.Sources) != 0 || !strings.Contains(c.Unmapped, "its map `gone.map` cannot be read") {
		t.Errorf("a missing map says so: %+v", c)
	}
}

func TestEachUnusableMapSaysWhyAndLeavesTheFrameAtTheCompiledFile(t *testing.T) {
	root := tmp(t)
	cases := map[string]struct{ script, map_, why string }{
		"index":  {"function f() {}\n//# sourceMappingURL=f.js.map\n", `{"version":3,"sections":[]}`, "index map"},
		"remote": {"function f() {}\n//# sourceMappingURL=https://cdn.example/f.map\n", "", "not in a file"},
		"gone":   {"function f() {}\n//# sourceMappingURL=gone.map\n", "", "cannot be read"},
		"nosrc":  {"function f() {}\n//# sourceMappingURL=nosrc.js.map\n", `{"version":3,"sources":["../src/missing.ts"],"mappings":"AAAA"}`, "which is not on this machine"},
	}
	for name, c := range cases {
		put(t, filepath.Join(root, "dist", name+".js"), c.script)
		if c.map_ != "" {
			put(t, filepath.Join(root, "dist", map[bool]string{true: "f.js.map", false: name + ".js.map"}[name == "index"]), c.map_)
		}
		maps := &scriptMaps{}
		at := maps.place(root, "dist/"+name+".js", 0, 0)
		if at.file != "" || at.library {
			t.Errorf("%s: left at the compiled file, got %+v", name, at)
		}
		sum := maps.summary()
		if len(sum) != 1 || !strings.Contains(sum[0].Unmapped, c.why) {
			t.Errorf("%s: %+v, want a reason with %q", name, sum, c.why)
		}
	}
}
