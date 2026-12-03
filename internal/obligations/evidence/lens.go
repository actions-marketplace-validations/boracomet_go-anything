package evidence

// What the registry and the recorded cases say about a line of the fallback journal
// (`obligations fallbacks`).
//
// Nothing is rewritten here: the explains of the two indexes call the rules that bind a case
// (readCase, place), and the candidates are computed with those same indexes, to which the
// explained lines are added as in-memory cases. The files that are opened (the `.stdin` of a
// case) go through OpenBytes, the guard of the other reads, and only when the arguments are
// already equal.
//
// Everything is written refusal first: a refused file, a stdin that cannot be read or a line the
// journal marks `lossy` records nothing and explains nothing.

import (
	"slices"
	"strings"

	"github.com/boracomet/go-anything/internal/obligations"
)

// Digest is the length and the FNV-1a digest of a stdin or a body, as the journal writes them.
type Digest struct {
	Bytes uint64
	FNV   string
}

// DigestOf is the digest of some bytes.
func DigestOf(b []byte) Digest { return Digest{Bytes: uint64(len(b)), FNV: FNV16(string(b))} }

// sameBody: is the body of a recorded case that of a fallback (nil: the fallback had none)? An
// empty body counts as no body; a body the header does not give is the body of no fallback.
func sameBody(sent RecordedBody, want *Digest) bool {
	switch sent.Kind {
	case BodyNone:
		return want == nil
	case BodyBytes:
		if want == nil {
			return len(sent.Bytes) == 0
		}
		return len(sent.Bytes) > 0 && DigestOf(sent.Bytes) == *want
	}
	return false
}

// CLIProbe is a command line explained by the registry: its in-memory name and its arguments.
type CLIProbe struct {
	Name string
	Args []string
}

// HTTPProbe is a request explained by the registry: its in-memory name, method and target.
type HTTPProbe struct {
	Name   string
	Method string
	Target string
}

// Lens holds the cases of a repository and the rules of a ledger.
type Lens struct {
	root    string
	sources *Sources
	cli     *cliIndex
	http    *routesIndex
}

// LoadLens reads the cases of the repository `root` and prepares the rules of `ledger`.
func LoadLens(root string, ledger *obligations.Ledger) (*Lens, error) {
	root, err := resolve(root, "finding")
	if err != nil {
		return nil, err
	}
	sources, err := ReadSources(root)
	if err != nil {
		return nil, err
	}
	return &Lens{
		root:    root,
		sources: sources,
		cli:     newCLIIndex(ledger, sources.CLI),
		http:    newRoutesIndex(ledger, sources.HTTP, sources.Config),
	}, nil
}

// Sources is the cases the lens read.
func (l *Lens) Sources() *Sources { return l.sources }

// CLIRecorded: does a recorded CLI case have exactly these arguments, an exit 0, no added
// environment and, if the journal line carries a stdin, a stdin of the same length and digest?
func (l *Lens) CLIRecorded(args []string, stdin *Digest) bool {
	for _, c := range l.sources.CLI {
		if c.Status.Kind != StatusCode || c.Status.Code != 0 || len(c.EnvAdd) != 0 || !slices.Equal(c.Args, args) {
			continue
		}
		if stdin == nil {
			return true
		}
		if got, ok := l.caseStdin(c); ok && got == *stdin {
			return true
		}
	}
	return false
}

// caseStdin is the stdin of a case; false if it cannot be read (refused file). A case without a
// stdin sends an empty stdin, like `replay`.
func (l *Lens) caseStdin(c RecordedCase) (Digest, bool) {
	if c.Stdin.Inline != nil {
		return DigestOf([]byte(*c.Stdin.Inline)), true
	}
	o := OpenBytes(l.root, CasesDir+"/"+c.Stdin.File)
	switch {
	case o.Absent:
		return DigestOf(nil), true
	case o.IsBytes():
		return DigestOf(o.Bytes), true
	}
	return Digest{}, false
}

// HTTPRecorded: does a recorded HTTP case have the same method, the same path (query included),
// a 2xx answer and the same body?
func (l *Lens) HTTPRecorded(method, target string, body *Digest) bool {
	for _, c := range l.sources.HTTP {
		if c.Status >= 200 && c.Status < 300 && c.Method == method && c.FullPath == target && sameBody(c.Body, body) {
			return true
		}
	}
	return false
}

// CLIExplained: does the registry explain this command line? "" if it does, else why not.
func (l *Lens) CLIExplained(args []string) string { return l.cli.explains(args) }

// HTTPExplained: does the registry explain this request? The route's id, or why not.
func (l *Lens) HTTPExplained(method, target string) (route string, why string) {
	return l.http.explains(method, target)
}

// Gains is, for each line, the obligations without a case that a case of that line would move
// to `matched`. `uncovered` holds the ids of the obligations without a case today. A line that
// moves none is not in the result.
func (l *Lens) Gains(ledger *obligations.Ledger, uncovered map[string]bool, clis []CLIProbe, https []HTTPProbe) map[string][]string {
	cases := slices.Clone(l.sources.CLI)
	for _, p := range clis {
		empty := ""
		cases = append(cases, RecordedCase{
			Name: p.Name, Args: p.Args, EnvAdd: map[string]string{},
			Status: RecordedStatus{Kind: StatusCode}, Stdin: RecordedStdin{Inline: &empty},
		})
	}
	requests := slices.Clone(l.sources.HTTP)
	for _, p := range https {
		path := p.Target
		if i := strings.IndexAny(path, "?#"); i >= 0 {
			path = path[:i]
		}
		requests = append(requests, RecordedRequest{
			Name: p.Name, Method: p.Method, Path: path, FullPath: p.Target,
			Body: RecordedBody{Kind: BodyNone}, Status: 200,
		})
	}
	cli := newCLIIndex(ledger, cases)
	http := newRoutesIndex(ledger, requests, l.sources.Config)
	names := map[string]bool{}
	for _, p := range clis {
		names["cli:"+p.Name] = true
	}
	for _, p := range https {
		names["http:"+p.Name] = true
	}
	out := map[string][]string{}
	for _, o := range ledger.Obligations {
		if !uncovered[o.ID] {
			continue
		}
		bound, ok := lensVerdict(cli, http, o)
		if !ok {
			continue
		}
		for _, c := range bound.sorted() {
			if !names[c] {
				continue
			}
			_, name, found := strings.Cut(c, ":")
			if !found {
				name = c
			}
			out[name] = append(out[name], o.ID)
		}
	}
	return out
}

// lensVerdict is the case references the rules bind to `o`, false if none binds `o`. Only the
// families that a CLI or HTTP case binds are looked at: the units do not change.
func lensVerdict(cli *cliIndex, http *routesIndex, o obligations.Obligation) (set, bool) {
	var v Verdict
	switch o.Family {
	case obligations.Command:
		v = cli.command(o)
	case obligations.Flag:
		v = cli.flag(o)
	case obligations.Route:
		v = http.route(o)
	case obligations.Env:
		v = env(cli, http, o)
	default:
		return nil, false
	}
	if !v.isMatched() {
		return nil, false
	}
	return v.Cases, true
}
