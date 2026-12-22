package apphttp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/boracomet/go-anything/internal/effects"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/personaldata"
)

// settleHeaders are the headers a case expects, whether the original's two runs disagreed on
// any, and the headers one run sent and the other did not (`optional_headers`).
func settleHeaders(n *app.Normalizers, a, b map[string]string) (map[string]string, bool, []string) {
	out := map[string]string{}
	noisy := false
	var optional []string
	for _, k := range sortedKeys(a) {
		if neverCompared(k) {
			continue
		}
		vb, ok := b[k]
		if !ok {
			noisy = true
			optional = append(optional, k)
			continue
		}
		if contains(presenceHeaders, k) {
			out[k] = "[..]"
			continue
		}
		va, vb := n.Apply(a[k]), n.Apply(vb)
		if va == vb {
			out[k] = va
		} else {
			noisy = true
			out[k] = app.MergeLine(va, vb)
		}
	}
	for _, k := range sortedKeys(b) {
		if _, ok := a[k]; !ok && !neverCompared(k) {
			noisy = true
			optional = append(optional, k)
		}
	}
	return out, noisy, optional
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func tomlTable(b *strings.Builder, header string, m map[string]string) {
	if len(m) == 0 {
		return
	}
	fmt.Fprintf(b, "\n[%s]\n", header)
	for _, k := range sortedKeys(m) {
		fmt.Fprintf(b, "%s = %s\n", app.TOMLKey(k), app.TOMLString(m[k]))
	}
}

// writeCase writes `http/<name>.toml` (the request, the status, the headers that matter, the
// optional ones) and `<name>.body` (the response body).
func writeCase(dir, name string, req *Req, status int, headers map[string]string, optional []string, body []byte, binary bool) error {
	var b strings.Builder
	b.WriteString("[request]\n")
	fmt.Fprintf(&b, "method = %s\n", app.TOMLString(req.Method))
	fmt.Fprintf(&b, "path = %s\n", app.TOMLString(req.Path))
	switch {
	case req.Body != nil:
		fmt.Fprintf(&b, "body = %s\n", app.TOMLString(*req.Body))
	case req.BodyBase64 != nil:
		fmt.Fprintf(&b, "body_base64 = %s\n", app.TOMLString(*req.BodyBase64))
	}
	tomlTable(&b, "request.headers", req.Headers)
	b.WriteString("\n[response]\n")
	fmt.Fprintf(&b, "status = %d\n", status)
	if binary {
		b.WriteString("binary = true\n")
	}
	quoted := make([]string, len(optional))
	for i, o := range optional {
		quoted[i] = app.TOMLString(o)
	}
	// Written even when empty: a recording that lists its optional headers lists them all, so a
	// header outside both lists is one the original did not send.
	fmt.Fprintf(&b, "optional_headers = [%s]\n", strings.Join(quoted, ", "))
	tomlTable(&b, "response.headers", headers)
	if err := os.WriteFile(filepath.Join(dir, name+".toml"), []byte(b.String()), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, name+".body"), body, 0o644)
}

type plannedReq struct {
	name string
	req  *Req
}

