# Decisions

## ADR-001: Allow `Sources/ArgumentParserStrings/Functions.swift` a port up to 11x its lines
Status: accepted (2026-12-03)
Context: `Functions.swift` is 22 lines of code because each function only calls the helper of the same name in `StringExtensions.swift`, the 195-line file from swift-argument-parser that is what the port really replaces. `gate` measures the unit's own file, so the port is 223 lines (10.1x), over the 3x plus 50 it allows without a decision. Swift counts, compares and splits a String by extended grapheme cluster and compares Characters by canonical equivalence, and Go's standard library has neither: the port carries the cluster cutting (uniseg), the comparison (x/text) and the case rules.
Decision: `gate` passes the `size` check for `Sources/ArgumentParserStrings/Functions.swift` up to 11x the original's lines plus 50.
Consequences: A port over 13x still fails. The behaviors that take the lines are recorded in `go/argparse-strings-go/cases.jsonl` (clusters, canonical equivalence, Unicode case, the calls Swift stops on), and the port has to reproduce them.
