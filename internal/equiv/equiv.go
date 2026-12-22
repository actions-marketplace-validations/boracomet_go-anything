package equiv

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/boracomet/go-anything/internal/build"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/shrink"
	"github.com/boracomet/go-anything/internal/stage"
	"github.com/boracomet/go-anything/internal/state"
)

const (
	// DefaultCases is the new inputs per function, besides those around the constants.
	DefaultCases = 100
	// DefaultSeed draws them.
	DefaultSeed uint64 = 1
	// maxShown is how many differences are listed, one for each function.
	maxShown = 5
)

// Options are `equiv`'s flags.
type Options struct {
	ModuleDir string
	Reference Reference
	Cases     int
	Seed      uint64
	NodeArgs  []string
}

// Mismatch is an input the port and the reference part on, the smallest one found.
type Mismatch struct {
	Fn string `json:"fn"`
	// Input is the call as a line of `record --inputs`.
	Input jsonv.Value `json:"input"`
	// Expected is what the reference did.
	Expected jsonv.Value `json:"expected"`
	// Actual is what the port did; null when it ended the process or ran past the time limit.
	Actual *jsonv.Value `json:"actual"`
}

// Report is what `equiv` found.
type Report struct {
	Schema          string `json:"schema"`
	At              string `json:"at"`
	Module          string `json:"module"`
	PortSHA256      string `json:"port_sha256"`
	ReferenceSHA256 string `json:"reference_sha256"`
	// Reference is `file`, `folder` or `commit <hash>`.
	Reference string `json:"reference"`
	// Replaces is the part of the port the reference stands for: `port/` or one file of it. The
	// two ports share everything else.
	Replaces  string `json:"replaces"`
	Seed      uint64 `json:"seed"`
	Recorded  int    `json:"recorded"`
	Generated int    `json:"generated"`
	Compared  int    `json:"compared"`
	Differ    int    `json:"differ"`
	// WithinRules counts the answers that match by the comparison rules and are not identical.
	WithinRules int `json:"within_rules"`
	// Unsteady counts the inputs the reference answered differently twice, Unanswered the ones it
	// did not answer. Neither was compared.
	Unsteady   int `json:"unsteady"`
	Unanswered int `json:"unanswered"`
	// Untried are the exports no input was compared for.
	Untried    []string   `json:"untried"`
	Mismatches []Mismatch `json:"mismatches"`
	// NotKnown says what the comparison did not cover.
	NotKnown []string `json:"not_known"`
	Passed   bool     `json:"passed"`
	Say      string   `json:"say"`
}

// Supported says why the unit's language cannot be compared, nil when it can.
func Supported(command string, m *core.Manifest) error {
	if m.Language == core.LangTS || m.Language == core.LangPython {
		return nil
	}
	return fmt.Errorf("%s supports TypeScript/JavaScript and Python ports, and this one is %s", command, m.Language.DisplayName())
}

