package apphttp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/boracomet/go-anything/internal/effects"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	toml "github.com/pelletier/go-toml/v2"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/mismatch"
)

// spec is one recorded request and what it expects.
type spec struct {
	name    string
	req     *Req
	status  int
	headers map[string]string
	// optional are the headers some runs of the original sent and others did not; nil for a
	// case recorded before the list was kept.
	optional []string
	body     []byte
	hasBody  bool
	binary   bool
	// effects is the recorded `<case>.effects`; nil when the case has none.
	effects []byte
}

func stringsOf(v any) map[string]string {
	t, _ := v.(map[string]any)
	if len(t) == 0 {
		return nil
	}
	out := map[string]string{}
	for k, x := range t {
		s, _ := x.(string)
		out[k] = s
	}
	return out
}

func loadSpec(dir, path string) (*spec, error) {
	name := strings.TrimSuffix(filepath.Base(path), ".toml")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	var doc map[string]any
	if err := toml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	request, ok := doc["request"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s: no [request]", path)
	}
	response, ok := doc["response"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s: no [response]", path)
	}
	req := &Req{Method: "GET", Headers: stringsOf(request["headers"])}
	if m, ok := request["method"].(string); ok {
		req.Method = m
	}
	if req.Path, ok = request["path"].(string); !ok {
		return nil, fmt.Errorf("%s: no request.path", path)
	}
	forms := 0
	for _, k := range []string{"body", "body_base64", "body_file"} {
		if _, has := request[k]; has {
			forms++
			if _, isString := request[k].(string); !isString {
				return nil, fmt.Errorf("%s: request.%s must be a string", path, k)
			}
		}
	}
	if forms > 1 {
		return nil, fmt.Errorf("%s: [request] may specify at most one of body, body_base64, or body_file", path)
	}
	switch {
	case request["body"] != nil:
		req.Body = str(request["body"].(string))
	case request["body_base64"] != nil:
		b64 := request["body_base64"].(string)
		if _, err := decodeBase64(b64); err != nil {
			return nil, fmt.Errorf("%s: invalid request.body_base64: %w", path, err)
		}
		req.BodyBase64 = &b64
	case request["body_file"] != nil:
		rel := request["body_file"].(string)
		if filepath.IsAbs(rel) || slices.Contains(strings.Split(filepath.ToSlash(rel), "/"), "..") {
			return nil, fmt.Errorf("%s: request.body_file `%s` must be a relative path under http/", path, rel)
		}
		raw, err := readBodyFile(dir, path, rel)
		if err != nil {
			return nil, err
		}
		req.Body, req.BodyBase64 = fromBodyBytes(raw)
	}
	status, ok := response["status"].(int64)
	if !ok {
		return nil, fmt.Errorf("%s: no response.status", path)
	}
	s := &spec{name: name, req: req, status: int(status), headers: stringsOf(response["headers"])}
	if list, ok := response["optional_headers"].([]any); ok {
		s.optional = []string{}
		for _, v := range list {
			if h, ok := v.(string); ok {
				s.optional = append(s.optional, strings.ToLower(h))
			}
		}
	}
	s.binary, _ = response["binary"].(bool)
	if fx, err := os.ReadFile(filepath.Join(dir, name+"."+effects.Ext)); err == nil {
		s.effects = fx
	}
	if body, err := os.ReadFile(filepath.Join(dir, name+".body")); err == nil {
		s.body, s.hasBody = body, true
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return s, nil
}

// readBodyFile reads a case's `body_file`: a regular file under http/, a symbolic link
// included.
func readBodyFile(dir, path, rel string) ([]byte, error) {
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, fmt.Errorf("%s: resolving the http case directory: %w", path, err)
	}
	real, err := filepath.EvalSymlinks(filepath.Join(dir, rel))
	if err != nil {
		return nil, fmt.Errorf("%s: reading request.body_file `%s`: %w", path, rel, err)
	}
	if inside, err := filepath.Rel(root, real); err != nil || inside == ".." || strings.HasPrefix(inside, ".."+string(filepath.Separator)) {
		return nil, fmt.Errorf("%s: request.body_file `%s` escapes http/", path, rel)
	}
	if st, err := os.Stat(real); err != nil || !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: request.body_file `%s` is not a regular file", path, rel)
	}
	raw, err := os.ReadFile(real)
	if err != nil {
		return nil, fmt.Errorf("%s: reading request.body_file `%s`: %w", path, rel, err)
	}
	return raw, nil
}

