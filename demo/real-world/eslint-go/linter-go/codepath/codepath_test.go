package codepath

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"eslintgo/ast"
)

// dumpDir holds scripts/code-path-dump.cjs's output (ESLint's own CodePathAnalyzer's events).
func dumpDir() string {
	if d := os.Getenv("CODEPATH_DUMPS"); d != "" {
		return d
	}
	return "/Users/boradev/Desktop/golay/.ref/eslint-work/codepath"
}

type recorder struct {
	events   [][]any
	segsByCP map[string][]*CodePathSegment
}

func nk(n *ast.Node) any {
	if n == nil {
		return nil
	}
	return fmt.Sprintf("%s@%d-%d", n.Type, n.Range[0], n.Range[1])
}

func (r *recorder) EnterNode(n *ast.Node) { r.events = append(r.events, []any{"E", nk(n)}) }
func (r *recorder) LeaveNode(n *ast.Node) { r.events = append(r.events, []any{"L", nk(n)}) }
func (r *recorder) OnCodePathStart(cp *CodePath, n *ast.Node) {
	r.events = append(r.events, []any{"onCodePathStart", cp.ID, nk(n)})
}
func (r *recorder) OnCodePathEnd(cp *CodePath, n *ast.Node) {
	r.events = append(r.events, []any{"onCodePathEnd", cp.ID, nk(n), summarize(cp, r.segsByCP[cp.ID])})
}
func (r *recorder) seg(name string, s *CodePathSegment, n *ast.Node) {
	cp := s.ID[:strings.LastIndexByte(s.ID, '_')]
	r.segsByCP[cp] = append(r.segsByCP[cp], s)
	r.events = append(r.events, []any{name, s.ID, nk(n)})
}
func (r *recorder) OnCodePathSegmentStart(s *CodePathSegment, n *ast.Node) {
	r.seg("onCodePathSegmentStart", s, n)
}
func (r *recorder) OnCodePathSegmentEnd(s *CodePathSegment, n *ast.Node) {
	r.seg("onCodePathSegmentEnd", s, n)
}
func (r *recorder) OnUnreachableCodePathSegmentStart(s *CodePathSegment, n *ast.Node) {
	r.seg("onUnreachableCodePathSegmentStart", s, n)
}
func (r *recorder) OnUnreachableCodePathSegmentEnd(s *CodePathSegment, n *ast.Node) {
	r.seg("onUnreachableCodePathSegmentEnd", s, n)
}
func (r *recorder) OnCodePathSegmentLoop(from, to *CodePathSegment, n *ast.Node) {
	r.events = append(r.events, []any{"onCodePathSegmentLoop", from.ID, to.ID, nk(n)})
}

type summary struct {
	Origin    string   `json:"origin"`
	Upper     *string  `json:"upper"`
	Children  []string `json:"children"`
	Initial   string   `json:"initial"`
	Final     []string `json:"final"`
	Returned  []string `json:"returned"`
	Thrown    []string `json:"thrown"`
	Segs      [][]any  `json:"segs"`
	Trav      []string `json:"trav"`
	TravSkip  []string `json:"travSkip"`
	TravBreak []string `json:"travBreak"`
	TravRange []string `json:"travRange"`
}

func ids(list []*CodePathSegment) []string {
	out := []string{}
	for _, s := range list {
		out = append(out, s.ID)
	}
	return out
}

func segNum(s *CodePathSegment) int {
	n, _ := strconv.Atoi(s.ID[strings.LastIndexByte(s.ID, '_')+1:])
	return n
}

