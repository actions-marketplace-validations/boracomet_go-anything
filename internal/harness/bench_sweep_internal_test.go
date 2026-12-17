package harness

import (
	"reflect"
	"testing"
)

func TestParseSweepSizes(t *testing.T) {
	got, err := parseSweepSizes("", 120)
	if err != nil || !reflect.DeepEqual(got, []int{1, 2, 5, 10, 20, 50, 100, 120}) {
		t.Errorf("default: %v %v", got, err)
	}
	if got, _ := parseSweepSizes("10, 2,10,1", 5); !reflect.DeepEqual(got, []int{1, 2, 10}) {
		t.Errorf("given: %v", got)
	}
	if _, err := parseSweepSizes("1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17", 5); err == nil {
		t.Error("17 sizes accepted")
	}
}

func TestJudgeSweepNeedsASustainedWin(t *testing.T) {
	r := &SweepResult{Rows: []SweepRow{
		{Size: 1, OriginalNs: []float64{10, 10, 10, 10, 10}, BatchNs: []float64{20, 20, 20, 20, 20}},
		{Size: 10, OriginalNs: []float64{10, 10, 10, 10, 10}, BatchNs: []float64{5, 5, 5, 5, 20}},
		{Size: 100, OriginalNs: []float64{10, 10, 10, 10, 10}, BatchNs: []float64{1, 1, 1, 1, 1}},
	}}
	judgeSweep(r)
	if r.SmallestWin == nil || *r.SmallestWin != 10 || r.Rows[0].Win || !r.Rows[1].Win {
		t.Errorf("%+v", r)
	}
	// A win that does not last to the larger sizes is no sustained win.
	r = &SweepResult{Rows: []SweepRow{
		{Size: 1, OriginalNs: []float64{10, 10, 10, 10, 10}, BatchNs: []float64{1, 1, 1, 1, 1}},
		{Size: 10, OriginalNs: []float64{10, 10, 10, 10, 10}, BatchNs: []float64{20, 20, 20, 20, 20}},
	}}
	judgeSweep(r)
	if r.SmallestWin != nil {
		t.Errorf("%+v", r)
	}
}
