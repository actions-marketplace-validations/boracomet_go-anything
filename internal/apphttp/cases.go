package apphttp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/personaldata"
)

func str(s string) *string { return &s }

// readFileIn reads a file a curl line names by a relative path, from the repository or the
// document's folder, never outside the repository.
func readFileIn(repo, docDir, name string) ([]byte, bool) {
	if filepath.IsAbs(name) {
		return nil, false
	}
	for _, part := range strings.Split(filepath.ToSlash(name), "/") {
		if part == ".." {
			return nil, false
		}
	}
	root, err := filepath.EvalSymlinks(repo)
	if err != nil {
		root = repo
	}
	for _, cand := range []string{filepath.Join(repo, name), filepath.Join(docDir, name)} {
		real, err := filepath.EvalSymlinks(cand)
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(root, real)
		if err != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		if st, err := os.Stat(real); err == nil && st.Mode().IsRegular() {
			if data, err := os.ReadFile(real); err == nil {
				return data, true
			}
		}
	}
	return nil, false
}

// parseCurl reads a documented `curl` line to a local server as a request: `-X`, `-H`, `-d`
// and its forms (`@file` read from the repository), `--json`, `-A`, `-b`, `-e`, and the
// options that change nothing about the request, and `-F`/`--form-string` multipart forms.
// Anything else (an option it does not know, a shell operator, a remote host) is not a request
// it can send: false.
func parseCurl(line, repo, docDir string) (*Req, bool) {
	toks, ok := app.ShellTokens(line)
	if !ok || len(toks) == 0 {
		return nil, false
	}
	for _, t := range toks {
		if t.Op {
			return nil, false
		}
	}
	if toks[0].Text != "curl" {
		return nil, false
	}
	args := make([]string, len(toks)-1)
	for i, t := range toks[1:] {
		args[i] = t.Text
	}
	method := ""
	headers := map[string]string{}
	var data [][]byte
	var forms []formPart
	readFile := func(name string) ([]byte, bool) { return readFileIn(repo, docDir, name) }
	target := ""
	header := func(h string) bool {
		k, v, ok := strings.Cut(h, ":")
		if !ok {
			return false
		}
		headers[strings.TrimSpace(k)] = strings.TrimSpace(v)
		return true
	}
	setDefault := func(k, v string) {
		for existing := range headers {
			if strings.EqualFold(existing, k) {
				return
			}
		}
		headers[k] = v
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		next := func() (string, bool) {
			i++
			if i >= len(args) {
				return "", false
			}
			return args[i], true
		}
		switch arg {
		case "-X", "--request":
			v, ok := next()
			if !ok {
				return nil, false
			}
			method = v
		case "-H", "--header":
			v, ok := next()
			if !ok || !header(v) {
				return nil, false
			}
		case "-d", "--data", "--data-raw", "--data-binary", "--data-ascii":
			v, ok := next()
			if !ok {
				return nil, false
			}
			b := []byte(v)
			if path, isFile := strings.CutPrefix(v, "@"); isFile && arg != "--data-raw" {
				raw, ok := readFileIn(repo, docDir, path)
				if !ok {
					return nil, false
				}
				if arg != "--data-binary" {
					raw = bytes.Map(func(r rune) rune {
						if r == '\r' || r == '\n' || r == 0 {
							return -1
						}
						return r
					}, raw)
				}
				b = raw
			}
			data = append(data, b)
		case "--json":
			v, ok := next()
			if !ok {
				return nil, false
			}
			b := []byte(v)
			if path, isFile := strings.CutPrefix(v, "@"); isFile {
				raw, ok := readFileIn(repo, docDir, path)
				if !ok {
					return nil, false
				}
				b = raw
			}
			data = append(data, b)
			setDefault("Content-Type", "application/json")
			setDefault("Accept", "application/json")
		case "-F", "--form", "--form-string":
			v, ok := next()
			if !ok {
				return nil, false
			}
			part, ok := parseFormPart(v, arg == "--form-string", readFile)
			if !ok {
				return nil, false
			}
			forms = append(forms, part)
		case "-A", "--user-agent", "-b", "--cookie", "-e", "--referer":
			v, ok := next()
			if !ok {
				return nil, false
			}
			name := map[string]string{"-A": "User-Agent", "--user-agent": "User-Agent", "-b": "Cookie", "--cookie": "Cookie", "-e": "Referer", "--referer": "Referer"}[arg]
			headers[name] = v
		case "-o", "--output", "-w", "--write-out", "-m", "--max-time", "--connect-timeout":
			if _, ok := next(); !ok {
				return nil, false
			}
		case "--silent", "--show-error", "--include", "--verbose", "--location", "--fail", "--insecure", "--no-progress-meter":
		default:
			switch {
			case strings.HasPrefix(arg, "-X") && len(arg) > 2:
				method = arg[2:]
			case strings.HasPrefix(arg, "-H") && len(arg) > 2:
				if !header(arg[2:]) {
					return nil, false
				}
			case strings.HasPrefix(arg, "-F") && len(arg) > 2:
				part, ok := parseFormPart(arg[2:], false, readFile)
				if !ok {
					return nil, false
				}
				forms = append(forms, part)
			case strings.HasPrefix(arg, "-") && len(arg) > 1 && !strings.HasPrefix(arg, "--") && strings.Trim(arg[1:], "sSivLfk") == "":
			case strings.HasPrefix(arg, "-"):
				return nil, false
			default:
				target = arg
			}
		}
	}
	// curl refuses `-d` with `-F` too.
	if target == "" || len(data) > 0 && len(forms) > 0 {
		return nil, false
	}
	scheme, rest, found := strings.Cut(target, "://")
	if !found {
		scheme, rest = "http", target
	}
	if scheme != "http" && scheme != "https" {
		return nil, false
	}
	rest, _, _ = strings.Cut(rest, "#")
	cut := strings.IndexAny(rest, "/?")
	if cut < 0 {
		cut = len(rest)
	}
	host, path := rest[:cut], rest[cut:]
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	if strings.HasPrefix(host, "[") {
		if end := strings.Index(host, "]"); end >= 0 {
			host = host[:end+1]
		}
	} else {
		host, _, _ = strings.Cut(host, ":")
	}
	if !contains(localHosts, host) {
		return nil, false
	}
	req := &Req{Method: method, Path: path, Headers: headers}
	switch {
	case len(forms) > 0:
		boundary, raw := buildMultipart(forms)
		key := ""
		for k := range headers {
			if strings.EqualFold(k, "content-type") {
				key = k
			}
		}
		if key != "" {
			headers[key] = withMultipartBoundary(headers[key], boundary)
		} else {
			headers["Content-Type"] = "multipart/form-data; boundary=" + boundary
		}
		req.Body, req.BodyBase64 = fromBodyBytes(raw)
	case len(data) > 0:
		req.Body, req.BodyBase64 = fromBodyBytes(bytes.Join(data, []byte("&")))
		setDefault("Content-Type", "application/x-www-form-urlencoded")
	}
	if req.Method == "" {
		req.Method = "GET"
		if req.Body != nil || req.BodyBase64 != nil {
			req.Method = "POST"
		}
	}
	if len(req.Headers) == 0 {
		req.Headers = nil
	}
	return req, true
}

