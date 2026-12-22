package enable_test

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/build"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable"
	"github.com/boracomet/go-anything/internal/enable/enabletest"
	"github.com/boracomet/go-anything/internal/harness"
)

const pairsPy = `from collections import namedtuple

Pair = namedtuple("Pair", "a")


def pair(x: bool) -> Pair:
    return Pair(x)


def flip(x: bool) -> bool:
    return not x
`

const pairsGo = `package port

import "pairs_go/goany"

// Pair returns the recorded plain data.
func Pair(x bool) (goany.Value, error) {
	return goany.Object(goany.Member{Key: "$tuple", Value: goany.Array(goany.Bool(x))}), nil
}

func Flip(x bool) (bool, error) { return !x, nil }
`

// A port that returns the recorded plain data matches every case, and callers got a plain tuple
// for the named one. The switch-on is refused without --force, --partial switches on the rest, and
// a function that is on already stays on.
func TestAFunctionThatReturnedAnInstanceIsNotSwitchedOnUnnoticed(t *testing.T) {
	enabletest.Need(t, "python3", "go")
	root, dir, _ := penUnit(t, map[string]string{"pairs.py": pairsPy}, "pairs.py")
	penWrite(t, filepath.Join(dir, core.PortFile), pairsGo)
	ctx := context.Background()
	if _, err := harness.Record(ctx, dir, harness.RecordOptions{Cases: 4}); err != nil {
		t.Fatal(err)
	}
	if _, err := build.Build(ctx, dir); err != nil {
		t.Fatal(err)
	}
	original := filepath.Join(root, "pairs.py")
	const said = "`pair` returned an instance of `Pair`"

	for _, opts := range []enable.RunOptions{{}, {Only: []string{"pair"}}} {
		_, err := enable.Run(ctx, dir, opts)
		if err == nil || !strings.Contains(err.Error(), said) || !strings.Contains(err.Error(), "--keep pair") || !strings.Contains(err.Error(), "--force") {
			t.Errorf("%+v: %v", opts, err)
		}
		if penRead(t, original) != pairsPy {
			t.Fatalf("%+v: the original was edited", opts)
		}
	}

	run := func(opts enable.RunOptions, functions ...string) *enable.Switched {
		t.Helper()
		on, err := enable.Run(ctx, dir, opts)
		if err != nil {
			t.Fatalf("%+v: %v", opts, err)
		}
		if !slices.Equal(on.Functions, functions) {
			t.Errorf("%+v switched on %v, want %v", opts, on.Functions, functions)
		}
		return on
	}
	says := func(lines []string, parts ...string) {
		t.Helper()
		if !slices.ContainsFunc(lines, func(line string) bool {
			return !slices.ContainsFunc(parts, func(p string) bool { return !strings.Contains(line, p) })
		}) {
			t.Errorf("no line says %q: %q", parts, lines)
		}
	}
	run(enable.RunOptions{Only: []string{"flip"}}, "flip")
	on := run(enable.RunOptions{Partial: true}, "flip")
	says(on.Skipped, "pair: returned an instance of `Pair`", "kept in the original")

	// The unit is on, but not this function: that is a new switch.
	if _, err := enable.Run(ctx, dir, enable.RunOptions{}); err == nil || !strings.Contains(err.Error(), said) {
		t.Errorf("a unit partly on: %v", err)
	}
	on = run(enable.RunOptions{Force: true}, "pair", "flip")
	says(on.Notes, "FORCED past a failing check: instance results", said)
	on = run(enable.RunOptions{}, "pair", "flip")
	says(on.Notes, "on already", said, "--keep pair")
	on = run(enable.RunOptions{Partial: true}, "pair", "flip")
	says(on.Notes, "on already", said)

	penDisable(t, dir)
	if penRead(t, original) != pairsPy {
		t.Error("disable did not give the original back")
	}
}

// With nothing else to switch on, --partial says why.
func TestPartialSaysWhyNothingIsLeftToSwitchOn(t *testing.T) {
	enabletest.Need(t, "python3", "go")
	_, dir, _ := penUnit(t, map[string]string{"pairs.py": strings.Split(pairsPy, "\n\ndef flip")[0] + "\n"}, "pairs.py")
	penWrite(t, filepath.Join(dir, core.PortFile), strings.Split(pairsGo, "\nfunc Flip")[0])
	ctx := context.Background()
	if _, err := harness.Record(ctx, dir, harness.RecordOptions{Cases: 4}); err != nil {
		t.Fatal(err)
	}
	if _, err := enable.Run(ctx, dir, enable.RunOptions{Partial: true}); err == nil || !strings.Contains(err.Error(), "pair: returned an instance of `Pair`") {
		t.Errorf("%v", err)
	}
}
