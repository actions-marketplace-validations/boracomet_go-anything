package risks

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// docTable reads `title -> severity` from the table in docs/risks.md.
func docTable(t *testing.T) (map[string]string, string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "risks.md"))
	if err != nil {
		t.Fatal(err)
	}
	doc := string(data)
	_, table, ok := strings.Cut(doc, "| Risk | Severity | Where it bites |")
	if !ok {
		t.Fatal("the risk table is in docs/risks.md")
	}
	rows := map[string]string{}
	lines := strings.Split(table, "\n")
	for _, l := range lines[2:] {
		if !strings.HasPrefix(l, "|") {
			break
		}
		cells := strings.Split(l, "|")
		if len(cells) < 3 {
			continue
		}
		rows[strings.TrimSpace(cells[1])] = strings.TrimSpace(cells[2])
	}
	return rows, doc
}

// The risk table in docs/risks.md lists every title the code can emit, with the severity it
// scores: a risk added to the code without a row fails here.
func TestTheRiskTableAndTheCodeAgreeOnTitlesAndSeverities(t *testing.T) {
	doc, prose := docTable(t)
	code := map[string]string{}
	for _, r := range All() {
		code[r.Title()] = r.Severity().String()
	}
	var missing, extra []string
	for title := range code {
		if _, ok := doc[title]; !ok {
			missing = append(missing, title)
		}
	}
	for title := range doc {
		if _, ok := code[title]; !ok {
			extra = append(extra, title)
		}
	}
	if len(missing) > 0 || len(extra) > 0 {
		t.Fatalf("docs/risks.md is missing %q and lists %q that internal/risks does not have", missing, extra)
	}
	for title, sev := range code {
		if doc[title] != sev {
			t.Errorf("%q is scored %q in the code and %q in docs/risks.md", title, sev, doc[title])
		}
	}
	want := fmt.Sprintf("the same %d titles", len(code))
	if !strings.Contains(prose, want) {
		t.Errorf("the paragraph above the table must say %q", want)
	}
	if regexp.MustCompile(`regex. crate`).MatchString(strings.Join(keys(code), "\n")) {
		t.Error("a title still names Rust's regex crate")
	}
}

func keys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