// input is one `--inputs` line of a server.
type input struct {
	Name       *string           `json:"name"`
	Method     *string           `json:"method"`
	Path       string            `json:"path"`
	Headers    map[string]string `json:"headers"`
	Body       *string           `json:"body"`
	BodyBase64 *string           `json:"body_base64"`
	BodyFile   *string           `json:"body_file"`
}

type namedReq struct {
	name string
	req  *Req
}

// readInputs reads `--inputs` for a server: {"name", "method", "path", "headers", "body" |
// "body_base64" | "body_file"} per line, a body_file relative to the inputs file or the
// repository.
func readInputs(path, repo string) ([]namedReq, error) {
	inputs, _, err := readCheckedInputs(path, repo)
	return inputs, err
}

// readCheckedInputs is readInputs, with what in the file looks like personal data. The file is read
// once: it can be a pipe.
func readCheckedInputs(path, repo string) ([]namedReq, *personaldata.Found, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, fmt.Errorf("reading %s: %w", path, err)
	}
	inputs, err := parseInputs(path, repo, data)
	return inputs, personaldata.CheckInputs(data), err
}

func parseInputs(path, repo string, data []byte) ([]namedReq, error) {
	var out []namedReq
	for n, line := range strings.Split(strings.TrimPrefix(string(data), "\uFEFF"), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var in input
		dec := json.NewDecoder(strings.NewReader(line))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&in); err != nil {
			return nil, fmt.Errorf(`%s:%d: expected {"method", "path", "headers": {...}, "body"|"body_base64"|"body_file"}: %w`, path, n+1, err)
		}
		if !strings.HasPrefix(in.Path, "/") {
			return nil, fmt.Errorf("%s:%d: `path` must start with /", path, n+1)
		}
		forms := 0
		for _, f := range []*string{in.Body, in.BodyBase64, in.BodyFile} {
			if f != nil {
				forms++
			}
		}
		if forms > 1 {
			return nil, fmt.Errorf("%s:%d: specify at most one of `body`, `body_base64`, or `body_file`", path, n+1)
		}
		req := &Req{Method: "GET", Path: in.Path, Headers: in.Headers, Body: in.Body, BodyBase64: in.BodyBase64}
		if in.Method != nil {
			req.Method = *in.Method
		}
		if len(req.Headers) == 0 {
			req.Headers = nil
		}
		if in.BodyBase64 != nil {
			if _, err := decodeBase64(*in.BodyBase64); err != nil {
				return nil, fmt.Errorf("%s:%d: invalid `body_base64`: %w", path, n+1, err)
			}
		}
		if in.BodyFile != nil {
			file := *in.BodyFile
			if !filepath.IsAbs(file) {
				file = filepath.Join(repo, *in.BodyFile)
				if cand := filepath.Join(filepath.Dir(path), *in.BodyFile); isFile(cand) {
					file = cand
				}
			}
			raw, err := os.ReadFile(file)
			if err != nil {
				return nil, fmt.Errorf("%s:%d: reading `body_file` `%s`: %w", path, n+1, file, err)
			}
			req.Body, req.BodyBase64 = fromBodyBytes(raw)
		}
		name := ""
		if in.Name != nil {
			name = *in.Name
		}
		out = append(out, namedReq{name, req})
	}
	return out, nil
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}

