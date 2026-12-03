package report

import (
	"errors"
	"strings"
	"testing"
)

// The reference's `an_unreadable_switch_state_is_an_error_not_the_unsupported_label` (src/card.rs).
func TestParityAnUnreadableSwitchStateIsAnErrorNotTheUnsupportedLabel(t *testing.T) {
	// A unit `enable` cannot switch: no state, and the state is not even read.
	got, err := switchState(false, func() (bool, error) { panic("not read for an unsupported unit") })
	if got != nil || err != nil {
		t.Errorf("unsupported: %v %v", got, err)
	}
	// One it can: its state.
	for _, want := range []bool{true, false} {
		got, err := switchState(true, func() (bool, error) { return want, nil })
		if err != nil || got == nil || *got != want {
			t.Errorf("%v: %v %v", want, got, err)
		}
	}
	// A failed read must not become nil, which the card words as "not switched by `enable`".
	_, err = switchState(true, func() (bool, error) { return false, errors.New("go/audit.jsonl changed") })
	if err == nil || !strings.Contains(err.Error(), "reading whether the unit is switched on") {
		t.Errorf("%v", err)
	}
}
