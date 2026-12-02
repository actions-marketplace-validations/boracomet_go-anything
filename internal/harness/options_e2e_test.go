package harness_test

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/jsonv"
	_ "github.com/boracomet/go-anything/internal/lang/python"
	_ "github.com/boracomet/go-anything/internal/lang/ts"
	"github.com/boracomet/go-anything/internal/pin"
	"github.com/boracomet/go-anything/internal/process"
)

// `record --pin-clock` and `--sandbox` end to end: bridged through the language plugins,
// recorded with the real python3 and node, ported, built and diffed.

// bridged writes files into a new repository and bridges unit through its language plugin.
func bridged(t *testing.T, files map[string]string, unit string) (root, dir string) {
	t.Helper()
	root = t.TempDir()
	for path, text := range files {
		p := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out, err := bridge.Bridge(bridge.Options{Root: root, Unit: unit})
	if err != nil {
		t.Fatal(err)
	}
	return root, out.ModuleDir
}

const clockPy = `import random
import time
from datetime import date, timedelta


def stamp(tag: str) -> str:
    return f"{tag}@{time.time():.3f}"


def day(offset: int) -> str:
    if abs(offset) > 1000:
        raise ValueError("offset out of range")
    return (date.today() + timedelta(days=offset)).isoformat()


def roll(sides: int) -> int:
    if sides < 1 or sides > 1000:
        raise ValueError("sides must be from 1 to 1000")
    return random.randint(1, sides)


def jitter(x: float) -> float:
    return x + random.random()
`

const clockPyPort = `package port

import (
	"errors"
	"fmt"
	"time"

	"clock_go/pinned"
)

func Stamp(tag string) (string, error) {
	return fmt.Sprintf("%s@%.3f", tag, pinned.NowSecs()), nil
}

func Day(offset int64) (string, error) {
	if offset < -1000 || offset > 1000 {
		return "", errors.New("ValueError: offset out of range")
	}
	now := time.UnixMilli(int64(pinned.NowMs())).UTC()
	return now.AddDate(0, 0, int(offset)).Format("2006-01-02"), nil
}

func Roll(sides int64) (int64, error) {
	if sides < 1 || sides > 1000 {
		return 0, errors.New("ValueError: sides must be from 1 to 1000")
	}
	return 1 + int64(pinned.Randbelow(uint64(sides))), nil
}

func Jitter(x float64) (float64, error) {
	return x + pinned.Random(), nil
}
`

const clockTS = "export function stamp(tag: string): string {\n  return `${tag}@${Date.now()}`\n}\n\n" +
	"export function year(offset: number): number {\n  return new Date().getFullYear() + offset\n}\n\n" +
	"export function roll(sides: number): number {\n  if (!(sides >= 1 && sides <= 1000)) throw new RangeError('sides must be from 1 to 1000')\n" +
	"  return 1 + Math.floor(Math.random() * sides) + Math.floor(Math.random() * sides)\n}\n"

const clockTSPort = `package port

import (
	"errors"
	"math"
	"strconv"
	"time"

	"clock_go/pinned"
)

func Stamp(tag string) (string, error) {
	return tag + "@" + strconv.FormatFloat(pinned.NowMs(), 'f', -1, 64), nil
}

func Year(offset float64) (float64, error) {
	return float64(time.UnixMilli(int64(pinned.NowMs())).UTC().Year()) + offset, nil
}

func Roll(sides float64) (float64, error) {
	if !(sides >= 1 && sides <= 1000) {
		return 0, errors.New("RangeError: sides must be from 1 to 1000")
	}
	return 1 + math.Floor(pinned.Random()*sides) + math.Floor(pinned.Random()*sides), nil
}
`

// A unit that reads the clock and draws random numbers: recorded with `--pin-clock`, ported
// with the helper it writes, its port matches every case; recorded again without the pin, the
// clock moves and the same port no longer does.
func TestAPinnedRecordingAndThePortsHelperAgree(t *testing.T) {
	for _, c := range []struct {
		name, tool, unit, source, port string
		files                          map[string]string
	}{
		{"python", "python3", "clock.py", clockPy, clockPyPort, nil},
		{"ts", "node", "clock.ts", clockTS, clockTSPort, map[string]string{"package.json": `{"type":"module"}`}},
	} {
		t.Run(c.name, func(t *testing.T) {
			need(t, c.tool, "go")
			files := map[string]string{c.unit: c.source}
			for k, v := range c.files {
				files[k] = v
			}
			_, dir := bridged(t, files, c.unit)
			on := true
			rec, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 30, PinClock: &on})
			if err != nil {
				t.Fatal(err)
			}
			if rec.Pinned == nil || *rec.Pinned != pin.Default() || rec.Helper != filepath.Join(dir, "pinned", "pinned.go") {
				t.Fatalf("pinned %+v, helper %q", rec.Pinned, rec.Helper)
			}
			if m, _ := core.ReadManifest(dir); !m.PinClock {
				t.Error("the manifest does not say the recording is pinned")
			}
			cases := readFile(t, filepath.Join(dir, core.CasesFile))
			if !strings.Contains(cases, "@1700000000") {
				t.Fatalf("the clock was not pinned while recording:\n%s", cases)
			}
			writePort(t, dir, c.port)
			mustBuild(t, dir)
			expectAllMatch(t, diff(t, dir))

			// Pinned again, the recording is the same; without the pin it moves.
			if _, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 30}); err != nil {
				t.Fatal(err)
			}
			if readFile(t, filepath.Join(dir, core.CasesFile)) != cases {
				t.Error("a second pinned recording differs from the first")
			}
			off := false
			rec, err = harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 30, PinClock: &off})
			if err != nil {
				t.Fatal(err)
			}
			if rec.Pinned != nil || strings.Contains(readFile(t, filepath.Join(dir, core.CasesFile)), "@1700000000") {
				t.Error("--no-pin-clock still pinned the clock")
			}
			if _, err := os.Stat(filepath.Join(dir, pin.HelperPath)); err != nil {
				t.Error("--no-pin-clock removed the helper the port imports")
			}
			if d := diff(t, dir); d.Failed == 0 {
				t.Error("the port matched an unpinned recording of the clock")
			}
		})
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// A record that fails puts pinned.json and the helper back as they were.
func TestAFailedRecordPutsThePinBack(t *testing.T) {
	need(t, "python3")
	_, dir := bridged(t, map[string]string{"clock.py": clockPy}, "clock.py")
	on := true
	_, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 1, PinClock: &on, Inputs: filepath.Join(dir, "missing.jsonl")})
	if err == nil {
		t.Fatal("recorded with a missing --inputs file")
	}
	for _, rel := range []string{pin.File, pin.HelperPath} {
		if _, err := os.Stat(filepath.Join(dir, rel)); err == nil {
			t.Errorf("%s stayed after a failed record", rel)
		}
	}
}

