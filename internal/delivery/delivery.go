// Package delivery keeps what an agent reads inside a size, and what is left out retrievable.
//
// The rule comes from REA's agent result budget (morluto/rea, `docs/reference/limits-and-recovery.md`)
// by way of rust-anything's `delivery.rs`: Claude Code moves an MCP result above 25,000 tokens out
// of the model's context, and dense JSON runs at about 3 bytes per token, so a result whose
// compact JSON is over 32,768 bytes (about 11,000 tokens) is delivered as the tool's summary view
// with `delivery` facts. `analyze` and `obligations` on a repository of thousands of files answer
// with megabytes, which no agent can read.
//
// The budget is a delivery budget, not a limit: it only chooses between the complete result and
// its summary, and never refuses work or cuts a result. The complete result is kept in the user
// cache under the SHA-256 of its JSON, and Select (the `result` tool and command) reads any part
// of it by JSON pointer, filters a list by its fields and pages it, each answer held to the same
// budget. When the result cannot be kept, the summary says why and that `detail: "complete"`
// gives everything in one answer.
package delivery

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
)

// DefaultBudgetBytes is the compact JSON bytes an answer may take before its summary is
// delivered instead.
const DefaultBudgetBytes = 32768

// EnvBudget sets the budget for the MCP server and the command line: a whole number of bytes,
// `0` for none.
const EnvBudget = "GO_ANYTHING_RESULT_BUDGET_BYTES"

// bytesPerToken is the estimate behind token figures: dense JSON measured about 2.9 bytes per
// token.
const bytesPerToken = 3

// KeepFor is how long a kept result may stay unused before it is removed.
const KeepFor = 7 * 24 * time.Hour

// cacheCap is the most the kept results take together: the least recently used go first.
const cacheCap = 256 << 20

// envelope is the room an answer of Select keeps for its own fields around what it lists.
const envelope = 1024

// rowCounts is how many items each list of a summary keeps, tried in order until the summary
// fits.
var rowCounts = []int{50, 20, 10, 5, 2, 0}

// Detail is which delivery the caller asked for.
type Detail string

const (
	// Auto gives the complete result when it fits the budget, its summary otherwise.
	Auto Detail = "auto"
	// Summary gives the summary view, whatever the size.
	Summary Detail = "summary"
	// Complete gives everything in one answer, whatever the size.
	Complete Detail = "complete"
)

// Details are the values of `detail`, as the tools and the command line list them.
var Details = []string{string(Auto), string(Summary), string(Complete)}

// ParseDetail reads a `detail` value.
func ParseDetail(value string) (Detail, error) {
	switch Detail(value) {
	case Auto, Summary, Complete:
		return Detail(value), nil
	}
	return "", fmt.Errorf("`detail` must be auto, summary or complete, not `%s`", value)
}

// Budget is the budget in effect, and where it came from.
type Budget struct {
	// Bytes is the budget; meaningful only when Limited. Unlimited, every result is delivered
	// complete unless the caller asks for the summary.
	Bytes   int
	Limited bool
	Source  string
}

// BudgetFromEnv reads GO_ANYTHING_RESULT_BUDGET_BYTES.
func BudgetFromEnv() Budget {
	seed, set := os.LookupEnv(EnvBudget)
	if !set {
		return BudgetFromSeed("")
	}
	return BudgetFromSeed(seed)
}

// BudgetFromSeed: an empty seed is the default; `0` turns the budget off; a seed that is not a
// whole number also leaves delivery complete, and says so, rather than guessing a size.
func BudgetFromSeed(seed string) Budget {
	seed = strings.TrimSpace(seed)
	if seed == "" {
		return Budget{Bytes: DefaultBudgetBytes, Limited: true, Source: "default"}
	}
	n, err := strconv.ParseUint(seed, 10, 63)
	switch {
	case err != nil:
		return Budget{Source: fmt.Sprintf("%s=%q is not a whole number of bytes: off, so results are delivered complete", EnvBudget, seed)}
	case n == 0:
		return Budget{Source: EnvBudget + "=0: off"}
	}
	return Budget{Bytes: int(n), Limited: true, Source: EnvBudget}
}

