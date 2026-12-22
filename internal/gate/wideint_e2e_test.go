package gate_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/build"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/gate"
	"github.com/boracomet/go-anything/internal/harness"
)

// Python's int has no size: `record` tries integers outside int64, so a port that takes int64 fails
// until its parameter is a *big.Int or a person accepts exactly that difference
// (rust-anything's tests/loop.rs, `python_int_arguments_outside_i64_are_caught`).

const pyRemainder = "def remainder(n: int, *, offset: int = 0) -> int:\n    return (n + offset) % 100\n"

const goRemainderInt64 = `package port

func Remainder(n int64, offset int64) (int64, error) {
	r := (n%100 + offset%100) % 100
	if r < 0 {
		r += 100
	}
	return r, nil
}
`

const goRemainderBig = `package port

import "math/big"

func Remainder(n *big.Int, offset *big.Int) (int64, error) {
	return new(big.Int).Mod(new(big.Int).Add(n, offset), big.NewInt(100)).Int64(), nil
}
`

func wxPort(t *testing.T, mod, src string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(mod, core.PortFile), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := bridge.Refresh(mod); err != nil {
		t.Fatal(err)
	}
	if _, err := build.Build(t.Context(), mod); err != nil {
		t.Fatal(err)
	}
}

func wxDiff(t *testing.T, mod string) *harness.Outcome {
	t.Helper()
	d, err := harness.Diff(t.Context(), mod, core.DiffOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestAnInt64PortOfAPythonIntFailsUntilItIsWidenedOrAccepted(t *testing.T) {
	_, mod := pxBuild(t, pxPort{lang: core.LangPython, source: pyRemainder, port: goRemainderInt64, cases: 20})
	recorded := pxRead(t, filepath.Join(mod, core.CasesFile))
	// Three values for the positional parameter, three for the keyword-only one.
	if n := strings.Count(recorded, `"$int":"9223372036854775808"`); n < 2 {
		t.Fatalf("%d cases with 2^63, want one per parameter:\n%s", n, recorded)
	}

	d := wxDiff(t, mod)
	if d.Failed != 6 || !strings.Contains(d.Hint, "*big.Int") || !strings.Contains(d.Hint, "int-beyond-int64") {
		t.Fatalf("%d of %d cases differ, want the 6 outside int64; hint: %s", d.Failed, d.Total, d.Hint)
	}
	c := pxCheck(t, pxGate(t, mod, 20, nil), "behavior")
	if c.Status != gate.Fail || !strings.Contains(c.Detail, "*big.Int") {
		t.Errorf("gate does not name the way out: %v %s", c.Status, c.Detail)
	}

	known := filepath.Join(mod, core.KnownDiffsFile)
	entry := `{"fn": "remainder", "when": "int-beyond-int64", "reason": "real inputs are small"}` + "\n"
	if err := os.WriteFile(known, []byte(entry), 0o644); err != nil {
		t.Fatal(err)
	}
	if d = wxDiff(t, mod); d.Failed != 0 || d.Accepted != 6 {
		t.Errorf("one line does not accept them: %d failed, %d accepted", d.Failed, d.Accepted)
	}

	// The same line hides nothing else: a port wrong for one small value still fails.
	wxPort(t, mod, strings.Replace(goRemainderInt64, "\tif r < 0 {", "\tif n == 7 {\n\t\treturn r + 1, nil\n\t}\n\tif r < 0 {", 1))
	if d = wxDiff(t, mod); d.Failed == 0 || d.Accepted != 6 {
		t.Errorf("the entry hid a wrong answer: %d failed, %d accepted", d.Failed, d.Accepted)
	}
	// And a port that takes the wide value and answers wrong is no refusal.
	wxPort(t, mod, strings.Replace(goRemainderBig, "big.NewInt(100)).Int64()", "big.NewInt(100)).Int64() + int64(n.BitLen()/64)", 1))
	if d = wxDiff(t, mod); d.Failed == 0 || d.Accepted != 0 {
		t.Errorf("the entry hid a wrong answer to a wide value: %d failed, %d accepted", d.Failed, d.Accepted)
	}

	if err := os.Remove(known); err != nil {
		t.Fatal(err)
	}
	wxPort(t, mod, goRemainderBig)
	if d = wxDiff(t, mod); d.Failed != 0 || d.Accepted != 0 || d.Hint != "" {
		t.Errorf("a *big.Int port: %d of %d cases differ: %+v", d.Failed, d.Total, d.Mismatches)
	}
	seed := pxSeed
	if c := pxCheck(t, pxGate(t, mod, 50, &seed), "held-out"); c.Status == gate.Fail {
		t.Errorf("held-out: %s", c.Detail)
	}
	if _, err := os.Stat(filepath.Join(mod, "goany", "bigint.go")); err != nil {
		t.Error(err)
	}
	wxPort(t, mod, goRemainderInt64)
	if _, err := os.Stat(filepath.Join(mod, "goany", "bigint.go")); err == nil {
		t.Error("refresh left goany/bigint.go behind in a module that no longer uses it")
	}
}
