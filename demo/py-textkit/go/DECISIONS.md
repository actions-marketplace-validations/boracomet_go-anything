# Decisions

## ADR-001: Allow `textkit.py` a port up to 7x its lines
Status: accepted (2026-12-02)
Context: `textkit.py` is 62 lines because Python's standard library does the work: `str.split`, `splitlines`, `isidentifier`, `repr`, full case mappings, unbounded ints and float formatting. Go's standard library has no counterpart for those, so the port carries them, and it is 405 lines (6.5x), over the 3x plus 50 that `gate` allows without a decision.
Decision: `gate` passes the `size` check for `textkit.py` up to 7x the original's lines plus 50.
Consequences: A port over 7x still fails. The port is not bloated: each of these behaviors is recorded in `go/textkit-go/cases.jsonl` and the port has to reproduce it.
