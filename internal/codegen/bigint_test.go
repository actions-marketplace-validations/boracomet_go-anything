package codegen

import (
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

func TestWidenIntsKeepsTheRestOfTheType(t *testing.T) {
	for in, want := range map[string]string{
		"int": "pyint", "int | undefined": "pyint | undefined", "int[][]": "pyint[][]",
		"Record<string, int>": "Record<string, pyint>", "string": "string", "uint": "uint", "pyint": "pyint",
		"'int' | 'x'": "'int' | 'x'",
	} {
		if got := WidenInts(core.LangPython, in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
	if got := WidenInts(core.LangTS, "int"); got != "int" {
		t.Error("only Python's int has no size here: " + got)
	}
}

// A module carries goany/bigint.go only when its port names a *big.Int, so nothing changes for the
// others.
func TestOnlyAModuleWithABigIntCarriesItsFile(t *testing.T) {
	m := &core.Manifest{Language: core.LangPython, ModuleName: "m-go",
		Exports: []core.Export{{Name: "f", File: "m.py", Params: []core.Param{{Name: "n", TSType: "int"}}, Returns: "int"}}}
	files, err := GeneratedGoFiles(m)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := files["goany/bigint.go"]; ok {
		t.Error("an int64 port carries goany/bigint.go")
	}
	m.Exports[0].Params[0].TSType = "pyint | undefined"
	if files, err = GeneratedGoFiles(m); err != nil {
		t.Fatal(err)
	}
	if string(files["goany/bigint.go"]) != string(BigIntFile) || !strings.Contains(string(files["wire.go"]), "goany.OptBigInt") {
		t.Errorf("wire.go:\n%s", files["wire.go"])
	}
	port, err := PortGo(m)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(port), "func F(n *big.Int) (int64, error)") || !strings.Contains(string(port), `"math/big"`) {
		t.Errorf("port.go:\n%s", port)
	}
}