func isInteger(s string) bool {
	t := strings.TrimPrefix(strings.TrimPrefix(s, "+"), "-")
	if t == "" || len(t) > 39 || strings.HasPrefix(s, "+-") || strings.HasPrefix(s, "-+") {
		return false
	}
	return strings.Trim(t, "0123456789") == ""
}

// trapValues are the traps for one value: integers, floats or strings, as for CLI arguments.
func trapValues(raw string) []string {
	if isInteger(raw) {
		return app.IntTraps
	}
	if _, err := strconv.ParseFloat(raw, 64); (err == nil || strings.Contains(err.Error(), "range")) && strings.ContainsAny(raw, ".eE") && !strings.ContainsAny(raw, "xX_pP") {
		return app.FloatTraps
	}
	return app.StringTraps
}

// unknownRoute is the trap every server gets: a route it does not have.
const unknownRoute = "/go-anything-missing"

// traps puts the traps in every path segment past the first, every query value and the body,
// and adds the unknown route.
func traps(bases []*Req) ([]*Req, int) {
	var perBase [][]*Req
	clone := func(r *Req) *Req {
		c := *r
		return &c
	}
	for _, base := range bases {
		var slots [][]*Req
		path, query, hasQuery := strings.Cut(base.Path, "?")
		segments := strings.Split(path, "/")
		suffix := ""
		if hasQuery {
			suffix = "?" + query
		}
		for i := 2; i < len(segments); i++ {
			raw := percentDecode(segments[i])
			var slot []*Req
			for _, v := range trapValues(raw) {
				if v == raw {
					continue
				}
				parts := append([]string{}, segments...)
				parts[i] = percentEncode(v)
				r := clone(base)
				r.Path = strings.Join(parts, "/") + suffix
				slot = append(slot, r)
			}
			if len(slot) > 0 {
				slots = append(slots, slot)
			}
		}
		if hasQuery {
			pairs := strings.Split(query, "&")
			for i, pair := range pairs {
				key, rawValue, ok := strings.Cut(pair, "=")
				if !ok {
					continue
				}
				raw := percentDecode(rawValue)
				var slot []*Req
				for _, v := range trapValues(raw) {
					if v == raw {
						continue
					}
					next := append([]string{}, pairs...)
					next[i] = key + "=" + percentEncode(v)
					r := clone(base)
					r.Path = path + "?" + strings.Join(next, "&")
					slot = append(slot, r)
				}
				if len(slot) > 0 {
					slots = append(slots, slot)
				}
			}
		}
		if base.Body != nil || base.BodyBase64 != nil {
			values := app.StdinTraps
			if base.Body != nil {
				var v any
				if json.Unmarshal([]byte(*base.Body), &v) == nil {
					switch v.(type) {
					case map[string]any, []any:
						values = app.JSONTraps
					}
				}
			}
			var slot []*Req
			for _, v := range values {
				r := clone(base)
				r.Body, r.BodyBase64 = str(v), nil
				slot = append(slot, r)
			}
			slots = append(slots, slot)
		}
		perBase = append(perBase, app.Interleave(slots))
	}
	existing := map[string]bool{}
	for _, b := range bases {
		existing[b.key()] = true
	}
	reserved := []*Req{{Method: "GET", Path: unknownRoute}}
	return app.SpreadTraps(perBase, reserved, existing, (*Req).key, app.MaxTraps)
}

// caseSlug is a request's part of a generated case name: its method and first path segment.
func caseSlug(r *Req) string {
	first := "root"
	for _, s := range strings.FieldsFunc(r.Path, func(c rune) bool { return c == '/' || c == '?' }) {
		first = s
		break
	}
	return app.Slug(r.Method + " " + first)
}