// fits says whether n bytes are within the budget.
func (b Budget) fits(n int) bool { return !b.Limited || n <= b.Bytes }

// HasSummary says whether a tool's result has a summary view: their size grows with the
// repository.
func HasSummary(tool string) bool {
	switch tool {
	case "analyze", "obligations", "obligations_check":
		return true
	}
	return false
}

// viewSchema is the schema of a tool's summary view, from the complete result's own schema.
func viewSchema(complete jsonv.Value) string {
	schema := core.Name + "/result@1"
	if v, ok := complete.Get("schema"); ok && v.Kind() == jsonv.String {
		schema = v.Str()
	}
	if name, version, ok := strings.Cut(schema, "@"); ok {
		return name + "-summary@" + version
	}
	return schema + "-summary"
}

// Deliver is a tool's result as the caller should read it: complete when it fits the budget or
// `complete` was asked for, otherwise the summary view and the facts that lead to the rest. A tool
// without a summary view is always delivered complete.
func Deliver(tool string, complete jsonv.Value, detail Detail, budget Budget) jsonv.Value {
	return DeliverIn(tool, complete, detail, budget, ResultsDir)
}

// DeliverIn is Deliver with the folder results are kept in given by dir.
func DeliverIn(tool string, complete jsonv.Value, detail Detail, budget Budget, dir func() (string, error)) jsonv.Value {
	if detail == Complete || !HasSummary(tool) || complete.Kind() != jsonv.Object {
		return complete
	}
	text := complete.String()
	if detail == Auto && budget.fits(len(text)) {
		return complete
	}
	schema := viewSchema(complete)
	kept, keptErr := retainTo(dir, text)
	var omitted []jsonv.Value
	for _, rows := range rowCounts {
		var view jsonv.Value
		view, omitted = summarize(tool, complete, schema, rows)
		members := append(append([]jsonv.Member(nil), view.Members()...),
			jsonv.Member{Key: "delivery", Value: facts(text, budget, omitted, kept, keptErr, detail)})
		delivered := jsonv.ObjectValue(members...)
		// Measured as delivered, facts included. With no budget (an explicit `summary`), the
		// fullest summary is the one.
		if budget.fits(len(delivered.String())) {
			return delivered
		}
	}
	// Even the smallest summary is over the budget: the facts alone, with the way to page.
	return jsonv.ObjectValue(
		jsonv.Member{Key: "schema", Value: jsonv.StringValue(schema)},
		jsonv.Member{Key: "delivery", Value: facts(text, budget, omitted, kept, keptErr, detail)})
}

func retainTo(dir func() (string, error), text string) (*Retained, error) {
	d, err := dir()
	if err != nil {
		return nil, err
	}
	return RetainIn(d, text)
}

