package standing

// fallbackFact is what the standing reads of a judged journal entry.
type fallbackFact struct {
	id, kind, summary string
	status            *int
}

func fallbackFacts(j JudgedFallback) fallbackFact {
	var status *int
	if j.Entry.Status != nil {
		s := int(*j.Entry.Status)
		status = &s
	}
	return fallbackFact{id: j.ID, kind: j.Entry.KindName(), summary: j.Entry.Summary(), status: status}
}
