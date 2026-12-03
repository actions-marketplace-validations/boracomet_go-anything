# Decisions

## ADR-001: Allow `colorsys.py` a port up to 8x its lines

Status: accepted (2026-12-03)

Context: `colorsys.py` is 121 lines because Python's dynamic types do the work. The six functions
have no annotations, so callers pass ints as well as floats, and an int stays an int through `+`,
`-`, `*` and `%` and can come back out (`hsv_to_rgb(0, 0, 7)` is `(7, 7, 7)`); `/` gives a float;
the wrong types answer with Python's own `TypeError` and `ZeroDivisionError` texts, which
`record --messages` compares. Go's type system has no counterpart for any of that, so the port
carries it: a Python value model (int, float, bool, str, list, dict, None), its arithmetic and
comparisons with Python's messages, CPython's floored float `%`, and unbounded ints. The port is
937 lines (7.7x), over the 3x plus 50 that `gate` allows without a decision.

Decision: `gate` passes the `size` check for `colorsys.py` up to 8x the original's lines plus 50.

Consequences: A port over 8x still fails. The extra code is not a restatement of the six
formulas: each behavior is recorded in `go/colorsys-go/cases.jsonl` and the port has to
reproduce it, including the exact error text of the Python version it was recorded with.