func facts(text string, budget Budget, omitted []jsonv.Value, kept *Retained, keptErr error, detail Detail) jsonv.Value {
	first := ""
	if len(omitted) > 0 {
		if at, ok := omitted[0].Get("at"); ok {
			first = at.Str()
		}
	}
	tokens := (len(text) + bytesPerToken - 1) / bytesPerToken
	var why string
	if detail == Summary {
		why = "the summary was asked for"
	} else {
		why = fmt.Sprintf("the complete result is %d bytes (about %d tokens), over the delivery budget of %d bytes", len(text), tokens, budget.Bytes)
	}
	budgetBytes := jsonv.NullValue()
	if budget.Limited {
		budgetBytes = jsonv.IntValue(int64(budget.Bytes))
	}
	m := []jsonv.Member{
		{Key: "complete", Value: jsonv.BoolValue(false)},
		{Key: "budget_bytes", Value: budgetBytes},
		{Key: "budget_source", Value: jsonv.StringValue(budget.Source)},
		{Key: "complete_bytes", Value: jsonv.IntValue(int64(len(text)))},
		{Key: "estimated_complete_tokens", Value: jsonv.IntValue(int64(tokens))},
		{Key: "omitted", Value: jsonv.ArrayValue(omitted...)},
	}
	if keptErr == nil {
		arguments := []jsonv.Member{{Key: "id", Value: jsonv.StringValue(kept.ID)}}
		cli := core.Name + " result " + kept.ID
		if first != "" {
			arguments = append(arguments, jsonv.Member{Key: "pointer", Value: jsonv.StringValue(first)})
			cli += " --pointer " + first
		}
		m = append(m,
			jsonv.Member{Key: "result_id", Value: jsonv.StringValue(kept.ID)},
			jsonv.Member{Key: "retained", Value: jsonv.StringValue(kept.Path)},
			jsonv.Member{Key: "next", Value: jsonv.ObjectValue(
				jsonv.Member{Key: "tool", Value: jsonv.StringValue("result")},
				jsonv.Member{Key: "arguments", Value: jsonv.ObjectValue(arguments...)})},
			jsonv.Member{Key: "cli", Value: jsonv.StringValue(cli)},
			jsonv.Member{Key: "note", Value: jsonv.StringValue("This is the summary: " + why + ". Every list above holds its first items, each with " +
				"`at`, its JSON pointer in the complete result; `omitted` counts what was left out. " +
				"Read any part with the `result` tool (`next` is the call for the first list left " +
				"out; `pointer` selects, `match` filters a list by its fields, `offset` pages it), " +
				"or call again with `detail: \"complete\"` for everything at once. The complete " +
				"result is kept for 7 days.")})
	} else {
		m = append(m,
			jsonv.Member{Key: "retained", Value: jsonv.NullValue()},
			jsonv.Member{Key: "retention_failure", Value: jsonv.StringValue(keptErr.Error())},
			jsonv.Member{Key: "rerun", Value: jsonv.ObjectValue(jsonv.Member{Key: "detail", Value: jsonv.StringValue("complete")})},
			jsonv.Member{Key: "note", Value: jsonv.StringValue("This is the summary: " + why + ", and it could not be kept for `result` " +
				"(`retention_failure`). Call again with `detail: \"complete\"` (CLI `--detail " +
				"complete`) for everything at once.")})
	}
	return jsonv.ObjectValue(m...)
}

// summarize is a tool's summary view at rows items per list, and what each list left out.
func summarize(tool string, complete jsonv.Value, schema string, rows int) (jsonv.Value, []jsonv.Value) {
	view := complete
	if tool == "analyze" {
		view = compactAnalyze(view)
	}
	var omitted []jsonv.Value
	var members []jsonv.Member
	sawSchema := false
	for _, m := range view.Members() {
		if m.Key == "schema" {
			sawSchema = true
			members = append(members, jsonv.Member{Key: "schema", Value: jsonv.StringValue(schema)})
			continue
		}
		members = append(members, jsonv.Member{Key: m.Key, Value: trim(m.Value, "/"+escape(m.Key), rows, 1, &omitted)})
	}
	if !sawSchema {
		members = append([]jsonv.Member{{Key: "schema", Value: jsonv.StringValue(schema)}}, members...)
	}
	return jsonv.ObjectValue(members...), omitted
}

func has(v jsonv.Value, key string) bool { _, ok := v.Get(key); return ok }

