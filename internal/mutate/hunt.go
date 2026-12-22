package mutate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/equiv"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/mismatch"
	"github.com/boracomet/go-anything/internal/shrink"
	"github.com/boracomet/go-anything/internal/stage"
)

// HuntInputs is where `mutate --hunt` writes the inputs that tell surviving changes from the
// port: lines for `record --inputs` or `fuzz --generator`, in the module.
const HuntInputs = ".go-anything/hunt-inputs.jsonl"

const (
	huntCases        = 100
	huntSeed  uint64 = 1
)

// Hunted is what the search for an input that tells a surviving change from the port found.
type Hunted string

const (
	// HuntFound: the port and the changed one both answer, and differently.
	HuntFound Hunted = "found"
	// HuntOnlyFails: the changed port throws, panics or stops where the port answers.
	HuntOnlyFails Hunted = "only_fails"
	// HuntNotFound: they agree on every new input tried.
	HuntNotFound Hunted = "not_found"
	// HuntInconclusive: they could not be compared.
	HuntInconclusive Hunted = "inconclusive"
)

// Hunt is the search for one surviving change.
type Hunt struct {
	Outcome Hunted `json:"outcome"`
	// Tried is the new inputs the port answered steadily, so the two were compared on them.
	Tried int `json:"tried"`
	// Line is the input's line in HuntInputs, 0 when there is none.
	Line int `json:"line,omitempty"`
	// Why says why the outcome is inconclusive.
	Why string `json:"why,omitempty"`
}

func (h *Hunt) text() string {
	switch h.Outcome {
	case HuntFound:
		return fmt.Sprintf("told apart by the input on line %d", h.Line)
	case HuntOnlyFails:
		return fmt.Sprintf("fails on the input on line %d, where the port answers", h.Line)
	case HuntNotFound:
		return fmt.Sprintf("no input found in %d new ones. Others may tell them apart", h.Tried)
	}
	return "the new inputs could not be compared: " + h.Why
}

// hunter compares surviving changes with the unchanged port on inputs the recording lacks.
type hunter struct {
	module, root string
	m            *core.Manifest
	h            core.Harness
	side         func(dir string) equiv.Side
	// left is the time the hunts still have, apart from the time of the trials.
	left time.Duration

	port       equiv.Side
	asked      *equiv.Answered
	signatures *shrink.Signatures
	failed     error
	copy       string
	found      []string
}

func newHunter(module, root string, m *core.Manifest, h core.Harness, opts Options, left time.Duration) (*hunter, error) {
	if err := equiv.Supported("mutate --hunt", m); err != nil {
		return nil, err
	}
	// The inputs of an earlier hunt are about another port: they do not stay beside this one's.
	if err := os.Remove(filepath.Join(module, filepath.FromSlash(HuntInputs))); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	side := opts.side
	if side == nil {
		side = func(dir string) equiv.Side { return equiv.SideOf(dir, m, opts.NodeArgs) }
	}
	return &hunter{module: module, root: root, m: m, h: h, side: side, left: left}, nil
}

func (h *hunter) close() {
	if h != nil && h.copy != "" {
		os.RemoveAll(h.copy)
	}
}

// ready builds the unchanged port in a copy of its own and asks it about the new inputs, once,
// when the first change survives.
func (h *hunter) ready(ctx context.Context) error {
	if h.asked != nil || h.failed != nil {
		return h.failed
	}
	h.failed = func() error {
		dir, err := os.MkdirTemp("", "go-anything-hunt-*")
		if err != nil {
			return err
		}
		h.copy = dir
		if err := stage.Copy(h.module, dir, h.root); err != nil {
			return err
		}
		if err := h.h.Build(ctx, dir); err != nil {
			return err
		}
		recorded, err := core.ReadCases(dir)
		if err != nil {
			return err
		}
		inputs, err := equiv.NewInputs(h.m, h.root, []string{filepath.Join(dir, core.PortDir)}, huntCases, huntSeed, recorded)
		if err != nil {
			return err
		}
		h.port, h.signatures = h.side(dir), shrink.Of(h.m, h.root)
		h.asked, err = h.port.Answered(ctx, inputs)
		return err
	}()
	return h.failed
}

