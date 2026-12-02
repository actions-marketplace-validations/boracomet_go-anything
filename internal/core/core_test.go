package core

import (
	"errors"
	"testing"
)

func TestCaseRoundTrip(t *testing.T) {
	for _, line := range []string{
		`{"fn":"slugify","args":["a..b","é"],"kwargs":{"max_length":42},"ok":"aéb","post":true}`,
		`{"fn":"chunk","args":[[42,9223372036854775807],-100],"error":"ValueError: size must be positive"}`,
		`{"fn":"push","args":[[1],2],"ok":null,"args_after":[[1,2],2],"stdout":"pushed\n","post":true,"future":{"x":1}}`,
	} {
		c, err := ParseCase([]byte(line))
		if err != nil {
			t.Fatalf("ParseCase(%s): %v", line, err)
		}
		if got := string(c.Line()); got != line {
			t.Errorf("round trip\n got %s\nwant %s", got, line)
		}
	}
}

func TestCaseErrors(t *testing.T) {
	for _, line := range []string{
		`[]`,
		`{"args":[],"ok":1}`,
		`{"fn":"f","args":[]}`,
		`{"fn":"f","args":[],"ok":1,"error":"E: x"}`,
		`{"fn":"f","args":{},"ok":1}`,
	} {
		if _, err := ParseCase([]byte(line)); err == nil {
			t.Errorf("ParseCase(%s) succeeded", line)
		}
	}
}

func TestErrorClass(t *testing.T) {
	c, err := ParseCase([]byte(`{"fn":"f","args":[],"error":"ValueError: size: must be positive"}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.ErrorClass(); got != "ValueError" {
		t.Errorf("ErrorClass = %q", got)
	}
}

func TestManifestRoundTrip(t *testing.T) {
	dir := t.TempDir()
	m := &Manifest{
		Root: "../..", Unit: "src/textkit/", Language: LangPython, Kind: BridgeCShared,
		ModuleName: "textkit-go",
		Exports: []Export{{Name: "slugify", File: "src/textkit/words.py", Line: 9, Returns: "string",
			Params: []Param{{Name: "text", TSType: "string"}}}},
	}
	if err := m.Write(dir); err != nil {
		t.Fatal(err)
	}
	got, err := ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.Schema != ManifestSchema || got.Exports[0].Params[0].TSType != "string" {
		t.Errorf("read back %+v", got)
	}
}

func TestSeamsAnswerNotImplemented(t *testing.T) {
	if _, err := PluginFor(Lang("cobol")); !errors.Is(err, ErrNotImplemented) {
		t.Errorf("PluginFor: %v", err)
	}
}
