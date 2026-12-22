package mcp

import (
	"testing"

	"github.com/boracomet/go-anything/internal/jsonv"
)

// A gate check with a warning is a passed check: the tool's verdict is `pass` and the call is no
// error, as the command exits 0.
func TestAGateWithAWarningHasAPassingVerdict(t *testing.T) {
	v, err := jsonv.Parse([]byte(`{"passed":true,"result":"passed","failed":[],"checks":[{"name":"side effects","passed":true,"warning":true,"detail":"a.py:1 f: open changes a file"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	answer := withVerdict("gate", v, false)
	if verdict, _ := answer.Get("verdict"); verdict.Str() != "pass" {
		t.Errorf("verdict %s", verdict)
	}
	if result := toolResult(answer); result["isError"] != false {
		t.Errorf("the call is an error: %v", result)
	}
}