// loadSpecs are the cases in name order, the order recording sent them in: `add` before
// `add-again`, which file names would swap, and a server's state with them.
func loadSpecs(dir string) ([]*spec, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("no HTTP cases in %s: run `%s app record` first", dir, core.Name)
	}
	var names []string
	for _, e := range entries {
		if e.Type().IsRegular() && strings.HasSuffix(e.Name(), ".toml") {
			names = append(names, strings.TrimSuffix(e.Name(), ".toml"))
		}
	}
	sort.Strings(names)
	var specs []*spec
	for _, n := range names {
		s, err := loadSpec(dir, filepath.Join(dir, n+".toml"))
		if err != nil {
			return nil, err
		}
		specs = append(specs, s)
	}
	if len(specs) == 0 {
		return nil, fmt.Errorf("no HTTP cases in %s", dir)
	}
	return specs, nil
}

// Replay starts the build once and sends every recorded request in order.
func (server) Replay(ctx context.Context, r app.ServerReplay) (*app.ReplayOutcome, error) {
	cases := app.Dir(r.Repo)
	specs, err := loadSpecs(filepath.Join(cases, Dir))
	if err != nil {
		return nil, err
	}
	var selection *app.ReplaySelection
	if r.Case != "" {
		avail := map[string]struct{}{}
		for _, s := range specs {
			avail[s.name] = struct{}{}
		}
		for _, name := range r.Config.Recorded {
			avail[name] = struct{}{}
		}
		var names []string
		var kept []*spec
		for _, s := range specs {
			names = append(names, s.name)
			if s.name == r.Case {
				kept = append(kept, s)
			}
		}
		if len(kept) == 0 {
			return nil, fmt.Errorf("no case named %s; the cases are: %s", r.Case, strings.Join(names, ", "))
		}
		specs = kept
		selection = &app.ReplaySelection{Kind: "cases", Selected: len(specs), Available: len(avail)}
	}
	hc, err := loadConfig(r.Config.HTTP)
	if err != nil {
		return nil, err
	}
	port := hc.Port
	if r.Port != 0 {
		p := r.Port
		port = &p
	}
	files := ""
	if len(hc.Fresh) > 0 {
		files = filepath.Join(cases, Dir, app.FreshDir)
		if st, err := os.Stat(files); err != nil || !st.IsDir() {
			return nil, fmt.Errorf("no %s: record again to snapshot the fresh files", files)
		}
	}
	l := launch{args: hc.Args, files: files, ready: hc.ready(), effects: r.Config.Effects}
	if hc.PaceMS != nil {
		l.pace = time.Duration(*hc.PaceMS) * time.Millisecond
	}
	if hc.ReadyRequest != nil {
		l.readyRequest = *hc.ReadyRequest
	}
	reqs := make([]*Req, len(specs))
	for i, s := range specs {
		reqs[i] = s.req
	}
	answers, err := runAll(r.Command, l, r.Repo, port, reqs, r.Timeout)
	if err != nil {
		return nil, err
	}
	out := &app.ReplayOutcome{Build: r.Command, Failures: []app.Failure{}, Selection: selection, Report: filepath.Join(cases, app.ReportFile)}
	reported := false
	var fellBack []string
	n := r.Normalizers
	for i, s := range specs {
		a := answers[i]
		out.Total++
		if a.fellBack != nil {
			reported = true
			if *a.fellBack {
				fellBack = append(fellBack, s.name)
			}
		}
		var problems []app.Problem
		if a.err != nil {
			problems = append(problems, app.NewProblem("response", fmt.Sprintf("no response: %v\n", a.err), mismatch.At{Kind: "no response"}))
		} else {
			problems = compareResponse(n, r.Config, s, a.resp)
		}
		problems = append(problems, compareEffects(n, s, a.effects)...)
		if !s.hasBody && slices.Contains(r.Config.Recorded, s.name) {
			problems = append(problems, gone(s.name+".body", "so the response body was not compared: "))
		}
		if len(problems) == 0 {
			out.Passed++
		} else {
			out.Failures = append(out.Failures, app.Failure{Case: s.name, Args: []string{s.req.Method, s.req.Path}, Problems: problems})
		}
	}
	// A case the recording wrote whose `.toml` is gone never becomes a spec: without this it would
	// leave both counts, and a build that fails only there would pass.
	if r.Case == "" {
		for _, name := range r.Config.Recorded {
			if !slices.ContainsFunc(specs, func(s *spec) bool { return s.name == name }) {
				out.Total++
				out.Failures = append(out.Failures, app.Failure{Case: name, Args: []string{}, Problems: []app.Problem{gone(name+".toml", "")}})
			}
		}
	}
	if reported {
		if fellBack == nil {
			fellBack = []string{}
		}
		out.Fallback = &app.Fallback{Cases: len(fellBack), Total: out.Total, Rate: float64(len(fellBack)) / float64(max(out.Total, 1)), Names: fellBack}
		out.Fallback.Routes = routeFallbacks(r.Repo, specs, answers)
	}
	return out, nil
}

