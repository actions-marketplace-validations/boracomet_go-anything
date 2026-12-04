package jsval

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"eslintgo/internal/workdir"
	"math"
	"os"
	"strings"
	"testing"
)

// TestCorpus compares with what Node printed (scripts/linter-jsval-corpus.cjs): the file
// JSVAL_CORPUS names, else linter/jsval-corpus.jsonl in the work folder (internal/workdir).
func TestCorpus(t *testing.T) {
	path := os.Getenv("JSVAL_CORPUS")
	if path == "" {
		path = workdir.Require(t, "linter", "jsval-corpus.jsonl")
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	n, bad := 0, 0
	for sc.Scan() {
		var c map[string]any
		if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
		n++
		switch c["kind"] {
		case "num":
			b, _ := hex.DecodeString(c["bits"].(string))
			v := math.Float64frombits(binary.LittleEndian.Uint64(b))
			if got := NumberToString(v); got != c["str"] {
				bad++
				t.Errorf("NumberToString(%v) = %q, want %q", v, got, c["str"])
			}
		case "quote":
			if strings.ContainsRune(c["s"].(string), 0xFFFD) {
				continue // lone surrogates do not survive encoding/json
			}
			if got := QuoteJSON(c["s"].(string)); got != c["json"] {
				bad++
				t.Errorf("QuoteJSON(%q) = %s, want %s", c["s"], got, c["json"])
			}
		case "json":
			v, err := ParseJSON(c["text"].(string))
			if c["ok"] == true {
				if err != nil {
					bad++
					t.Errorf("ParseJSON(%q): %v", c["text"], err)
				} else if got := MustStringify(v); got != c["result"] {
					bad++
					t.Errorf("ParseJSON(%q) = %s, want %s", c["text"], got, c["result"])
				}
			} else if err == nil || err.Error() != c["message"] {
				bad++
				t.Errorf("ParseJSON(%q) error %v, want %q", c["text"], err, c["message"])
			}
		case "levn":
			v, err := LevnParse(c["type"].(string), c["text"].(string))
			if c["ok"] == true {
				if err != nil {
					bad++
					t.Errorf("LevnParse(%q): %v", c["text"], err)
					continue
				}
				got := MustStringify(levnMark(v))
				if got != c["result"] {
					bad++
					t.Errorf("LevnParse(%s, %q) = %s, want %s", c["type"], c["text"], got, c["result"])
				}
			} else if err == nil {
				bad++
				t.Errorf("LevnParse(%s, %q) = %v, want an error", c["type"], c["text"], MustStringify(levnMark(v)))
			}
		}
	}
	t.Logf("%d cases, %d differ", n, bad)
}

// levnMark writes undefined and non-finite numbers as the corpus does.
func levnMark(v any) any {
	switch x := v.(type) {
	case undefinedType:
		return "$undefined"
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return "$" + NumberToString(x)
		}
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = levnMark(e)
		}
		return out
	case *Object:
		o := NewObject()
		for _, k := range x.Keys() {
			o.Set(k, levnMark(x.Value(k)))
		}
		return o
	}
	_ = strings.TrimSpace
	return v
}
