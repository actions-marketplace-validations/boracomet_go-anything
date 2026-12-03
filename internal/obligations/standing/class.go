package standing

// The verdict on an entry of the fallback journal (rust-anything's `standing/fallbacks/classify.rs`
// `Class` and `Judged`), as far as `waive` and the World need it. fallbacks_classify.go extends
// Judged with the journal entry (JudgedFallback), which World.fallbacks holds.

// ClassKind is which verdict an entry of the fallback journal got.
type ClassKind int

const (
	// Refused: the original refused it (non-zero exit, response outside 2xx or absent): it says
	// nothing about what the program must do.
	Refused ClassKind = iota
	// Recorded: a recorded case has the same entry.
	Recorded
	// Explained: the registry reads it: a command or a route the original declares (By).
	Explained
	// Outside: neither recorded nor explained: served by the original, and nothing that was read
	// covers it (Why).
	Outside
)

// Class is the verdict on an entry of the fallback journal.
type Class struct {
	Kind ClassKind
	// By is what explains the entry (Explained).
	By string
	// Gains are the obligations without a case that a case of this entry would cover
	// (Explained).
	Gains []string
	// Why is why nothing covers the entry (Outside).
	Why string
}

// Judged is a journal entry and what was concluded about it.
type Judged struct {
	ID    string
	Class Class
}

// Blocks: does it block, as long as no waiver covers it? Only an entry outside the registry
// blocks.
func (j Judged) Blocks() bool { return j.Class.Kind == Outside }