// gone is the problem of a case file the recording wrote that is no longer there.
func gone(file, effect string) app.Problem {
	return app.NewProblem("recording", fmt.Sprintf("the recording wrote `%s/%s` and it is gone, %srecord again, or delete the case from `recorded` in the app's config to drop it\n", Dir, file, effect), mismatch.At{Kind: "removed"})
}

// routeFallbacks groups the cases by the route that answers them: the route of the obligations
// ledger (go/OBLIGATIONS.json, written by `obligations --write`) whose method and path fit the
// request, the most literal one first; else the request's method and path.
func routeFallbacks(repo string, specs []*spec, answers []answer) []app.RouteFallback {
	patterns := ledgerRoutes(repo)
	index := map[string]int{}
	var out []app.RouteFallback
	for i, s := range specs {
		path, _, _ := strings.Cut(s.req.Path, "?")
		key := routeFor(patterns, s.req.Method, path)
		at, ok := index[key]
		if !ok {
			at = len(out)
			index[key] = at
			out = append(out, app.RouteFallback{Route: key})
		}
		out[at].Cases++
		if a := answers[i]; a.fellBack != nil && *a.fellBack {
			out[at].FellBack++
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Route < out[j].Route })
	return out
}

// ledgerRoutes are the route names (`GET /api/users/{user}`) of the repository's obligations
// ledger; none when it was not written.
func ledgerRoutes(repo string) []string {
	data, err := os.ReadFile(filepath.Join(repo, core.GoDir, "OBLIGATIONS.json"))
	if err != nil {
		return nil
	}
	var ledger struct {
		Obligations []struct {
			Family string `json:"family"`
			Name   string `json:"name"`
		} `json:"obligations"`
	}
	if json.Unmarshal(data, &ledger) != nil {
		return nil
	}
	var out []string
	for _, o := range ledger.Obligations {
		if o.Family == "route" {
			out = append(out, o.Name)
		}
	}
	return out
}

// routeFor is the most literal ledger route that answers a request: `{name}` (or `{name:conv}`,
// `<name>`, `:name`) takes one segment, a last `*` the rest; ANY, ALL and `*` take any method, and
// GET takes HEAD.
func routeFor(patterns []string, method, path string) string {
	best, bestParams := "", -1
	segs := strings.Split(strings.Trim(path, "/"), "/")
	for _, p := range patterns {
		m, route, ok := strings.Cut(p, " ")
		if !ok {
			continue
		}
		if m != method && m != "ANY" && m != "ALL" && m != "*" && !(m == "GET" && method == "HEAD") {
			continue
		}
		pats := strings.Split(strings.Trim(route, "/"), "/")
		params, fits := 0, true
		for i, pat := range pats {
			if pat == "*" && i == len(pats)-1 {
				params += 100
				break
			}
			if i >= len(segs) {
				fits = false
				break
			}
			param := strings.HasPrefix(pat, "{") && strings.HasSuffix(pat, "}") || strings.HasPrefix(pat, "<") && strings.HasSuffix(pat, ">") || strings.HasPrefix(pat, ":")
			switch {
			case param && segs[i] != "":
				params++
			case pat != segs[i]:
				fits = false
			}
			if !fits {
				break
			}
			if i == len(pats)-1 && len(segs) != len(pats) {
				fits = false
			}
		}
		if fits && (bestParams < 0 || params < bestParams) {
			best, bestParams = p, params
		}
	}
	if best == "" {
		return method + " " + path
	}
	return best
}