// Record runs the original server on its cases twice and writes them to go/app-cases/http.
func (server) Record(ctx context.Context, sr app.ServerRecord) (*app.RecordOutcome, error) {
	repo, config, n, opts := sr.Repo, sr.Config, sr.Normalizers, sr.Options
	hc, err := loadConfig(config.HTTP)
	if err != nil {
		return nil, err
	}
	if err := hc.merge(opts); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(hc)
	if err != nil {
		return nil, err
	}
	config.HTTP = raw
	cases := app.Dir(repo)
	dir := filepath.Join(cases, Dir)
	snapshot, err := app.TakeSnapshot(repo, hc.Fresh, filepath.Join(dir, app.FreshDir))
	if err != nil {
		return nil, err
	}
	defer snapshot.Discard()

	var skipped []string
	var examples []*Req
	app.ScanExamples(repo, func(line, docDir string) {
		if req, ok := parseCurl(line, repo, docDir); ok {
			examples = append(examples, req)
		} else if strings.HasPrefix(strings.TrimLeft(line, " \t"), "curl ") {
			skipped = append(skipped, strings.TrimSpace(line))
		}
	})
	var inputs []namedReq
	var personal *personaldata.Found
	if opts.Inputs != "" {
		if inputs, personal, err = readCheckedInputs(opts.Inputs, repo); err != nil {
			return nil, err
		}
	}
	var plan []plannedReq
	seen := map[string]bool{}
	taken := map[string]bool{}
	counts := [3]int{}
	push := func(kind int, given string, req *Req) bool {
		// Requests run in name order against one server, so state carries from case to case:
		// an input repeating an earlier request (a read after a write) is a case of its own.
		if seen[req.key()] && kind != 1 {
			return false
		}
		seen[req.key()] = true
		counts[kind]++
		name := app.GivenSlug(given)
		if given == "" || name == "" {
			name = fmt.Sprintf("%s-%03d-%s", []string{"example", "input", "trap"}[kind], counts[kind], caseSlug(req))
		}
		plan = append(plan, plannedReq{app.ReserveName(taken, name, counts[kind]), req})
		return true
	}
	var bases []*Req
	for _, r := range examples {
		if push(0, "", r) {
			bases = append(bases, r)
		}
	}
	for _, in := range inputs {
		if push(1, in.name, in.req) {
			bases = append(bases, in.req)
		}
	}
	if len(bases) == 0 {
		root := &Req{Method: "GET", Path: "/"}
		push(0, "", root)
		bases = append(bases, root)
	}
	trapsDropped := 0
	if opts.Traps {
		generated, dropped := traps(bases)
		trapsDropped = dropped
		for _, r := range generated {
			push(2, "", r)
		}
	}
	sort.SliceStable(plan, func(i, j int) bool { return plan[i].name < plan[j].name })
	reqs := make([]*Req, len(plan))
	for i, p := range plan {
		reqs[i] = p.req
	}
	timeout := time.Duration(config.TimeoutSecs) * time.Second
	l := launch{args: hc.Args, files: snapshot.Path(), ready: hc.ready(), effects: config.Effects, sandbox: sr.Options.Sandbox}
	if hc.PaceMS != nil {
		l.pace = time.Duration(*hc.PaceMS) * time.Millisecond
	}
	if hc.ReadyRequest != nil {
		l.readyRequest = *hc.ReadyRequest
	}
	one, err := runAll(config.Run, l, repo, hc.Port, reqs, timeout)
	if err != nil {
		return nil, err
	}
	two, err := runAll(config.Run, l, repo, hc.Port, reqs, timeout)
	if err != nil {
		return nil, err
	}
	out := &app.RecordOutcome{
		Dir: dir, Run: config.Run, Examples: counts[0], Inputs: counts[1], PersonalData: personal, Traps: counts[2], TrapsDropped: trapsDropped,
		Noisy: []string{}, Noise: []app.Noise{}, Unstable: []string{}, TimedOut: []string{}, Recorded: []string{},
		SkippedExamples: skipped, Stale: []string{}, Kept: []string{},
	}
	type settled struct {
		name        string
		req         *Req
		status      int
		unstable    bool
		body        []byte
		bodyNoise   app.NoiseKind
		binary      bool
		headers     map[string]string
		headerNoisy bool
		optional    []string
		effects     []byte // nil without --effects or --db-dump
		fxNoise     app.NoiseKind
	}
	var done []settled
	var literal, leaked []string
	for i, p := range plan {
		a, b := one[i], two[i]
		if a.err != nil || b.err != nil {
			out.TimedOut = append(out.TimedOut, p.name)
			continue
		}
		for _, fx := range [][]byte{a.effects, b.effects} {
			if failure := effects.DumpFailure(fx); failure != "" {
				return nil, fmt.Errorf("case %s: --db-dump failed while recording (%s): fix the command, since a failed dump would be recorded as the database state to match", p.name, effects.DumpFailureReason(failure))
			}
		}
		var fx []byte
		var fxNoise app.NoiseKind
		if a.effects != nil && b.effects != nil {
			fx, fxNoise, _ = app.SettleText(n, a.effects, b.effects)
			if fxNoise != "" && fxNoise != app.NoiseOrder && (app.HasWildcardText(string(a.effects)) || app.HasWildcardText(string(b.effects))) {
				literal = append(literal, p.name+" ("+effects.Ext+")")
			}
		}
		body, bodyNoise, binary := app.SettleText(n, a.resp.body, b.resp.body)
		headers, headerNoisy, optional := settleHeaders(n, a.resp.headers, b.resp.headers)
		wild := func(x []byte) bool { return app.HasWildcardText(string(x)) }
		if bodyNoise != "" && bodyNoise != app.NoiseOrder && (wild(a.resp.body) || wild(b.resp.body)) {
			literal = append(literal, p.name+" (body)")
		}
		for k, va := range a.resp.headers {
			vb, ok := b.resp.headers[k]
			if neverCompared(k) || contains(presenceHeaders, k) || !ok {
				continue
			}
			x, y := n.Apply(va), n.Apply(vb)
			if x != y && (app.HasWildcardText(x) || app.HasWildcardText(y)) {
				literal = append(literal, p.name+" (headers)")
				break
			}
		}
		texts := [][]byte{body, []byte(p.req.Path), fx}
		if rb, _, err := p.req.bodyBytes(); err == nil {
			texts = append(texts, rb)
		}
		for _, v := range headers {
			texts = append(texts, []byte(v))
		}
		for _, v := range p.req.Headers {
			texts = append(texts, []byte(v))
		}
		for _, v := range app.LeakedValues(texts) {
			leaked = append(leaked, fmt.Sprintf("%s ($%s)", p.name, v))
		}
		done = append(done, settled{p.name, p.req, a.resp.status, a.resp.status != b.resp.status || (binary && bodyNoise != ""),
			body, bodyNoise, binary, headers, headerNoisy, optional, fx, fxNoise})
	}
	if len(literal) > 0 {
		return nil, fmt.Errorf("the original prints `[..]` or a `...` line itself in %s, and its two runs also differ there: the recording would read that text as a wildcard. Make the runs agree (`--normalize name=regex` for the part that changes) and record again", strings.Join(literal, ", "))
	}
	if len(leaked) > 0 {
		return nil, fmt.Errorf("the recording holds the value of an environment variable whose name says it is a secret, in %s: it would be committed with the cases. Record with `env -u NAME` for each variable named, or change the inputs. Nothing was written", strings.Join(leaked, ", "))
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("creating %s: %w", dir, err)
	}
	for _, s := range done {
		if err := writeCase(dir, s.name, s.req, s.status, s.headers, s.optional, s.body, s.binary); err != nil {
			return nil, err
		}
		fxFile := filepath.Join(dir, s.name+"."+app.EffectsExt)
		os.Remove(fxFile)
		if s.effects != nil {
			if err := os.WriteFile(fxFile, s.effects, 0o644); err != nil {
				return nil, err
			}
		}
		out.Cases++
		out.Recorded = append(out.Recorded, s.name)
		if s.bodyNoise != "" || s.headerNoisy || s.fxNoise != "" {
			out.Noisy = append(out.Noisy, s.name)
		}
		if s.bodyNoise != "" {
			out.Noise = append(out.Noise, app.Noise{Case: s.name, Field: "body", Kind: s.bodyNoise})
		}
		if s.headerNoisy {
			out.Noise = append(out.Noise, app.Noise{Case: s.name, Field: "headers", Kind: app.NoiseValues})
		}
		if s.fxNoise != "" {
			out.Noise = append(out.Noise, app.Noise{Case: s.name, Field: effects.Ext, Kind: s.fxNoise})
		}
		if s.unstable {
			out.Unstable = append(out.Unstable, s.name)
		}
	}
	dropped, err := app.UpdateRecordedCases(config, sr.Existing, out)
	if err != nil {
		return nil, err
	}
	if err := config.Save(repo); err != nil {
		return nil, err
	}
	if err := snapshot.Commit(); err != nil {
		return nil, err
	}
	out.Config = config
	if dropped != "" {
		return out, errors.New(dropped)
	}
	if len(hc.Fresh) == 0 {
		os.RemoveAll(filepath.Join(dir, app.FreshDir))
	}
	return out, nil
}