// Run builds the port and the reference in private copies and compares them on the recorded inputs
// and new ones. The module is only read.
func Run(ctx context.Context, opts Options) (*Report, error) {
	dir, err := filepath.Abs(opts.ModuleDir)
	if err != nil {
		return nil, err
	}
	m, err := core.ReadManifest(dir)
	if err != nil {
		return nil, err
	}
	if err := Supported("equiv", m); err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for _, e := range m.Exports {
		names[e.Name] = true
	}
	for _, c := range m.Classes {
		names[c.Name] = true
	}
	if len(names) == 0 {
		return nil, errors.New("the module has no exports to compare")
	}
	if opts.Cases < 1 {
		return nil, errors.New("`--cases` must be at least 1")
	}
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(core.PortFile))); err != nil {
		return nil, fmt.Errorf("reading the port: %w", err)
	}
	root, err := m.OriginalRoot(dir)
	if err != nil {
		return nil, err
	}
	work, err := os.MkdirTemp("", "go-anything-equiv-*")
	if err != nil {
		return nil, fmt.Errorf("creating the private copies: %w", err)
	}
	defer os.RemoveAll(work)
	portDir, refDir := filepath.Join(work, "port"), filepath.Join(work, "reference")
	for _, to := range []string{portDir, refDir} {
		if err := os.Mkdir(to, 0o700); err != nil {
			return nil, err
		}
		if err := stage.Copy(dir, to, root); err != nil {
			return nil, fmt.Errorf("copying the module: %w", err)
		}
	}
	label, stands, err := opts.Reference.put(dir, refDir)
	if err != nil {
		return nil, err
	}
	for _, s := range []struct{ dir, what string }{{refDir, "the reference"}, {portDir, "the port"}} {
		if _, err := build.Build(ctx, s.dir); err != nil {
			hint := ""
			if s.dir == refDir {
				hint = fmt.Sprintf(" with the module's current go.mod, wire.go and goany/ (the reference stands for %s)", stands)
				if label == "file" {
					hint += "; for a port split over several files, give the folder of the old ones"
				}
			}
			return nil, fmt.Errorf("%s does not build%s: %w", s.what, hint, err)
		}
	}
	var recorded []core.Case
	if _, err := os.Stat(filepath.Join(portDir, core.CasesFile)); err == nil {
		if recorded, err = core.ReadCases(portDir); err != nil {
			return nil, err
		}
	}
	ports := []string{filepath.Join(portDir, core.PortDir), filepath.Join(refDir, core.PortDir)}
	fresh, err := NewInputs(m, root, ports, opts.Cases, opts.Seed, recorded)
	if err != nil {
		return nil, err
	}
	rep := &Report{
		Schema: state.Schema("equiv"), At: state.Now(), Module: m.ModuleName,
		PortSHA256: digest(portDir), ReferenceSHA256: digest(refDir), Reference: label, Replaces: stands,
		Seed: opts.Seed, Recorded: len(recorded), Generated: len(fresh),
	}
	reference, port := SideOf(refDir, m, opts.NodeArgs), SideOf(portDir, m, opts.NodeArgs)
	inputs := append(recordedInputs(recorded), fresh...)
	asked, err := reference.Answered(ctx, inputs)
	if err != nil {
		return nil, fmt.Errorf("asking the reference: %w", err)
	}
	found, err := port.Compare(ctx, asked)
	if err != nil {
		return nil, fmt.Errorf("asking the port: %w", err)
	}
	rep.fill(names, asked, found, len(m.Batches))
	signatures := shrink.Of(m, root)
	rep.Mismatches = []Mismatch{}
	shown := map[string]bool{}
	for _, d := range found.Differ {
		c := asked.Cases[d.Index]
		if len(rep.Mismatches) == maxShown || shown[c.Name()] {
			continue
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		shown[c.Name()] = true
		rep.Mismatches = append(rep.Mismatches, smallest(ctx, reference, port, signatures, asked, d))
	}
	return rep, nil
}

// smallest is the mismatch of a difference on the smallest input found for it, with what the two
// ports answer that input alone.
func smallest(ctx context.Context, reference, port Side, signatures *shrink.Signatures, asked *Answered, d Difference) Mismatch {
	small := Smaller(ctx, reference, port, signatures, asked, d, nil)
	if small.Value().String() != harness.InputOf(asked.Cases[d.Index]).Value().String() {
		if again, err := reference.Answered(ctx, recordedInputs([]core.Case{{Fn: small.Fn, Args: small.Args, Kwargs: small.Kwargs, Class: small.Class, Ctor: small.Ctor, Calls: small.Calls}})); err == nil {
			if found, err := port.Compare(ctx, again); err == nil && len(found.Differ) > 0 {
				asked, d = again, found.Differ[0]
			}
		}
	}
	c := asked.Cases[d.Index]
	out := Mismatch{Fn: c.Name(), Input: harness.InputOf(c).Value(), Expected: harness.Expected(c)}
	if d.Answer.Left == "" {
		v := harness.Actual(c, d.Answer)
		out.Actual = &v
	}
	return out
}