// compactAnalyze is `analyze`'s rows without what only a port of that unit needs: file lists,
// risk samples and notes (kept for units that are blocked or kept in the original, where they
// are the reason), counted instead. Units come in the plan's order of interest: `start_here`
// first, then by priority.
func compactAnalyze(view jsonv.Value) jsonv.Value {
	startHere, _ := view.Get("start_here")
	start := map[string]int{}
	for i, s := range startHere.Items() {
		if s.Kind() == jsonv.String {
			if _, dup := start[s.Str()]; !dup {
				start[s.Str()] = i
			}
		}
	}
	members := make([]jsonv.Member, 0, len(view.Members()))
	for _, m := range view.Members() {
		switch m.Key {
		case "packages":
			var packages []jsonv.Value
			for i, p := range m.Value.Items() {
				if p.Kind() != jsonv.Object {
					packages = append(packages, p)
					continue
				}
				var pm []jsonv.Member
				for _, f := range p.Members() {
					if f.Key == "units" {
						pm = append(pm, jsonv.Member{Key: "unit_count", Value: jsonv.IntValue(int64(len(f.Value.Items())))})
						continue
					}
					pm = append(pm, f)
				}
				if !has(p, "units") {
					pm = append(pm, jsonv.Member{Key: "unit_count", Value: jsonv.IntValue(0)})
				}
				pm = append(pm, jsonv.Member{Key: "at", Value: jsonv.StringValue("/packages/" + strconv.Itoa(i))})
				packages = append(packages, jsonv.ObjectValue(pm...))
			}
			members = append(members, jsonv.Member{Key: "packages", Value: jsonv.ArrayValue(packages...)})
		case "units":
			type row struct {
				rank, priority int
				value          jsonv.Value
			}
			rows := make([]row, 0, len(m.Value.Items()))
			for i, u := range m.Value.Items() {
				r := unitRow(u, i)
				id, _ := r.Get("id")
				rank := int(^uint(0) >> 1)
				if p, ok := start[id.Str()]; ok {
					rank = p
				}
				pr, _ := r.Get("priority")
				n, _ := pr.Int()
				rows = append(rows, row{rank, int(n), r})
			}
			sort.SliceStable(rows, func(a, b int) bool {
				if rows[a].rank != rows[b].rank {
					return rows[a].rank < rows[b].rank
				}
				return rows[a].priority > rows[b].priority
			})
			out := make([]jsonv.Value, len(rows))
			for i, r := range rows {
				out[i] = r.value
			}
			members = append(members, jsonv.Member{Key: "units", Value: jsonv.ArrayValue(out...)})
		default:
			members = append(members, m)
		}
	}
	return jsonv.ObjectValue(members...)
}

func unitRow(unit jsonv.Value, i int) jsonv.Value {
	get := func(key string) jsonv.Value { v, _ := unit.Get(key); return v }
	m := []jsonv.Member{
		{Key: "id", Value: get("id")},
		{Key: "at", Value: jsonv.StringValue("/units/" + strconv.Itoa(i))},
	}
	for _, key := range []string{"package", "wave", "status", "readiness", "priority", "loc", "bridge",
		"exports", "bridgeable", "parse_errors", "direct_tests", "fan_in"} {
		if v, ok := unit.Get(key); ok {
			m = append(m, jsonv.Member{Key: key, Value: v})
		}
	}
	m = append(m, jsonv.Member{Key: "file_count", Value: jsonv.IntValue(int64(len(get("files").Items())))})
	var risks []jsonv.Value
	for _, r := range get("risks").Items() {
		pick := func(key string) jsonv.Value { v, _ := r.Get(key); return v }
		risks = append(risks, jsonv.ObjectValue(
			jsonv.Member{Key: "risk", Value: pick("risk")},
			jsonv.Member{Key: "severity", Value: pick("severity")},
			jsonv.Member{Key: "count", Value: pick("count")}))
	}
	m = append(m, jsonv.Member{Key: "risks", Value: jsonv.ArrayValue(risks...)})
	if status := get("status").Str(); status == "blocked" || status == "keep" {
		m = append(m, jsonv.Member{Key: "notes", Value: get("notes")})
	} else {
		m = append(m, jsonv.Member{Key: "note_count", Value: jsonv.IntValue(int64(len(get("notes").Items())))})
	}
	return jsonv.ObjectValue(m...)
}

