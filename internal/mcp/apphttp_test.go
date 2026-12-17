package mcp

import (
	"testing"

	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/spec"
)

func TestAppHTTPMCPVerdictsAndClientCheckArrayWrap(t *testing.T) {
	cases := []struct {
		tool       string
		jsonText   string
		wantFailed bool
		wantHas    bool
	}{
		{"app_capture", `{"requests":1,"responses":1,"saved":1,"skipped":0,"upstream_errors":0}`, false, true},
		{"app_capture", `{"requests":1,"responses":1,"saved":0,"skipped":1,"upstream_errors":0}`, true, true},
		{"app_capture", `{"requests":1,"responses":0,"saved":0,"skipped":0,"upstream_errors":1}`, true, true},
		{"app_shadow", `{"requests":2,"compared":1,"matched":1,"mismatches":[]}`, false, true},
		{"app_shadow", `{"requests":2,"compared":0,"matched":0,"mismatches":[]}`, true, true},
		{"app_shadow", `{"requests":2,"compared":1,"matched":0,"mismatches":[{"case":"GET x"}]}`, true, true},
		{"app_shadow_replay", `{"cases":1,"matched":1,"replies_sent":1,"failures":[]}`, false, true},
		{"app_shadow_replay", `{"cases":1,"matched":0,"replies_sent":0,"failures":[{"case":1,"step":1,"reason":"request"}]}`, true, true},
		{"app_client_check", `{"cases":4,"original_failed":[],"candidate_failed":[],"passed":true}`, false, true},
		{"app_client_check", `{"cases":4,"original_failed":[],"candidate_failed":[1],"passed":false}`, true, true},
		{"app_client_check", `{"rows":[{"case":1}]}`, false, false},
	}
	for _, tc := range cases {
		v, err := jsonv.Parse([]byte(tc.jsonText))
		if err != nil {
			t.Fatal(err)
		}
		failed, has := verdictFailed(tc.tool, v)
		if failed != tc.wantFailed || has != tc.wantHas {
			t.Errorf("%s(%s): got (%v,%v), want (%v,%v)", tc.tool, tc.jsonText, failed, has, tc.wantFailed, tc.wantHas)
		}
	}

	// Verify app_client_check array output (plan mode) is wrapped as {"rows": [...]}.
	tool := spec.Tool{Name: "app_client_check", Command: []string{"app", "client-check"}, JSON: true}
	shaped, err := shape(tool, result{stdout: `[{"case":1,"input":{}}]`})
	if err != nil {
		t.Fatalf("shape(app_client_check plan) failed: %v", err)
	}
	rows, ok := shaped.Get("rows")
	if !ok || rows.Kind() != jsonv.Array || len(rows.Items()) != 1 {
		t.Fatalf("expected wrapped rows array, got %s", shaped.String())
	}
}
