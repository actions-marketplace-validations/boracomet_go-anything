package port

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"format_go/port/options"
)

// TestRecordedCLI formats every recorded real-file CLI case (go/app-cases) with FormatText
// and requires Prettier's stdout byte for byte, or ErrUnsupported (counted).
func TestRecordedCLI(t *testing.T) {
	dir := filepath.Join("..", "..", "app-cases")
	tomls, _ := filepath.Glob(filepath.Join(dir, "real-*.toml"))
	if len(tomls) == 0 {
		t.Skip("no recorded cases")
	}
	matched, unsupported, wrong := 0, 0, 0
	var unsup []string
	for _, tf := range tomls {
		meta, _ := os.ReadFile(tf)
		if !strings.Contains(string(meta), "status.code = 0") {
			continue
		}
		base := strings.TrimSuffix(tf, ".toml")
		in, _ := os.ReadFile(base + ".stdin")
		want, _ := os.ReadFile(base + ".stdout")
		line := strings.SplitN(string(meta), "\n", 3)[1]
		fp := line[strings.LastIndex(line[:len(line)-2], "\"")+1 : len(line)-2]
		o := options.Defaults()
		o.Filepath = "/x/" + fp
		o.Parser = InferParser(o.Filepath)
		got, err := FormatText(string(in), &o)
		switch {
		case errors.Is(err, options.ErrUnsupported):
			unsupported++
			unsup = append(unsup, filepath.Base(base)+": "+err.Error())
		case err != nil || got != string(want):
			wrong++
			t.Errorf("%s: output differs (err %v)", filepath.Base(base), err)
		default:
			matched++
		}
	}
	for _, u := range unsup {
		t.Log("unsupported:", u)
	}
	t.Logf("matched %d, unsupported %d, wrong %d", matched, unsupported, wrong)
}