// trim keeps, in the lists of the result's first two levels, the first `rows` items, or the first
// `rows` of each `family` when the items have one, so every family shows; each kept object gets
// `at`.
func trim(value jsonv.Value, at string, rows, depth int, omitted *[]jsonv.Value) jsonv.Value {
	switch value.Kind() {
	case jsonv.Array:
		items := value.Items()
		seen := map[string]int{}
		kept := make([]jsonv.Value, 0, min(len(items), rows))
		for i, item := range items {
			family := ""
			if f, ok := item.Get("family"); ok {
				family = f.Str()
			}
			if seen[family] >= rows {
				continue
			}
			seen[family]++
			if item.Kind() == jsonv.Object && !has(item, "at") {
				item = jsonv.ObjectValue(append(append([]jsonv.Member(nil), item.Members()...),
					jsonv.Member{Key: "at", Value: jsonv.StringValue(at + "/" + strconv.Itoa(i))})...)
			}
			kept = append(kept, item)
		}
		if len(kept) < len(items) {
			*omitted = append(*omitted, jsonv.ObjectValue(
				jsonv.Member{Key: "at", Value: jsonv.StringValue(at)},
				jsonv.Member{Key: "total", Value: jsonv.IntValue(int64(len(items)))},
				jsonv.Member{Key: "listed", Value: jsonv.IntValue(int64(len(kept)))}))
		}
		return jsonv.ArrayValue(kept...)
	case jsonv.Object:
		if depth < 2 {
			members := make([]jsonv.Member, len(value.Members()))
			for i, m := range value.Members() {
				members[i] = jsonv.Member{Key: m.Key, Value: trim(m.Value, at+"/"+escape(m.Key), rows, depth+1, omitted)}
			}
			return jsonv.ObjectValue(members...)
		}
	}
	return value
}

// escape is a key as one reference token of a JSON pointer (RFC 6901).
func escape(key string) string {
	return strings.ReplaceAll(strings.ReplaceAll(key, "~", "~0"), "/", "~1")
}

func unescape(token string) string {
	return strings.ReplaceAll(strings.ReplaceAll(token, "~1", "/"), "~0", "~")
}

// Retained is a complete result kept for Select.
type Retained struct {
	ID   string
	Path string
}

// ResultsDir is where complete results are kept: `go-anything/results` in the user cache, a
// folder only the user can read.
func ResultsDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("finding the user cache: %w", err)
	}
	dir := filepath.Join(base, core.Name, "results")
	if err := privateDir(dir); err != nil {
		return "", err
	}
	return dir, nil
}

// privateDir makes dir if needed and refuses one that is a link or that its owner cannot make
// private.
func privateDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("creating %s: %w", dir, err)
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("reading %s: %w", dir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a folder (a link or a file is in its place)", dir)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o700 {
		if err := os.Chmod(dir, 0o700); err != nil {
			return fmt.Errorf("making %s private: %w", dir, err)
		}
	}
	return nil
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// RetainIn keeps text under its SHA-256, written to a fresh file and renamed into place, so a
// link planted at the name is replaced and never followed. The same result kept again reuses the
// file. Old and least recently used results are then removed.
func RetainIn(dir, text string) (*Retained, error) {
	if int64(len(text)) > cacheCap {
		return nil, fmt.Errorf("the complete result is %d bytes, more than the %d bytes kept results may take", len(text), cacheCap)
	}
	id := sha256Hex([]byte(text))
	path := filepath.Join(dir, id+".json")
	reusable := false
	if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() && info.Size() == int64(len(text)) {
		if data, err := os.ReadFile(path); err == nil && sha256Hex(data) == id {
			reusable = true
		}
	}
	if reusable {
		touch(path)
	} else {
		tmp := filepath.Join(dir, fmt.Sprintf("%s.%d.%d.tmp", id, os.Getpid(), time.Now().UnixNano()))
		file, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			_, err = file.WriteString(text)
			if cerr := file.Close(); err == nil {
				err = cerr
			}
			if err == nil {
				err = os.Rename(tmp, path)
			}
		}
		if err != nil {
			_ = os.Remove(tmp)
			return nil, fmt.Errorf("keeping the result in %s: %w", dir, err)
		}
	}
	prune(dir, path)
	return &Retained{ID: id, Path: path}, nil
}

