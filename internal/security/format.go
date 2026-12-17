package security

import (
	"fmt"
	"io"
	"strings"
)

// FormatList writes a human-readable table of all 11 checks.
func FormatList(w io.Writer, rep *ListReport) {
	fmt.Fprintln(w, rep.Warning)
	fmt.Fprintln(w)
	for _, c := range rep.Checks {
		fmt.Fprintf(w, "%-20s %s\n", c.ID, c.Title)
		fmt.Fprintf(w, "  %s\n", c.Summary)
		fmt.Fprintf(w, "  Compares: %s\n", c.Compares)
	}
}

// FormatInit writes the list of generated TOML plan paths.
func FormatInit(w io.Writer, rep *InitReport) {
	fmt.Fprintln(w, rep.Warning)
	fmt.Fprintf(w, "Wrote %d security plan file(s) in %s:\n", len(rep.Files), rep.OutDir)
	for _, f := range rep.Files {
		fmt.Fprintf(w, "  %s\n", f)
	}
	fmt.Fprintln(w, "Edit the plan, export the required identity environment variables, and run:")
	fmt.Fprintln(w, "  go-anything security run <plan.toml> --original http://127.0.0.1:<orig-port> --port http://127.0.0.1:<port-port>")
}

// FormatReport writes a human-readable parity report showing what both sides did and Go fixes.
func FormatReport(w io.Writer, rep *Report) {
	fmt.Fprintln(w, rep.Warning)
	if rep.OriginalURL != "" || rep.PortURL != "" {
		fmt.Fprintf(w, "Original: %s  Port: %s  Strict: %t\n", rep.OriginalURL, rep.PortURL, rep.Strict)
	}
	fmt.Fprintf(w, "Summary: total=%d pass=%d regression=%d stricter=%d shared=%d not_checked=%d\n\n",
		rep.Summary.Total, rep.Summary.Pass, rep.Summary.Regression, rep.Summary.Stricter, rep.Summary.Shared, rep.Summary.NotChecked)

	for _, c := range rep.Checks {
		fmt.Fprintf(w, "[%s] %s (%s): %s\n", strings.ToUpper(string(c.Status)), c.ID, c.Title, c.Summary)
		if c.Status == StatusNotChecked {
			continue
		}
		for _, f := range c.Findings {
			if f.Status == StatusPass && c.Status == StatusPass {
				continue
			}
			fmt.Fprintf(w, "  - [%s] %s: %s\n", strings.ToUpper(string(f.Status)), f.Case, f.Summary)
			if f.Original != "" {
				fmt.Fprintf(w, "    original: %s\n", f.Original)
			}
			if f.Port != "" {
				fmt.Fprintf(w, "    port:     %s\n", f.Port)
			}
		}
		if c.GoFix != "" && (c.Status == StatusRegression || c.Status == StatusShared) {
			fmt.Fprintln(w, "  Go fix:")
			for _, line := range strings.Split(c.GoFix, "\n") {
				fmt.Fprintf(w, "    %s\n", line)
			}
		}
	}
}

// FormatDemo writes the broken-refused vs fixed-passing demo output for each check.
func FormatDemo(w io.Writer, rep *DemoReport) {
	fmt.Fprintln(w, "Synthetic loopback security parity demo (original vs broken port vs fixed port):")
	fmt.Fprintln(w)
	for _, item := range rep.Checks {
		brokenMark := "FAIL"
		if item.BrokenRefused {
			brokenMark = "REFUSED (regression caught)"
		}
		fixedMark := "FAIL"
		if item.FixedPassed {
			fixedMark = "PASS"
		}
		fmt.Fprintf(w, "%-20s broken=%s | fixed=%s\n", item.ID, brokenMark, fixedMark)
		if item.BrokenResult.Original != "" || item.BrokenResult.Port != "" {
			fmt.Fprintf(w, "  broken check: %s\n", item.BrokenResult.Summary)
			fmt.Fprintf(w, "    original: %s\n", item.BrokenResult.Original)
			fmt.Fprintf(w, "    port:     %s\n", item.BrokenResult.Port)
		}
		if item.BrokenResult.GoFix != "" {
			fmt.Fprintln(w, "  Go fix:")
			for _, line := range strings.Split(item.BrokenResult.GoFix, "\n") {
				fmt.Fprintf(w, "    %s\n", line)
			}
		}
	}
	fmt.Fprintln(w)
	if rep.Passed {
		fmt.Fprintf(w, "Demo passed: all %d check(s) refused the broken port and passed the fixed port.\n", len(rep.Checks))
	} else {
		fmt.Fprintf(w, "Demo failed: one or more synthetic checks did not match expected outcomes.\n")
	}
}