// hunt looks for an input on which the changed port built in dir differs from the port.
func (h *hunter) hunt(parent context.Context, dir string) *Hunt {
	if h.left <= 0 {
		return &Hunt{Outcome: HuntInconclusive, Why: "the time limit was reached"}
	}
	started := time.Now()
	ctx, cancel := context.WithTimeout(parent, h.left)
	defer cancel()
	defer func() { h.left -= time.Since(started) }()
	inconclusive := func(err error) *Hunt {
		why := err.Error()
		if ctx.Err() != nil {
			why = "the time limit was reached"
			h.left = 0
		}
		return &Hunt{Outcome: HuntInconclusive, Why: why}
	}
	if err := h.ready(ctx); err != nil {
		return inconclusive(err)
	}
	tried := len(h.asked.Cases)
	if tried == 0 {
		return &Hunt{Outcome: HuntInconclusive, Why: "the port answered none of the new inputs steadily"}
	}
	mutant := h.side(dir)
	compared, err := mutant.Compare(ctx, h.asked)
	if err != nil {
		return inconclusive(err)
	}
	if len(compared.Differ) == 0 {
		return &Hunt{Outcome: HuntNotFound, Tried: tried}
	}
	out := &Hunt{Outcome: HuntOnlyFails, Tried: tried}
	input := harness.InputOf(h.asked.Cases[compared.Differ[0].Index])
	// An input on which the changed port still answers shows what the change does to a result;
	// one it only fails on is second best.
	if i := slices.IndexFunc(compared.Differ, func(d equiv.Difference) bool {
		return answers(h.asked.Cases[d.Index], d.Answer)
	}); i >= 0 {
		out.Outcome = HuntFound
		input = equiv.Smaller(ctx, h.port, mutant, h.signatures, h.asked, compared.Differ[i], answers)
	}
	line := input.Value().String()
	at := slices.Index(h.found, line)
	if at < 0 {
		at = len(h.found)
		h.found = append(h.found, line)
	}
	out.Line = at + 1
	return out
}

// answers: the changed port returned a value where it differs from the port, or threw another error
// where the port throws too. One that throws, panics or stops where the port returns only fails.
func answers(c core.Case, a harness.Answer) bool {
	if a.Left != "" {
		return false
	}
	want, got := harness.Expected(c), harness.Actual(c, a)
	if !c.IsScenario() {
		return answered(want, got)
	}
	steps, now := want.Items(), got.Items()
	if got.Kind() != jsonv.Array || len(steps) != len(now) {
		return false
	}
	for i := range now {
		if !answered(steps[i], now[i]) {
			return false
		}
	}
	return true
}

func answered(want, got jsonv.Value) bool {
	if _, ok := got.Get("ok"); ok {
		return true
	}
	_, throws := want.Get("error")
	_, threw := got.Get("error")
	return throws && threw && (mismatch.ErrorClass(got) != "GoPanic" || want.String() == got.String())
}

// save writes the inputs found into the module and says how to record them.
func (h *hunter) save(rep *Report) error {
	if len(h.found) == 0 {
		return nil
	}
	file := filepath.Join(h.module, filepath.FromSlash(HuntInputs))
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(file, []byte(strings.Join(h.found, "\n")+"\n"), 0o644); err != nil {
		return err
	}
	rep.HuntInputs = file
	rep.Keep = keepCommand(h.module, file)
	return nil
}

// keepCommand builds the port, which `fuzz` asks for, records the inputs with the original and adds
// them to the recording. `fuzz` runs its generator without a shell, so printing a file needs a
// program: `cat`, or cmd's `type`.
func keepCommand(module, file string) string {
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
	show := quote("cat " + quote(file))
	if runtime.GOOS == "windows" && os.Getenv("MSYSTEM") == "" {
		quote = func(s string) string { return `"` + s + `"` }
		show = quote("cmd /c type '" + file + "'")
	}
	return fmt.Sprintf("%[1]s build %[2]s && %[1]s fuzz %[2]s --generator %[3]s --explore-states 0 --keep=all", core.Name, quote(module), show)
}
