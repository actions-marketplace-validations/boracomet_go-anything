package apphttp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/jsonv"
)

func TestClientCheckNoMissingReorderedOrSharedWrongAnswers(t *testing.T) {
	for _, suite := range ClientCheckSuites {
		cases := clientCheckCases(suite)
		if len(cases) == 0 {
			t.Fatalf("suite %s has no cases", suite)
		}
		plan := clientCheckPlan(cases)
		items := plan.Items()
		makeRow := func(i int, obs jsonv.Value) jsonv.Value {
			return jsonv.ObjectValue(
				jsonv.Member{Key: "case", Value: mustJSONV(i + 1)},
				jsonv.Member{Key: "input", Value: cases[i].input},
				jsonv.Member{Key: "observed", Value: obs},
			)
		}
		rows := make([]jsonv.Value, len(cases))
		for i, c := range cases {
			obs := c.expect
			if suite == SuiteMemory {
				members := append([]jsonv.Member(nil), obs.Members()...)
				members = append(members, jsonv.Member{Key: "peak_bytes", Value: mustJSONV(4096)})
				obs = jsonv.ObjectValue(members...)
			}
			rows[i] = makeRow(i, obs)
		}
		if len(items) != len(rows) {
			t.Fatalf("suite %s plan length mismatch", suite)
		}
		failed, err := validateClientEvidence(cases, jsonv.ArrayValue(rows...))
		if err != nil || len(failed) != 0 {
			t.Fatalf("suite %s valid evidence failed: err=%v failed=%v", suite, err, failed)
		}

		// Wrong answer on case 1 must be caught.
		badRows := append([]jsonv.Value(nil), rows...)
		if suite == SuiteMemory {
			members := append([]jsonv.Member(nil), cases[0].expect.Members()...)
			members = append(members, jsonv.Member{Key: "peak_bytes", Value: mustJSONV(262145)})
			badRows[0] = makeRow(0, jsonv.ObjectValue(members...))
		} else {
			badRows[0] = makeRow(0, jsonv.NullValue())
		}
		failed, err = validateClientEvidence(cases, jsonv.ArrayValue(badRows...))
		if err != nil || len(failed) != 1 || failed[0] != 1 {
			t.Fatalf("suite %s bad case 1: err=%v failed=%v", suite, err, failed)
		}

		// Reordered case number must error.
		reordered := append([]jsonv.Value(nil), rows...)
		reordered[0] = jsonv.ObjectValue(
			jsonv.Member{Key: "case", Value: mustJSONV(2)},
			jsonv.Member{Key: "input", Value: cases[0].input},
			jsonv.Member{Key: "observed", Value: cases[0].expect},
		)
		if _, err := validateClientEvidence(cases, jsonv.ArrayValue(reordered...)); err == nil {
			t.Fatalf("suite %s accepted reordered case", suite)
		}

		// Truncated array must error.
		if _, err := validateClientEvidence(cases, jsonv.ArrayValue(rows[:len(rows)-1]...)); err == nil {
			t.Fatalf("suite %s accepted truncated evidence", suite)
		}
	}
}

func TestClientCheckFilesAndSameFileRefusal(t *testing.T) {
	dir := t.TempDir()
	cases := clientCheckCases(SuiteRetry)
	rows := make([]jsonv.Value, len(cases))
	for i, c := range cases {
		rows[i] = jsonv.ObjectValue(
			jsonv.Member{Key: "case", Value: mustJSONV(i + 1)},
			jsonv.Member{Key: "input", Value: c.input},
			jsonv.Member{Key: "observed", Value: c.expect},
		)
	}
	good := jsonv.ArrayValue(rows...).Append(nil)
	origPath := filepath.Join(dir, "orig.json")
	candPath := filepath.Join(dir, "cand.json")
	if err := os.WriteFile(origPath, good, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(candPath, good, 0o600); err != nil {
		t.Fatal(err)
	}

	// Same path twice must be refused.
	if _, _, err := ClientCheck(SuiteRetry, origPath, origPath); err == nil || !strings.Contains(err.Error(), "separate captures") {
		t.Fatalf("expected separate captures error, got %v", err)
	}
	// Only one file must be refused.
	if _, _, err := ClientCheck(SuiteRetry, origPath, ""); err == nil {
		t.Fatal("expected error when only --original is given")
	}
	// Both valid -> pass.
	raw, pass, err := ClientCheck(SuiteRetry, origPath, candPath)
	if err != nil || !pass {
		t.Fatalf("expected pass, got pass=%v err=%v raw=%s", pass, err, raw)
	}
	var rep ClientCheckReport
	if err := json.Unmarshal(raw, &rep); err != nil {
		t.Fatal(err)
	}
	if rep.Cases != 4 || !rep.Passed || len(rep.OriginalFailed) != 0 || len(rep.CandidateFailed) != 0 {
		t.Fatalf("unexpected report: %+v", rep)
	}

	// Duplicate JSON key in evidence must be rejected.
	dupPath := filepath.Join(dir, "dup.json")
	dup := strings.Replace(string(good), `"status":200`, `"status":500,"status":200`, 1)
	if err := os.WriteFile(dupPath, []byte(dup), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ClientCheck(SuiteRetry, origPath, dupPath); err == nil || !strings.Contains(err.Error(), "invalid evidence JSON") {
		t.Fatalf("expected invalid evidence JSON on duplicate key, got %v", err)
	}
}

func TestClientCheckLocalTransport(t *testing.T) {
	raw, err := LocalTransport()
	if err != nil {
		t.Fatalf("LocalTransport failed: %v", err)
	}
	v, err := jsonv.ParseUnique(raw)
	if err != nil {
		t.Fatal(err)
	}
	if v.Kind() != jsonv.Array || len(v.Items()) != 3 {
		t.Fatalf("expected 3 local transport rows, got %s", raw)
	}
}
