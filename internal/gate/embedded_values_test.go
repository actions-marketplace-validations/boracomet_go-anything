package gate

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

const embedsCatalog = "package port\n\nimport _ \"embed\"\n\n//go:embed catalog.txt\nvar catalog string\n"

// embedCheck is the runtime check of a port that embeds catalog, beside an original whose source
// is original.
func embedCheck(t *testing.T, original, catalog string, lines ...string) Check {
	t.Helper()
	repo, mod := newPort(t)
	cases := parityCases(t, mod, lines...)
	writeFile(t, filepath.Join(repo, "textkit.py"), original)
	writeFile(t, filepath.Join(mod, "port", "catalog.txt"), catalog)
	writeFile(t, filepath.Join(mod, "port", "catalog.go"), embedsCatalog)
	m := mustManifest(t, mod)
	sources, err := SourceOriginal{}.SourceFiles(m, mod)
	if err != nil {
		t.Fatal(err)
	}
	return runtimeCheck(mod, m, loadFiles(t, mod), cases, sourceText(sources))
}

// gate.rs `an_included_file_the_original_spells_out_passes_the_runtime_check` and the tests after
// it (#2858): the values an embedded data file holds and the original's source spells out are the
// unit's data; a table of answers the original never spells out still fails.
func TestAnEmbeddedFileMayHoldWhatTheOriginalSpellsOut(t *testing.T) {
	numbers := []string{`{"fn":"f","args":[1],"ok":7.123456}`, `{"fn":"f","args":[2],"ok":14.246912}`, `{"fn":"f","args":[3],"ok":-21.370368}`}
	words := []string{`{"fn":"f","args":[1],"ok":"format_helper"}`, `{"fn":"f","args":[2],"ok":"say \"hi\" <b>\n"}`, `{"fn":"f","args":[3],"ok":"größere Zahl"}`}
	scientific := []string{
		`{"fn":"f","args":[1],"ok":1234567}`, `{"fn":"f","args":[2],"ok":14246912}`, `{"fn":"f","args":[3],"ok":21370368}`,
		`{"fn":"f","args":[4],"ok":"1.234567e6"}`, `{"fn":"f","args":[5],"ok":"1.4246912e7"}`, `{"fn":"f","args":[6],"ok":"2.1370368e7"}`,
	}
	for _, c := range []struct {
		name, original, catalog string
		lines                   []string
		holds                   string // "" when the check passes
	}{
		{"numbers it spells out", "TABLE = {1: 7.123456, 2: 14.246912, 3: -21.370368}\n", "1=7.123456\n2=14.246912\n3=-21.370368\n", numbers, ""},
		{"numbers it computes", "def f(x):\n    return x * 7\n", "1=7.123456\n2=14.246912\n3=-21.370368\n", numbers, "3 recorded values"},
		{"one of three numbers", "BASE = 7.123456\n", "1=7.123456\n2=14.246912\n3=-21.370368\n", numbers, ""},
		{"inside longer numbers", "A = [17.123456, 14.2469125, 121.370368]\n", "7.123456\n14.246912\n-21.370368\n", numbers, "3 recorded values"},
		{"strings it spells out", "A = ['format_helper', 'say \"hi\" <b>\\n', 'größere Zahl']\nB = \"say \\\"hi\\\" <b>\\n\"\n", "format_helper\nsay \"hi\" <b>\n\ngrößere Zahl\n", words, ""},
		{"inside longer names", "A = [format_helper_v2, xformat_helper, größere Zahlen]\n", "format_helper\nsay \"hi\" <b>\n\ngrößere Zahl\n", words, "3 recorded values"},
		{"another spelling of the number", "A = [1234567, 14246912, 21370368]\n", "1.234567e6\n1.4246912e7\n2.1370368e7\n", scientific, "3 recorded values"},
	} {
		got := embedCheck(t, c.original, c.catalog, c.lines...)
		if c.holds == "" && got.Status != Pass || c.holds != "" && (got.Status != Fail || !strings.Contains(got.Detail, "holds "+c.holds)) {
			t.Errorf("%s: want %q, got %+v", c.name, c.holds, got)
		}
	}
}

// gate.rs `an_included_file_spelled_out_in_a_utf16le_original_passes_the_runtime_check`.
func TestAUTF16OriginalSpellsItsValuesOutToo(t *testing.T) {
	units := utf16.Encode([]rune("\ufeffTABLE = [7.123456, 14.246912, 21.370368]\n"))
	for name, order := range map[string]binary.AppendByteOrder{"little endian": binary.LittleEndian, "big endian": binary.BigEndian} {
		var data []byte
		for _, u := range units {
			data = order.AppendUint16(data, u)
		}
		c := embedCheck(t, string(data), "7.123456\n14.246912\n21.370368\n",
			`{"fn":"f","args":[1],"ok":7.123456}`, `{"fn":"f","args":[2],"ok":14.246912}`, `{"fn":"f","args":[3],"ok":21.370368}`)
		if c.Status != Pass {
			t.Errorf("%s: %+v", name, c)
		}
	}
}

// The whole gate and the check before `enable` both hand the original's source to the check.
func TestGateAndEnableLetACatalogOfTheOriginalsOwnTextThrough(t *testing.T) {
	repo, mod := newPort(t)
	writeFile(t, filepath.Join(mod, "port", "catalog.go"), embedsCatalog)
	writeFile(t, filepath.Join(mod, "port", "catalog.txt"), "excellent result\npassing result\nfailing result\n")
	if held := loadRecorded(fixtureCases(t, mod)).valuesIn("excellent result\npassing result\nfailing result\n", ""); held != 3 {
		t.Fatalf("the recording holds %d of the catalog's texts, want 3", held)
	}
	runtimeOf := func() (Check, string) {
		t.Helper()
		out := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
		pre, err := EnablePreflight(mod, true, withHarness(&fakeHarness{}))
		if err != nil {
			t.Fatal(err)
		}
		return checkOf(t, out, "runtime"), strings.Join(pre.Problems, "\n")
	}
	if c, problems := runtimeOf(); c.Status != Pass || strings.Contains(problems, "runtime: ") {
		t.Errorf("a catalog of the original's own texts: %+v\nenable: %s", c, problems)
	}
	source := readFile(t, filepath.Join(repo, "textkit.py"))
	if err := os.WriteFile(filepath.Join(repo, "textkit.py"), []byte(strings.ReplaceAll(source, " result\"", "\" + \" result\"")), 0o644); err != nil {
		t.Fatal(err)
	}
	if c, problems := runtimeOf(); c.Status != Fail || !strings.Contains(problems, "holds 3 recorded values") {
		t.Errorf("texts the original only computes: %+v\nenable: %s", c, problems)
	}
}
