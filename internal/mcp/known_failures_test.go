package mcp

import (
	"testing"

	"github.com/boracomet/go-anything/internal/jsonv"
)

// A gate that passed only with known failures is not an error, but its verdict is never "pass".
func TestAGateWithKnownFailuresIsNotErrorAndNotPass(t *testing.T) {
	v, err := jsonv.Parse([]byte(`{"passed":false,"result":"passed with 2 known failures","failed":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	r := toolResult(withVerdict("gate", v, false))
	if r["isError"] == true {
		t.Error("isError")
	}
	s := r["structuredContent"].(jsonv.Value)
	if got, _ := s.Get("verdict"); got.Str() != "passed with 2 known failures" {
		t.Errorf("verdict %q", got.Str())
	}
	if ok, _ := s.Get("ok"); !ok.Bool() {
		t.Error("ok is false")
	}
	failed := mustParse(t, `{"passed":false,"result":"failed"}`)
	if toolResult(withVerdict("gate", failed, false))["isError"] != true {
		t.Error("a failed gate is not an error")
	}
}

func mustParse(t *testing.T, s string) jsonv.Value {
	t.Helper()
	v, err := jsonv.Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return v
}
