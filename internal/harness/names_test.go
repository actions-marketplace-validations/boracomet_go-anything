package harness_test

import (
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
)

// go_names.rs (#2855): functions whose names are not ASCII are bridged, build, and answer through
// the original's own names. `名前` has no upper case, so its Go function is X名前; C keeps its symbol
// (Go's C side can export `é`, which a Rust library cannot).
func TestFunctionsWhoseNamesAreNotASCIIReachThePort(t *testing.T) {
	need(t, "go")
	for _, c := range []struct {
		name, tool, unit string
		files            map[string]string
		bodies           map[string]string
	}{
		{"python", "python3", "n.py", map[string]string{
			"pyproject.toml": pnatPyproject("n"),
			"n.py": "def é(x: bool) -> bool:\n    return not x\n\n\ndef 名前(s: str) -> str:\n    return s + '!'\n\n\n" +
				"def 数える(ñ: str, 名: str) -> str:\n    return 名 + ñ\n",
		}, map[string]string{"é": "return !x, nil", "名前": `return s + "!", nil`, "数える": "return 名 + ñ, nil"}},
		{"typescript", "node", "src/n.ts", map[string]string{
			"package.json": `{"name":"n","version":"1.0.0","type":"module"}`,
			"src/n.ts": "export function é(x: number): number { return x + 1 }\nexport function 名前(s: string): string { return s + '!' }\n" +
				"export function 数える(ñ: string, 名: string): string { return 名 + ñ }\n",
		}, map[string]string{"é": "return x + 1, nil", "名前": `return s + "!", nil`, "数える": "return 名 + ñ, nil"}},
		{"c", "cc", "src/n.c", map[string]string{
			"src/n.c": "int é(int x) { return x / 2; }\nint 数(int ñ) { return ñ / 3; }\nint plain(int x) { return x / 4; }\n",
		}, map[string]string{"é": "return x / 2, nil", "数": "return ñ / 3, nil", "plain": "return x / 4, nil"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			need(t, c.tool)
			t.Parallel()
			dir := pnatBridge(t, pnatProject(t, "names-"+c.name, c.files), c.unit, bridge.Options{})
			if rec := pnatRecord(t, dir, 10, ""); rec.Cases == 0 {
				t.Fatalf("%+v", rec)
			}
			pnatFill(t, dir, c.bodies)
			pnatAllMatch(t, pnatBuildDiff(t, dir))
			// The calls reach the port: a wrong answer of `é` is seen.
			port := pnatPort(t, dir)
			wrong := map[string][2]string{"python": {"return !x, nil", "return x, nil"}, "typescript": {"x + 1", "x + 2"}, "c": {"x / 2", "x / 5"}}[c.name]
			writePort(t, dir, strings.Replace(port, wrong[0], wrong[1], 1))
			if d := pnatBuildDiff(t, dir); d.Failed == 0 {
				t.Errorf("a wrong é passes: %d/%d", d.Passed, d.Total)
			}
		})
	}
}
