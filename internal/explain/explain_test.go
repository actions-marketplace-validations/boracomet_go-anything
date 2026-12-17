package explain

import (
	"strings"
	"testing"
)

func TestExplainContainsAllRequiredGoTopicsWithWhatToTest(t *testing.T) {
	required := []string{
		"shadowed-err",
		"typed-nil",
		"map-order",
		"integer-wrap",
		"goroutine-races",
		"slice-aliasing",
		"defer-in-loops",
		"bytes-vs-runes",
		"time-zones",
		"float-formatting",
	}
	seen := map[string]bool{}
	for _, topic := range All() {
		if seen[topic.ID] {
			t.Fatalf("duplicate topic ID %q", topic.ID)
		}
		seen[topic.ID] = true
		if topic.Title == "" || topic.Summary == "" || topic.Mistake == "" || topic.Fix == "" {
			t.Errorf("topic %q has empty prose fields", topic.ID)
		}
		if len(topic.WhatToTest) == 0 {
			t.Errorf("topic %q has no what_to_test items", topic.ID)
		}
	}
	for _, id := range required {
		if !seen[id] {
			t.Errorf("missing required topic %q", id)
		}
		got, err := Lookup(id)
		if err != nil || got.ID != id {
			t.Errorf("Lookup(%q) = (%q, %v)", id, got.ID, err)
		}
	}
}

func TestExplainLookupNormalizesAndRejectsUnknownTopic(t *testing.T) {
	got, err := Lookup("Shadowed_Err")
	if err != nil || got.ID != "shadowed-err" {
		t.Fatalf("Lookup normalized failed: (%+v, %v)", got, err)
	}
	got, err = Lookup("slice append")
	if err != nil || got.ID != "slice-aliasing" {
		t.Fatalf("Lookup alias failed: (%+v, %v)", got, err)
	}
	if _, err := Lookup("no-such-topic"); err == nil || !strings.Contains(err.Error(), "unknown topic") || !strings.Contains(err.Error(), "shadowed-err") {
		t.Fatalf("expected unknown topic error listing valid topics, got %v", err)
	}
}

func TestExplainFormatting(t *testing.T) {
	list := FormatList()
	if !strings.Contains(list, "shadowed-err") || !strings.Contains(list, "float-formatting") {
		t.Fatalf("FormatList missing topics:\n%s", list)
	}
	topic, err := Lookup("typed-nil")
	if err != nil {
		t.Fatal(err)
	}
	body := FormatTopic(topic)
	for _, want := range []string{"Mistake:", "Fix:", "What to test:"} {
		if !strings.Contains(body, want) {
			t.Errorf("FormatTopic missing %q:\n%s", want, body)
		}
	}
}
