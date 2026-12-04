package port

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"format_go/port/options"
)

// TestErrorCases runs the cases scripts/error-cases.mjs writes: where the port answers a
// syntax error it must be Prettier's message and code frame, where it formats it must print
// Prettier's output. By default it reads testdata/error-cases.jsonl.gz (the recorded real
// JavaScript and TypeScript files of ms, Fuse.js and json-server, changed to hold errors:
// `node scripts/error-cases.mjs --app-cases go/app-cases <it>`); $PRETTIER_GO_ERROR_CASES
// names another file instead, such as the corpus made from Prettier's own fixtures.
// $PRETTIER_GO_ERROR_CASE runs one case by name and shows what the port gives.
func TestErrorCases(t *testing.T) {
	file := os.Getenv("PRETTIER_GO_ERROR_CASES")
	if file == "" {
		file = filepath.Join("testdata", "error-cases.jsonl.gz")
	}
	raw, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var f io.Reader = raw
	if strings.HasSuffix(file, ".gz") {
		zr, err := gzip.NewReader(raw)
		if err != nil {
			t.Fatal(err)
		}
		f = zr
	}
	type tally struct{ errSame, errUnsupported, errAsOutput, errWrong, outSame, outUnsupported, outAsError, outWrong int }
	byParser := map[string]*tally{}
	answered := map[string]int{}
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 64<<20)
	for sc.Scan() {
		var c struct {
			Name, Filepath, Parser, Input string
			Output, Error                 *string
		}
		if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
		tl := byParser[c.Parser]
		if tl == nil {
			tl = &tally{}
			byParser[c.Parser] = tl
		}
		o := options.Defaults()
		o.Filepath = "/x/" + c.Filepath
		o.Parser = InferParser(o.Filepath)
		if o.Parser != c.Parser {
			continue
		}
		got, err := FormatText(c.Input, &o)
		if only := os.Getenv("PRETTIER_GO_ERROR_CASE"); only != "" {
			if c.Name != only {
				continue
			}
			t.Logf("input:\n%s\nport: %q, %v", c.Input, got, err)
		}
		var se *options.SyntaxError
		isSE := errors.As(err, &se)
		switch {
		case c.Error != nil && isSE:
			if se.Error() == *c.Error {
				tl.errSame++
				answered[se.Message]++
			} else {
				tl.errWrong++
				t.Errorf("%s: error\n got: %s\nwant: %s", c.Name, se.Error(), *c.Error)
			}
		case c.Error != nil && errors.Is(err, options.ErrUnsupported):
			tl.errUnsupported++
		case c.Error != nil:
			tl.errAsOutput++
			t.Errorf("%s: Prettier fails (%s), the port printed (err %v)", c.Name, strings.SplitN(*c.Error, "\n", 2)[0], err)
		case isSE:
			tl.outAsError++
			t.Errorf("%s: Prettier formats it, the port gives %s", c.Name, strings.SplitN(se.Error(), "\n", 2)[0])
		case errors.Is(err, options.ErrUnsupported):
			tl.outUnsupported++
		case err != nil || got != *c.Output:
			tl.outWrong++
			t.Errorf("%s: output differs (err %v)", c.Name, err)
		default:
			tl.outSame++
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	parsers := make([]string, 0, len(byParser))
	for p := range byParser {
		parsers = append(parsers, p)
	}
	sort.Strings(parsers)
	for _, p := range parsers {
		tl := byParser[p]
		t.Logf("%s: Prettier errors: %d same, %d unsupported, %d printed, %d different; Prettier formats: %d same, %d unsupported, %d as error, %d different",
			p, tl.errSame, tl.errUnsupported, tl.errAsOutput, tl.errWrong, tl.outSame, tl.outUnsupported, tl.outAsError, tl.outWrong)
	}
	msgs := make([]string, 0, len(answered))
	for m := range answered {
		msgs = append(msgs, m)
	}
	sort.Strings(msgs)
	for _, m := range msgs {
		t.Logf("answered %4d× %s", answered[m], m)
	}
}