func summarize(cp *CodePath, eventSegs []*CodePathSegment) summary {
	all := map[*CodePathSegment]bool{}
	var list []*CodePathSegment
	queue := []*CodePathSegment{cp.InitialSegment()}
	queue = append(queue, cp.FinalSegments()...)
	queue = append(queue, cp.ReturnedSegments()...)
	queue = append(queue, cp.ThrownSegments()...)
	queue = append(queue, eventSegs...)
	for len(queue) > 0 {
		s := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if all[s] {
			continue
		}
		all[s] = true
		list = append(list, s)
		queue = append(queue, s.AllNextSegments...)
		queue = append(queue, s.AllPrevSegments...)
	}
	sort.SliceStable(list, func(i, j int) bool { return segNum(list[i]) < segNum(list[j]) })
	sm := summary{Origin: cp.Origin, Initial: cp.InitialSegment().ID, Children: []string{},
		Final: ids(cp.FinalSegments()), Returned: ids(cp.ReturnedSegments()), Thrown: ids(cp.ThrownSegments()),
		Segs: [][]any{}, Trav: []string{}, TravSkip: []string{}, TravBreak: []string{}, TravRange: []string{}}
	if cp.Upper != nil {
		sm.Upper = &cp.Upper.ID
	}
	for _, c := range cp.ChildCodePaths {
		sm.Children = append(sm.Children, c.ID)
	}
	for _, s := range list {
		sm.Segs = append(sm.Segs, []any{s.ID, s.Reachable, ids(s.NextSegments), ids(s.PrevSegments), ids(s.AllNextSegments), ids(s.AllPrevSegments)})
	}
	cp.TraverseSegments(nil, func(s *CodePathSegment, _ *TraverseController) { sm.Trav = append(sm.Trav, s.ID) })
	cp.TraverseSegments(nil, func(s *CodePathSegment, c *TraverseController) {
		sm.TravSkip = append(sm.TravSkip, s.ID)
		if segNum(s)%3 == 0 {
			c.Skip()
		}
	})
	cp.TraverseSegments(nil, func(s *CodePathSegment, c *TraverseController) {
		sm.TravBreak = append(sm.TravBreak, s.ID)
		if len(sm.TravBreak) == 4 {
			c.Break()
		}
	})
	if len(sm.Trav) >= 3 {
		byID := map[string]*CodePathSegment{}
		for _, s := range list {
			byID[s.ID] = s
		}
		opts := &TraverseOptions{First: byID[sm.Trav[1]], Last: byID[sm.Trav[len(sm.Trav)-2]]}
		cp.TraverseSegments(opts, func(s *CodePathSegment, _ *TraverseController) { sm.TravRange = append(sm.TravRange, s.ID) })
	}
	return sm
}

func marshal(v any) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		panic(err)
	}
	return bytes.TrimRight(b.Bytes(), "\n")
}

func compact(raw []byte) []byte {
	var b bytes.Buffer
	if err := json.Compact(&b, raw); err != nil {
		panic(err)
	}
	return b.Bytes()
}

type dumpCase struct {
	Name   string            `json:"name"`
	AST    json.RawMessage   `json:"ast"`
	Events []json.RawMessage `json:"events"`
}

// run returns "" when the Go events match, else a description of the first difference.
func run(c *dumpCase) (diff string) {
	defer func() {
		if r := recover(); r != nil {
			diff = fmt.Sprintf("panic: %v", r)
		}
	}()
	root, err := ast.DecodeESTree(c.AST)
	if err != nil {
		return "decode: " + err.Error()
	}
	r := &recorder{segsByCP: map[string][]*CodePathSegment{}}
	Traverse(root, r)
	n := max(len(r.events), len(c.Events))
	for i := 0; i < n; i++ {
		var want, got []byte
		if i < len(c.Events) {
			want = compact(c.Events[i])
		}
		if i < len(r.events) {
			got = marshal(r.events[i])
		}
		if !bytes.Equal(want, got) {
			return fmt.Sprintf("event %d of %d/%d:\n  want %s\n  got  %s", i, len(c.Events), len(r.events), want, got)
		}
	}
	return ""
}

func TestAgainstESLint(t *testing.T) {
	dir := dumpDir()
	files, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if len(files) == 0 {
		t.Skipf("no dumps in %s (run scripts/code-path-dump.cjs)", dir)
	}
	only := os.Getenv("CODEPATH_ONLY")
	total, failed := 0, 0
	for _, f := range files {
		fh, err := os.Open(f)
		if err != nil {
			t.Fatal(err)
		}
		rd := bufio.NewReaderSize(fh, 1<<20)
		partTotal, partFailed := 0, 0
		for {
			line, err := rd.ReadBytes('\n')
			if len(bytes.TrimSpace(line)) > 0 {
				var c dumpCase
				if jerr := json.Unmarshal(line, &c); jerr != nil {
					t.Fatalf("%s: %v", f, jerr)
				}
				if only == "" || strings.Contains(c.Name, only) {
					partTotal++
					if d := run(&c); d != "" {
						partFailed++
						if partFailed <= 5 {
							t.Errorf("%s %s: %s", filepath.Base(f), c.Name, d)
						}
					}
				}
			}
			if err == io.EOF {
				break
			} else if err != nil {
				t.Fatal(err)
			}
		}
		fh.Close()
		t.Logf("%s: %d inputs, %d identical, %d differ", filepath.Base(f), partTotal, partTotal-partFailed, partFailed)
		total += partTotal
		failed += partFailed
	}
	t.Logf("total: %d inputs, %d identical, %d differ", total, total-failed, failed)
}
