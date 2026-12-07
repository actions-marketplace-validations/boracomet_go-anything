package mcp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/boracomet/go-anything/internal/delivery"
	"github.com/boracomet/go-anything/internal/jsonv"
)

const testBudget = 6000

// budgetRepo is a repository of 40 units of two exports each: tens of kilobytes of `analyze` and
// `obligations` JSON.
func budgetRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for i := 0; i < 40; i++ {
		dir := filepath.Join(root, "src", fmt.Sprintf("m%d", i))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		src := fmt.Sprintf("export function f%d(s: string): string {\n  return s.slice(1) + \"%d\";\n}\n"+
			"export function g%d(n: number): number {\n  return n * %d;\n}\n", i, i, i, i)
		if err := os.WriteFile(filepath.Join(dir, "index.ts"), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "package.json"), []byte(`{"name":"synth","version":"1.0.0","type":"module"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

// budgetEnv keeps results in the test's own cache and sets the budget for the server and the
// commands it runs.
func budgetEnv(t *testing.T, budget string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
	t.Setenv("LocalAppData", filepath.Join(home, "cache"))
	t.Setenv(delivery.EnvBudget, budget)
}

func textOf(t *testing.T, m map[string]any) string {
	t.Helper()
	content := resultOf(t, m)["content"].([]any)
	return content[0].(map[string]any)["text"].(string)
}

func value(t *testing.T, m map[string]any) jsonv.Value {
	t.Helper()
	v, err := jsonv.Parse(mustJSON(structured(t, m)))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func at(t *testing.T, v jsonv.Value, pointer string) jsonv.Value {
	t.Helper()
	cur := v
	for _, token := range strings.Split(pointer, "/")[1:] {
		next, ok := cur.Get(token)
		if !ok {
			if i, err := strconv.Atoi(token); err == nil && i < len(cur.Items()) {
				next, ok = cur.Items()[i], true
			}
		}
		if !ok {
			t.Fatalf("no %s in %s", pointer, abbreviate(cur.String()))
		}
		cur = next
	}
	return cur
}

func TestAnOversizedAnalyzeIsSummarizedAndPagedBackExactly(t *testing.T) {
	root := budgetRepo(t)
	budgetEnv(t, strconv.Itoa(testBudget))
	got := session(t, Config{},
		callLine(1, "analyze", `{"root":`+strconv.Quote(root)+`}`),
		callLine(2, "analyze", `{"root":`+strconv.Quote(root)+`,"detail":"complete"}`))
	summary, complete := value(t, got["1"]), value(t, got["2"])
	if resultOf(t, got["1"])["isError"] != false {
		t.Fatalf("%v", got["1"])
	}
	if s := at(t, summary, "/schema").Str(); s != "go-anything/analyze-summary@1" {
		t.Fatalf("schema %s", s)
	}
	// The budget holds for what the model reads: the text block is the compact JSON.
	text := textOf(t, got["1"])
	var parsed map[string]any
	if err := json.Unmarshal([]byte(text), &parsed); err != nil || !reflect.DeepEqual(parsed, structured(t, got["1"])) ||
		strings.Contains(text, "\n") || len(text) > testBudget {
		t.Fatalf("%d bytes, indented %v, parsed %v", len(text), strings.Contains(text, "\n"), err)
	}
	if len(complete.String()) <= testBudget || at(t, complete, "/schema").Str() != "go-anything/analyze@1" {
		t.Fatalf("complete is %d bytes", len(complete.String()))
	}
	d := at(t, summary, "/delivery")
	if n, _ := at(t, d, "/complete_bytes").Int(); int(n) != len(complete.String()) {
		t.Errorf("complete_bytes %d, complete is %d", n, len(complete.String()))
	}
	if n, _ := at(t, d, "/budget_bytes").Int(); n != testBudget {
		t.Errorf("budget_bytes %d", n)
	}
	// Every unit row points at its own unit in the complete result.
	for _, row := range at(t, summary, "/units").Items() {
		pointer := at(t, row, "/at").Str()
		unit := at(t, complete, pointer)
		if at(t, unit, "/id").Str() != at(t, row, "/id").Str() {
			t.Errorf("%s is %s, not %s", pointer, at(t, unit, "/id").Str(), at(t, row, "/id").Str())
		}
	}
	// The first list left out is the one `next` reads, and the pages join into the list.
	id := at(t, d, "/result_id").Str()
	if at(t, d, "/next/tool").Str() != "result" || at(t, d, "/next/arguments/id").Str() != id {
		t.Fatalf("next %s", at(t, d, "/next"))
	}
	pointer := at(t, d, "/next/arguments/pointer").Str()
	offset := 0
	var joined []jsonv.Value
	for pages := 0; ; pages++ {
		args := fmt.Sprintf(`{"id":%q,"pointer":%q,"offset":%d}`, id, pointer, offset)
		page := session(t, Config{}, callLine(1, "result", args))["1"]
		if resultOf(t, page)["isError"] != false {
			t.Fatalf("%v", page)
		}
		if n := len(textOf(t, page)); n > testBudget {
			t.Fatalf("a page of %d bytes", n)
		}
		p := value(t, page)
		for _, item := range at(t, p, "/items").Items() {
			joined = append(joined, at(t, item, "/value"))
		}
		next := at(t, p, "/next_offset")
		if next.Kind() == jsonv.Null {
			if pages == 0 {
				t.Fatal("the list fits one page: the test shows nothing")
			}
			break
		}
		n, _ := next.Int()
		offset = int(n)
	}
	if !jsonv.Equal(jsonv.ArrayValue(joined...), at(t, complete, pointer)) {
		t.Errorf("the pages of %s do not join into the list", pointer)
	}
}

func TestResultFiltersAndLimitsThroughTheTool(t *testing.T) {
	root := budgetRepo(t)
	budgetEnv(t, strconv.Itoa(testBudget))
	first := session(t, Config{}, callLine(1, "obligations", `{"repo":`+strconv.Quote(root)+`}`))["1"]
	d := at(t, value(t, first), "/delivery")
	id := at(t, d, "/result_id").Str()
	args := fmt.Sprintf(`{"id":%q,"pointer":"/obligations","match":{"family":"export"},"limit":3}`, id)
	got := value(t, session(t, Config{}, callLine(1, "result", args))["1"])
	if n, _ := at(t, got, "/listed").Int(); n != 3 {
		t.Errorf("limit: %s", abbreviate(got.String()))
	}
	if n, _ := at(t, got, "/total").Int(); n < 80 {
		t.Errorf("total %d: every export matches", n)
	}
	if n, _ := at(t, got, "/next_offset").Int(); n != 3 {
		t.Errorf("next_offset %s", at(t, got, "/next_offset"))
	}
	// Wrong arguments are refused by name.
	for args, want := range map[string]string{
		`{"id":"` + id + `","match":{"family":{"a":1}}}`: "`match` must map each field",
		`{"id":"` + id + `","match":5}`:                  "`match` must be an object",
		`{"id":"` + id + `","limit":0}`:                  "`limit` must be an integer of at least 1",
		`{"id":"` + id + `","offset":-1}`:                "`offset` must be a non-negative integer",
		`{"id":"` + id + `","nope":1}`:                   "`nope` is not an argument of `result`",
		`{"pointer":"/x"}`:                               "missing `id`",
		`{"id":"zz"}`:                                    "`id` must be the 64 hexadecimal digits",
		`{"id":"` + strings.Repeat("a", 64) + `"}`:       "no kept result",
	} {
		r := session(t, Config{}, callLine(1, "result", args))["1"]
		if resultOf(t, r)["isError"] != true || !strings.Contains(textOf(t, r), want) {
			t.Errorf("%s: %s", args, textOf(t, r))
		}
	}
}

func TestTheBudgetVariableAndZero(t *testing.T) {
	root := budgetRepo(t)
	args := `{"repo":` + strconv.Quote(root) + `}`
	// A budget the result fits: complete.
	budgetEnv(t, "100000000")
	got := session(t, Config{}, callLine(1, "obligations", args))["1"]
	if _, ok := value(t, got).Get("delivery"); ok || at(t, value(t, got), "/schema").Str() != "go-anything/obligations@1" {
		t.Errorf("a result that fits was summarized: %s", abbreviate(textOf(t, got)))
	}
	// `0` turns the budget off, as does a value that is not a number.
	for _, off := range []string{"0", "32k"} {
		budgetEnv(t, off)
		got := session(t, Config{}, callLine(1, "obligations", args))["1"]
		if _, ok := value(t, got).Get("delivery"); ok {
			t.Errorf("%s: summarized", off)
		}
		// ... and the summary is still there for the asking, at its fullest.
		sum := session(t, Config{}, callLine(1, "obligations", `{"repo":`+strconv.Quote(root)+`,"detail":"summary"}`))["1"]
		d := at(t, value(t, sum), "/delivery")
		if at(t, d, "/budget_bytes").Kind() != jsonv.Null || !strings.Contains(at(t, d, "/budget_source").Str(), "off") {
			t.Errorf("%s: %s", off, d)
		}
		if !strings.Contains(at(t, d, "/note").Str(), "asked for") {
			t.Errorf("note %s", at(t, d, "/note"))
		}
	}
	// The default is 32,768 bytes.
	budgetEnv(t, "")
	got = session(t, Config{}, callLine(1, "obligations", args))["1"]
	complete := session(t, Config{}, callLine(1, "obligations", `{"repo":`+strconv.Quote(root)+`,"detail":"complete"}`))["1"]
	size := len(value(t, complete).String())
	_, summarized := value(t, got).Get("delivery")
	if summarized != (size > delivery.DefaultBudgetBytes) {
		t.Errorf("%d bytes, summarized %v", size, summarized)
	}
}

func TestObligationsCheckHasTheSummaryToo(t *testing.T) {
	root := budgetRepo(t)
	budgetEnv(t, "2500")
	got := session(t, Config{}, callLine(1, "obligations_check", `{"repo":`+strconv.Quote(root)+`}`))["1"]
	v := value(t, got)
	d := at(t, v, "/delivery")
	if at(t, d, "/result_id").Kind() != jsonv.String || len(textOf(t, got)) > 2500 {
		t.Fatalf("%d bytes: %s", len(textOf(t, got)), textOf(t, got))
	}
	whole := value(t, session(t, Config{}, callLine(1, "obligations_check", `{"repo":`+strconv.Quote(root)+`,"detail":"complete"}`))["1"])
	if n, _ := at(t, d, "/complete_bytes").Int(); int(n) != len(whole.String()) {
		t.Errorf("complete_bytes %d, complete is %d", n, len(whole.String()))
	}
	// The kept result is the complete one, `clear` and `lift_blockers` included.
	id := at(t, d, "/result_id").Str()
	part := value(t, session(t, Config{}, callLine(1, "result", `{"id":"`+id+`","pointer":"/clear"}`))["1"])
	if !jsonv.Equal(at(t, part, "/value"), at(t, whole, "/clear")) {
		t.Errorf("%s", part)
	}
}

func TestAKeptResultExpiresThroughTheTool(t *testing.T) {
	root := budgetRepo(t)
	budgetEnv(t, strconv.Itoa(testBudget))
	first := session(t, Config{}, callLine(1, "obligations", `{"repo":`+strconv.Quote(root)+`}`))["1"]
	id := at(t, value(t, first), "/delivery/result_id").Str()
	path := at(t, value(t, first), "/delivery/retained").Str()
	call := `{"id":"` + id + `","pointer":"/language"}`
	if r := session(t, Config{}, callLine(1, "result", call))["1"]; resultOf(t, r)["isError"] != false {
		t.Fatalf("%v", r)
	}
	old := timeAgo(delivery.KeepFor + 60)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	r := session(t, Config{}, callLine(1, "result", call))["1"]
	if resultOf(t, r)["isError"] != true || !strings.Contains(textOf(t, r), "no kept result") {
		t.Errorf("an expired result was read: %s", textOf(t, r))
	}
}

// timeAgo is the moment this many seconds before now.
func timeAgo(seconds time.Duration) time.Time { return time.Now().Add(-seconds * time.Second) }