func touch(path string) {
	now := time.Now()
	_ = os.Chtimes(path, now, now)
}

// prune removes kept results unused for KeepFor (stray temporary files after a day), then the
// least recently used until the rest fit the cap. keep stays.
func prune(dir, keep string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type kept struct {
		used time.Time
		size int64
		path string
	}
	now := time.Now()
	var left []kept
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		tmp := strings.HasSuffix(entry.Name(), ".tmp")
		if !(tmp || strings.HasSuffix(entry.Name(), ".json")) || path == keep {
			continue
		}
		limit := KeepFor
		if tmp {
			limit = 24 * time.Hour
		}
		if now.Sub(info.ModTime()) > limit {
			_ = os.Remove(path)
		} else if !tmp {
			left = append(left, kept{info.ModTime(), info.Size(), path})
		}
	}
	var total int64
	if info, err := os.Stat(keep); err == nil {
		total = info.Size()
	}
	for _, k := range left {
		total += k.size
	}
	sort.Slice(left, func(a, b int) bool { return left[a].used.Before(left[b].used) })
	for _, k := range left {
		if total <= cacheCap {
			break
		}
		if os.Remove(k.path) == nil {
			total -= k.size
		}
	}
}

// Match keeps the items of a list whose field equals Value.
type Match struct {
	Key   string
	Value jsonv.Value
}

// Selection is what `result` reads: a part of a kept result.
type Selection struct {
	ID string
	// Pointer is a JSON pointer into the result; empty for the whole result.
	Pointer string
	// Matches keep a list's items whose fields equal these values.
	Matches []Match
	// Offset is the first item of a list to give.
	Offset int
	// Limit is at most this many items of a list; 0 for no limit.
	Limit int
}

// ParseMatch reads `--match` values: `key=value`, where a value that reads as JSON (a number,
// `true`, `null`, a quoted string) is that value and anything else is a string.
func ParseMatch(text string) (Match, error) {
	key, value, ok := strings.Cut(text, "=")
	if !ok {
		return Match{}, fmt.Errorf("`match` must be `field=value`, not `%s`", text)
	}
	if parsed, err := jsonv.Parse([]byte(value)); err == nil && parsed.Kind() != jsonv.Object && parsed.Kind() != jsonv.Array {
		return Match{Key: key, Value: parsed}, nil
	}
	return Match{Key: key, Value: jsonv.StringValue(value)}, nil
}

// pointerGet follows a JSON pointer (RFC 6901) in v.
func pointerGet(v jsonv.Value, pointer string) (jsonv.Value, bool) {
	if pointer == "" {
		return v, true
	}
	for _, token := range strings.Split(pointer, "/")[1:] {
		next, ok := step(v, unescape(token))
		if !ok {
			return jsonv.Value{}, false
		}
		v = next
	}
	return v, true
}

func step(v jsonv.Value, token string) (jsonv.Value, bool) {
	switch v.Kind() {
	case jsonv.Object:
		return v.Get(token)
	case jsonv.Array:
		if token == "" || (len(token) > 1 && token[0] == '0') || strings.TrimLeft(token, "0123456789") != "" {
			return jsonv.Value{}, false
		}
		i, err := strconv.Atoi(token)
		if err != nil || i >= len(v.Items()) {
			return jsonv.Value{}, false
		}
		return v.Items()[i], true
	}
	return jsonv.Value{}, false
}

// Select is a part of a kept result, held to the budget: a list gives the items that fit from
// the offset with `next_offset`, an object too large to give whole gives the outline of its keys,
// and anything else is given whole.
func Select(sel Selection, budget Budget) (jsonv.Value, error) {
	dir, err := ResultsDir()
	if err != nil {
		return jsonv.Value{}, err
	}
	return SelectIn(dir, sel, budget)
}