func sandboxRuns(t *testing.T) {
	t.Helper()
	if _, err := process.SandboxReady(); err != nil {
		t.Skipf("no sandbox here: %v", err)
	}
}

const probePy = `import os
import socket


def ping(port: int) -> str:
    socket.create_connection(("127.0.0.1", port), timeout=5).close()
    return "connected"


def touch(name: str) -> str:
    with open(os.path.join(os.path.dirname(os.path.abspath(__file__)), name), "w") as f:
        f.write("x")
    return "wrote"
`

// outcomeOf is what cases.jsonl holds for fn: its ok value, or `error: ...`.
func outcomeOf(t *testing.T, dir, fn string) string {
	t.Helper()
	cases, err := core.ReadCases(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		if c.Fn != fn {
			continue
		}
		if c.Error != nil {
			return "error: " + *c.Error
		}
		return c.OK.Str()
	}
	t.Fatalf("no case for %s", fn)
	return ""
}

// sandbox.rs `a_sandboxed_unit_recording_has_no_network_and_cannot_write_the_source`.
func TestASandboxedRecordingHasNoNetworkAndCannotWriteTheSource(t *testing.T) {
	need(t, "python3")
	sandboxRuns(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	root, dir := bridged(t, map[string]string{"pyproject.toml": "[project]\nname = \"probe\"\nversion = \"0.1.0\"\n", "probe.py": probePy}, "probe.py")
	inputs := filepath.Join(t.TempDir(), "inputs.jsonl")
	os.WriteFile(inputs, []byte(`{"fn": "ping", "args": [`+strconv.Itoa(port)+`]}`+"\n"+`{"fn": "touch", "args": ["marker.txt"]}`+"\n"), 0o644)
	record := func(sandbox bool) {
		t.Helper()
		if _, err := harness.Record(context.Background(), dir, harness.RecordOptions{Inputs: inputs, Sandbox: sandbox}); err != nil {
			t.Fatal(err)
		}
	}
	record(false)
	if outcomeOf(t, dir, "ping") != "connected" || outcomeOf(t, dir, "touch") != "wrote" {
		t.Fatalf("unsandboxed: %s, %s", outcomeOf(t, dir, "ping"), outcomeOf(t, dir, "touch"))
	}
	marker := filepath.Join(root, "marker.txt")
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	record(true)
	ping, touch := outcomeOf(t, dir, "ping"), outcomeOf(t, dir, "touch")
	if !strings.HasPrefix(ping, "error:") || !strings.HasPrefix(touch, "error:") {
		t.Errorf("sandboxed: ping %q, touch %q", ping, touch)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("the sandboxed original wrote into the source tree")
	}
}

// sandbox.rs `a_sandboxed_fuzz_run_cannot_write_the_source`, at the seam `fuzz` calls: the
// original's side of ReplayRecorded runs in the sandbox under harness.Sandboxed; the port's side
// does not.
func TestASandboxedReplayCannotWriteTheSource(t *testing.T) {
	need(t, "python3", "go")
	sandboxRuns(t)
	touchPy := "import os\n\n\ndef touch(n: int) -> int:\n    try:\n        with open(os.path.join(os.path.dirname(os.path.abspath(__file__)), \"marker.txt\"), \"w\") as f:\n            f.write(\"x\")\n    except OSError:\n        pass\n    return n\n"
	root, dir := bridged(t, map[string]string{"probe.py": touchPy}, "probe.py")
	writePort(t, dir, "package port\n\nfunc Touch(n int64) (int64, error) { return n, nil }\n")
	mustBuild(t, dir)
	marker := filepath.Join(root, "marker.txt")
	inputs := []core.Case{{Fn: "touch", Args: []jsonv.Value{jsonv.IntValue(3)}}}
	replay := func(ctx context.Context) {
		t.Helper()
		r, err := harness.ReplayRecorded(ctx, dir, inputs, core.DiffOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if r.Failed != 0 || len(r.Recorded) != 1 {
			t.Fatalf("%+v", r.Outcome)
		}
	}
	replay(context.Background())
	if err := os.Remove(marker); err != nil {
		t.Fatal("unsandboxed, the original did not write marker.txt")
	}
	ctx, err := harness.Sandboxed(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	replay(ctx)
	if _, err := os.Stat(marker); err == nil {
		t.Error("the sandboxed original wrote into the source tree")
	}
}
