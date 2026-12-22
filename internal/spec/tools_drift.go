package spec

// driftTools ask whether the original still gives the recorded answers (harness.AskAgain).
func driftTools() []Tool {
	return []Tool{{
		Name: "drift", Title: "Check unit drift", Command: []string{"drift"}, JSON: true,
		Hints: Hints{Idempotent: true, OpenWorld: true},
		Description: "Whether the original still gives the recorded answers: asks it every recorded input of one unit again and " +
			"lists each answer that is different now in `cases`, with the input, `was`, `now` and `port` (`old`, `new`, `neither` " +
			"or `both`: which of the two the built port gives; `port_not_checked` says why when it was not asked). Finds what a " +
			"file check cannot: a package update, another runtime version, a data file. `drifted` is true when an answer changed; " +
			"`unstable` counts inputs the original answers differently from one run to the next, which is not a change. Writes no " +
			"file of the recording, so one that is out of date stays so (`recording_problems`): `record` again to follow the " +
			"original. No change found means no recorded answer changed, not that the original is the same. For a whole CLI or " +
			"server use `app_drift`.",
		Params: []Param{
			moduleParam(),
			resolveFrom(),
			{Name: "sandbox", Kind: Boolean, Flag: "sandbox",
				Description: "Run the original as record's sandbox does: no network, its repository read-only and a CPU limit and, on Linux only, a memory limit."},
			{Name: "all", Kind: Boolean, Flag: "all", Description: "List every case, not only the first 20 (`cases_left_out` counts the rest)."},
			nodeArgs(),
		},
	}}
}