// SelectIn is Select reading the results kept in dir.
func SelectIn(dir string, sel Selection, budget Budget) (jsonv.Value, error) {
	id := strings.TrimSpace(sel.ID)
	if len(id) != 64 || strings.Trim(id, "0123456789abcdef") != "" {
		return jsonv.Value{}, fmt.Errorf("`id` must be the 64 hexadecimal digits `delivery.result_id` gives, not `%s`", id)
	}
	path := filepath.Join(dir, id+".json")
	var data []byte
	if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() {
		if time.Since(info.ModTime()) > KeepFor {
			// Kept results are pruned when the next one is kept; one past its time is gone now.
			_ = os.Remove(path)
		} else {
			data, _ = os.ReadFile(path)
		}
	}
	if data == nil {
		return jsonv.Value{}, fmt.Errorf("no kept result `%s`: results are kept for 7 days and up to 256 MiB in all; run the tool that gave it again", id)
	}
	if sha256Hex(data) != id {
		return jsonv.Value{}, fmt.Errorf("the kept result `%s` was changed after it was written (%s); run the tool that gave it again", id, path)
	}
	touch(path)
	whole, err := jsonv.Parse(data)
	if err != nil {
		return jsonv.Value{}, fmt.Errorf("reading the kept result %s: %w", path, err)
	}
	// Not trimmed: `/name ` selects the key with a trailing space (upstream #2111).
	pointer := sel.Pointer
	if pointer != "" && !strings.HasPrefix(pointer, "/") {
		return jsonv.Value{}, fmt.Errorf("`pointer` must be empty or start with `/`, not `%s`", pointer)
	}
	part, ok := pointerGet(whole, pointer)
	if !ok {
		return jsonv.Value{}, fmt.Errorf("`pointer` %s is not in the result%s", pointer, nearest(whole, pointer))
	}
	room := -1
	if budget.Limited {
		room = max(budget.Bytes-envelope, 0)
	}
	answer := []jsonv.Member{
		{Key: "id", Value: jsonv.StringValue(id)},
		{Key: "pointer", Value: jsonv.StringValue(pointer)},
	}
	switch {
	case part.Kind() == jsonv.Array:
		type picked struct {
			i    int
			item jsonv.Value
		}
		var chosen []picked
		for i, item := range part.Items() {
			if matches(item, sel.Matches) {
				chosen = append(chosen, picked{i, item})
			}
		}
		total := len(chosen)
		if sel.Offset > total {
			return jsonv.Value{}, fmt.Errorf("`offset` must be at most %d (the items that match), not %d", total, sel.Offset)
		}
		chosen = chosen[sel.Offset:]
		cap := len(chosen)
		if sel.Limit > 0 {
			cap = min(cap, sel.Limit)
		}
		used := 0
		var listed []jsonv.Value
		for _, c := range chosen {
			if len(listed) >= cap {
				break
			}
			at := pointer + "/" + strconv.Itoa(c.i)
			size := len(c.item.String()) + len(at) + 16
			over := room >= 0 && used+size > room
			if over && len(listed) > 0 {
				break
			}
			if over {
				// One item alone is over the budget: its outline, to select a part of it.
				listed = append(listed, jsonv.ObjectValue(
					jsonv.Member{Key: "at", Value: jsonv.StringValue(at)},
					jsonv.Member{Key: "outline", Value: outline(c.item, at)}))
			} else {
				listed = append(listed, jsonv.ObjectValue(
					jsonv.Member{Key: "at", Value: jsonv.StringValue(at)},
					jsonv.Member{Key: "value", Value: c.item}))
			}
			used += size
		}
		next := sel.Offset + len(listed)
		if len(sel.Matches) > 0 {
			var mm []jsonv.Member
			for _, m := range sel.Matches {
				mm = append(mm, jsonv.Member{Key: m.Key, Value: m.Value})
			}
			answer = append(answer, jsonv.Member{Key: "match", Value: jsonv.ObjectValue(mm...)})
		}
		nextOffset := jsonv.NullValue()
		if next < total {
			nextOffset = jsonv.IntValue(int64(next))
		}
		answer = append(answer,
			jsonv.Member{Key: "total", Value: jsonv.IntValue(int64(total))},
			jsonv.Member{Key: "offset", Value: jsonv.IntValue(int64(sel.Offset))},
			jsonv.Member{Key: "listed", Value: jsonv.IntValue(int64(len(listed)))},
			jsonv.Member{Key: "next_offset", Value: nextOffset},
			jsonv.Member{Key: "items", Value: jsonv.ArrayValue(listed...)})
	case len(sel.Matches) > 0 || sel.Offset > 0 || sel.Limit > 0:
		where := pointer
		if where == "" {
			where = "the result"
		}
		return jsonv.Value{}, fmt.Errorf("`match`, `offset` and `limit` read a list, and %s is not one: select a list with `pointer`", where)
	case part.Kind() == jsonv.Object:
		size := len(part.String())
		if room >= 0 && size > room {
			answer = append(answer,
				jsonv.Member{Key: "bytes", Value: jsonv.IntValue(int64(size))},
				jsonv.Member{Key: "outline", Value: outline(part, pointer)},
				jsonv.Member{Key: "note", Value: jsonv.StringValue("Too large to give whole: select one of its keys with `pointer` (each entry's `at`).")})
		} else {
			answer = append(answer, jsonv.Member{Key: "value", Value: part})
		}
	default:
		// A string or a number is given whole: the budget never withholds a value.
		answer = append(answer, jsonv.Member{Key: "value", Value: part})
	}
	return jsonv.ObjectValue(answer...), nil
}

