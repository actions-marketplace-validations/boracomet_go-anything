package app

// WriteReport groups an outcome's failures and writes its replay-report.md (rust-anything's
// `write_report(grouped(..))`): a library front door replays without running a build.
func WriteReport(out *ReplayOutcome) error {
	out.Groups = groupsOf(out.Failures)
	return writeReport(out)
}
