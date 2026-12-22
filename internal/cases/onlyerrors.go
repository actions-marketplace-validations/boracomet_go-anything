package cases

// AlmostOnlyErrors are the functions that returned a value on at most one in twenty of their
// recorded cases: the recording compares little but their errors.
func AlmostOnlyErrors(ss []Summary) []Summary {
	var out []Summary
	for _, s := range ss {
		if s.Cases >= minCases && (s.Cases-s.Threw)*20 <= s.Cases {
			out = append(out, s)
		}
	}
	return out
}