func matches(item jsonv.Value, want []Match) bool {
	for _, m := range want {
		got, ok := item.Get(m.Key)
		if !ok || !jsonv.Equal(got, m.Value) {
			return false
		}
	}
	return true
}

// outline is the keys of an object, or the length of a list, with the size of each part.
func outline(value jsonv.Value, at string) jsonv.Value {
	size := func(v jsonv.Value) int64 { return int64(len(v.String())) }
	switch value.Kind() {
	case jsonv.Object:
		entries := make([]jsonv.Value, 0, len(value.Members()))
		for _, m := range value.Members() {
			e := []jsonv.Member{
				{Key: "key", Value: jsonv.StringValue(m.Key)},
				{Key: "at", Value: jsonv.StringValue(at + "/" + escape(m.Key))},
				{Key: "bytes", Value: jsonv.IntValue(size(m.Value))},
			}
			if m.Value.Kind() == jsonv.Array {
				e = append(e, jsonv.Member{Key: "items", Value: jsonv.IntValue(int64(len(m.Value.Items())))})
			}
			entries = append(entries, jsonv.ObjectValue(e...))
		}
		return jsonv.ArrayValue(entries...)
	case jsonv.Array:
		return jsonv.ObjectValue(
			jsonv.Member{Key: "items", Value: jsonv.IntValue(int64(len(value.Items())))},
			jsonv.Member{Key: "bytes", Value: jsonv.IntValue(size(value))})
	}
	return jsonv.ObjectValue(jsonv.Member{Key: "bytes", Value: jsonv.IntValue(size(value))})
}

// nearest says where a pointer that misses stops matching, and what is there instead.
func nearest(whole jsonv.Value, pointer string) string {
	var at bytes.Buffer
	here := whole
	for _, token := range strings.Split(pointer, "/")[1:] {
		token = unescape(token)
		next, ok := step(here, token)
		if !ok {
			break
		}
		at.WriteString("/" + escape(token))
		here = next
	}
	shown := "the top"
	if at.Len() > 0 {
		shown = at.String()
	}
	switch here.Kind() {
	case jsonv.Object:
		var keys []string
		for _, m := range here.Members() {
			if len(keys) == 40 {
				break
			}
			keys = append(keys, m.Key)
		}
		return fmt.Sprintf(": %s has the keys %s", shown, strings.Join(keys, ", "))
	case jsonv.Array:
		return fmt.Sprintf(": %s is a list of %d items", shown, len(here.Items()))
	}
	return fmt.Sprintf(": %s holds a value with no parts", shown)
}
