package app

import "strings"

// What `app drift` (internal/drift) needs from this package, as rust-anything's `drift.rs`
// reaches into `app.rs`.

// ReplayUnwritten is Replay without writing replay-report.md (rust-anything's
// `replay_unwritten`): `app drift` replays the original and the build and leaves that report as
// it was.
func ReplayUnwritten(opts ReplayOptions) (*ReplayOutcome, error) {
	out, err := replayCases(opts)
	if err != nil {
		return nil, err
	}
	out.Groups = groupsOf(out.Failures)
	return out, nil
}

// UnrecordedExamples are the examples in a CLI's docs that no recorded case runs, each as the
// shell line `<name> <args...>`, in the order the docs give them (rust-anything's
// `unrecorded_examples`). A server's are internal/apphttp's.
func UnrecordedExamples(repo string, config *Config) ([]string, error) {
	specs, err := loadSpecs(Dir(repo))
	if err != nil {
		return nil, err
	}
	recorded := map[string]bool{}
	for _, s := range specs {
		recorded[s.c.key()] = true
	}
	seen := map[string]bool{}
	out := []string{}
	for _, c := range findExamples(repo, appNames(repo, config.Run, config.Name)) {
		k := c.key()
		if recorded[k] || seen[k] {
			continue
		}
		seen[k] = true
		words := []string{ShellQuote(config.Name)}
		for _, a := range c.Args {
			words = append(words, ShellQuote(a))
		}
		out = append(out, strings.Join(words, " "))
	}
	return out, nil
}

// StablePaths replaces the per-run sandbox and temporary paths, as replay-report.md does.
func StablePaths(text string) string { return stablePaths(text) }

// ShellLine is words quoted for a shell and joined.
func ShellLine(words []string) string { return shellLine(words) }

// CheckTimeout refuses a timeout of 0 seconds.
func CheckTimeout(secs *uint64) error { return checkTimeout(secs) }