func sorted[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }

// fill counts what was compared, and what was not.
func (r *Report) fill(names map[string]bool, asked *Answered, found *Compared, batches int) {
	r.Compared, r.Differ, r.WithinRules = len(asked.Cases), len(found.Differ), found.WithinRules
	r.Unsteady, r.Unanswered = asked.Unsteady, asked.Unanswered
	tried := map[string]bool{}
	for _, c := range asked.Cases {
		tried[c.Name()] = true
	}
	r.Untried = []string{}
	for _, n := range sorted(names) {
		if !tried[n] {
			r.Untried = append(r.Untried, n)
		}
	}
	r.NotKnown = []string{}
	for _, u := range []struct {
		n    int
		what string
		why  string
	}{
		{r.Unsteady, "input", " the reference answered differently twice"},
		{r.Unanswered, "input", " the reference did not answer"},
		{len(r.Untried), "export", " without a compared input (" + strings.Join(r.Untried, ", ") + ")"},
		{batches, "batch function", ", which only `diff` and `gate` replay"},
	} {
		if u.n > 0 {
			r.NotKnown = append(r.NotKnown, count(u.n, u.what)+u.why)
		}
	}
	r.Passed = r.Compared > 0 && r.Differ == 0 && r.Unsteady == 0 && len(r.Untried) == 0
	r.Say = r.say()
}

func count(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

func (r *Report) say() string {
	var out []string
	switch {
	case r.Compared == 0:
		out = append(out, "Nothing was compared with the reference port.")
	case r.Differ > 0:
		out = append(out, fmt.Sprintf("Differs from the reference port on %d of %s.", r.Differ, count(r.Compared, "input")))
	default:
		out = append(out, fmt.Sprintf("Matches the reference port on the %s tried.", count(r.Compared, "input")))
	}
	if r.WithinRules > 0 {
		are := "are"
		if r.WithinRules == 1 {
			are = "is"
		}
		out = append(out, fmt.Sprintf("%s counted as a match %s not identical, only within the module's comparison rules.", count(r.WithinRules, "answer"), are))
	}
	if len(r.NotKnown) > 0 {
		out = append(out, "Not known: "+strings.Join(r.NotKnown, ", ")+".")
	}
	out = append(out, "This is a test result against the reference only. It does not say that either port matches the original, which `diff` and `gate` compare.")
	return strings.Join(out, " ")
}

// Text is the report for a person.
func Text(r *Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Reference: %s, in place of %s. %d recorded and %s, seed %d.\n", r.Reference, r.Replaces, r.Recorded, count(r.Generated, "new input"), r.Seed)
	if r.PortSHA256 == r.ReferenceSHA256 {
		b.WriteString("The two ports are the same text.\n")
	}
	for _, m := range r.Mismatches {
		actual := "ended the process or ran past the time limit"
		if m.Actual != nil {
			actual = m.Actual.String()
		}
		fmt.Fprintf(&b, "  %s %s\n    reference: %s\n    port:      %s\n", m.Fn, shownCall(m.Input), m.Expected, actual)
	}
	b.WriteString(r.Say + "\n")
	return b.String()
}

// shownCall is an input as [args], [args, kwargs] or [ctor, calls].
func shownCall(in jsonv.Value) string {
	get := func(k string) jsonv.Value { v, _ := in.Get(k); return v }
	if _, class := in.Get("class"); class {
		return jsonv.ArrayValue(get("ctor"), get("calls")).String()
	}
	if kw, ok := in.Get("kwargs"); ok && len(kw.Members()) > 0 {
		return jsonv.ArrayValue(get("args"), kw).String()
	}
	return get("args").String()
}
