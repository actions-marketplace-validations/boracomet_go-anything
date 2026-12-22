package gate_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/fuzz"
	"github.com/boracomet/go-anything/internal/gate"
	"github.com/boracomet/go-anything/internal/harness"
	_ "github.com/boracomet/go-anything/internal/lang/ts"
	"github.com/boracomet/go-anything/internal/recording"
)

// A port with `>` for the original's `>=` differs on one input. It used to pass record, diff,
// gate and fuzz; now diff refuses it, and gate and fuzz refuse it on a recording from before.
func TestAPortWithGreaterForGreaterOrEqualIsRefused(t *testing.T) {
	for _, c := range []struct {
		lang               core.Lang
		file, source, name string
		param              string
		tools              []string
	}{
		{core.LangTS, "fee.ts", "export function deliveryFee(cents: number): number { if (cents >= 7350) return 0; return 500 }\n", "DeliveryFee", "float64", []string{"go", "gcc", "node", "npm"}},
		{core.LangPython, "fee.py", "FREE = 7350\n\n\ndef delivery_fee(cents: int) -> int:\n    if cents >= FREE:\n        return 0\n    return 500\n", "DeliveryFee", "int64", []string{"go", "gcc", "python3"}},
	} {
		t.Run(string(c.lang), func(t *testing.T) {
			t.Parallel()
			need(t, c.tools...)
			ctx := context.Background()
			repo := t.TempDir()
			write := func(path, text string) {
				t.Helper()
				if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			write(filepath.Join(repo, c.file), c.source)
			plugin, err := core.PluginFor(c.lang)
			if err != nil {
				t.Fatal(err)
			}
			ux, err := plugin.Exports(repo, c.file)
			if err != nil {
				t.Fatal(err)
			}
			out, err := bridge.Scaffold(bridge.Options{Root: repo, Unit: c.file, Lang: c.lang}, ux)
			if err != nil {
				t.Fatal(err)
			}
			mod := out.ModuleDir
			port := func(op string) {
				t.Helper()
				write(filepath.Join(mod, core.PortFile), "// Package port is the Go port of "+c.file+".\npackage port\n\n// "+c.name+" is the delivery fee.\nfunc "+c.name+"(cents "+c.param+") ("+c.param+", error) {\n\tif cents "+op+" 7350 {\n\t\treturn 0, nil\n\t}\n\treturn 500, nil\n}\n")
				if err := (harness.Harness{}).Build(ctx, mod); err != nil {
					t.Fatal(err)
				}
			}
			diff := func() int {
				t.Helper()
				rep, err := harness.Diff(ctx, mod, core.DiffOptions{})
				if err != nil {
					t.Fatal(err)
				}
				return len(rep.Mismatches)
			}
			rec, err := harness.Record(ctx, mod, harness.RecordOptions{Cases: 20})
			if err != nil {
				t.Fatal(err)
			}
			if rec.Boundaries != 3 || len(rec.BoundariesMissed) != 0 {
				t.Fatalf("record: %d cases from boundaries, missed %v", rec.Boundaries, rec.BoundariesMissed)
			}
			if c.lang == core.LangPython {
				acceptWideInts(t, mod, "delivery_fee")
			}
			port(">=")
			if n := diff(); n != 0 {
				t.Fatalf("the right port differs on %d cases", n)
			}
			port(">")
			if n := diff(); n != 1 {
				t.Fatalf("diff found %d differences in the port with `>`, want 1", n)
			}

			// The same recording as it was before record tried the constants.
			cases, err := core.ReadCases(mod)
			if err != nil {
				t.Fatal(err)
			}
			var old strings.Builder
			for _, k := range cases {
				if f, _ := k.Args[0].Float(); f < 7349 || f > 7351 {
					old.Write(append(k.Line(), '\n'))
				}
			}
			write(filepath.Join(mod, core.CasesFile), old.String())
			m, err := core.ReadManifest(mod)
			if err != nil {
				t.Fatal(err)
			}
			hash, files, _ := recording.Fingerprint(mod, m)
			if err := recording.SaveRecordedFrom(mod, m, hash, files, recording.RecordedFrom{Generated: rec.Cases - 3}); err != nil {
				t.Fatal(err)
			}
			if n := diff(); n != 0 {
				t.Fatalf("the old recording already shows the bug (%d cases): this test shows nothing", n)
			}
			seed := uint64(5)
			found, err := fuzz.Run(ctx, fuzz.Options{ModuleDir: mod, Cases: 20, Seed: &seed})
			if err != nil || found.Failed == 0 {
				t.Errorf("fuzz did not find the port's bug: %+v, %v", found, err)
			}
			verdict := gateIt(t, mod)
			if b := find(t, verdict, "boundaries"); b.Status != gate.Warn || !strings.Contains(b.Detail, "cents = 7350") {
				t.Errorf("boundaries on an old recording: %+v", b)
			}
			if h := find(t, verdict, "held-out"); h.Status != gate.Fail || !strings.Contains(h.Detail, "7350") {
				t.Errorf("held-out: %+v", h)
			}
		})
	}
}
