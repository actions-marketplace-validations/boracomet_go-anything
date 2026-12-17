package doctor

import (
	"encoding/json"
	"strings"
	"testing"
)

// Upstream 5.3.0 #1262, #1785: `doctor --json` has a top-level `ok` that matches the exit status,
// and the verdict names the required checks that failed, saying "not in place" for one that is
// there but outdated or not ours.
func TestGapDoctorOkAndTheVerdictNamesWhatFailed(t *testing.T) {
	r := Report{Checks: []Check{
		{Name: "go", Status: Outdated, Required: true, Detail: "go1.2", Fix: "install go"},
		{Name: "cgo", Status: Missing, Required: true, Detail: "no cc", Fix: "install cc"},
		{Name: "node", Status: Missing, Detail: "none", Fix: "install node"},
	}}
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		OK     *bool   `json:"ok"`
		Checks []Check `json:"checks"`
	}
	if err := json.Unmarshal(data, &got); err != nil || got.OK == nil || *got.OK || len(got.Checks) != 3 {
		t.Fatalf("%s: %v", data, err)
	}
	if text := Text(r); !strings.Contains(text, "Something required is not in place: go, cgo.") {
		t.Errorf("%s", text)
	}
	r.Checks[0].Status = Missing
	if text := Text(r); !strings.Contains(text, "Something required is missing: go, cgo.") {
		t.Errorf("%s", text)
	}
}