// compareResponse lists how a response differs from the recorded one: the status, each header
// the original sent (with its normalizers and wildcards), each header it did not send (for a
// case `app record` wrote), and the body.
func compareResponse(n *app.Normalizers, config *app.Config, s *spec, got *resp) []app.Problem {
	var problems []app.Problem
	if got.status != s.status {
		problems = append(problems, app.NewProblem("status", fmt.Sprintf("expected %d, got %d\n", s.status, got.status),
			mismatch.At{Kind: fmt.Sprintf("%d→%d", s.status, got.status)}))
	}
	for _, k := range sortedKeys(s.headers) {
		expected := s.headers[k]
		field := "header " + k
		actual, ok := got.headers[strings.ToLower(k)]
		if !ok {
			problems = append(problems, app.NewProblem(field, fmt.Sprintf("- %s\n(missing)\n", expected), mismatch.At{Kind: "missing key"}))
			continue
		}
		e, a := n.Apply(expected), n.Apply(actual)
		if !app.LineMatches(e, a) {
			literal, _, _ := strings.Cut(e, "[..]")
			problems = append(problems, app.NewProblem(field, fmt.Sprintf("- %s\n+ %s\n", e, a), mismatch.TextAt("text", literal, a)))
		}
	}
	// A header the original did not send: only for cases `app record` wrote (a case written by
	// hand lists the headers it cares about), and, for one recorded before the optional list was
	// kept, not the ones the old recording skipped.
	if slices.Contains(config.Recorded, s.name) {
		listed := func(k string) bool {
			for r := range s.headers {
				if strings.EqualFold(r, k) {
					return true
				}
			}
			return s.optional != nil && slices.Contains(s.optional, k)
		}
		for _, k := range sortedKeys(got.headers) {
			legacySkipped := s.optional == nil && contains(skipHeaders, k)
			if neverCompared(k) || legacySkipped || listed(k) {
				continue
			}
			problems = append(problems, app.NewProblem("header "+k,
				fmt.Sprintf("the original did not send it, the build sent `%s`\n", got.headers[k]), mismatch.At{Kind: "extra key"}))
		}
	}
	unordered := n.IsUnordered(s.name, "body")
	// `--error-bodies status-only`: an answer with the original's status, 400 or above, only
	// needs a body where the original sent one, and none where it sent none.
	errorBodyOnlyThere := config.ErrorBodiesStatusOnly() && s.status >= 400 && got.status == s.status &&
		(len(s.body) == 0) == (len(got.body) == 0)
	if s.hasBody && !errorBodyOnlyThere {
		if detail := app.Compare(n, s.body, got.body, s.binary, unordered); detail != "" {
			problems = append(problems, app.NewProblem("body", detail, app.Locate(n, s.body, got.body, s.binary, unordered)))
		}
	}
	return problems
}

// compareEffects lists how what reached the sinks (and the --db-dump) after a request differs
// from the recording.
func compareEffects(n *app.Normalizers, s *spec, got []byte) []app.Problem {
	var problems []app.Problem
	if failure := effects.DumpFailure(got); failure != "" {
		problems = append(problems, app.NewProblem(effects.Ext, failure+": the database state was not compared\n", mismatch.At{Kind: "db dump failed"}))
	}
	if s.effects != nil {
		unordered := n.IsUnordered(s.name, effects.Ext)
		if detail := app.Compare(n, s.effects, got, false, unordered); detail != "" {
			problems = append(problems, app.NewProblem(effects.Ext, detail, app.Locate(n, s.effects, got, false, unordered)))
		}
	}
	return problems
}
