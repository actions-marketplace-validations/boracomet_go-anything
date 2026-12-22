package cli

import (
	"strings"
	"testing"
)

func TestTheComparingAndTimingCommandsRefuseWhatTheyCannotRun(t *testing.T) {
	for args, want := range map[string]string{
		"equiv .":                                 "`--reference <file or folder>`, or `--base",
		"equiv . --base a --reference b":          "none of the others can be",
		"equiv /no/such/module-go --base a":       "bridge",
		"worth-it .":                              "then the workload after `--`",
		"worth-it -- node x":                      "then the workload after `--`",
		"worth-it . --target 1 -- node x":         "a speedup above 1 and at most 100",
		"worth-it . --target 101 -- node x":       "a speedup above 1 and at most 100",
		"worth-it . --lang go -- node x":          "invalid value",
		"profile --hotpath":                       "takes one port module",
		"profile . --hotpath -- node x":           "takes no workload",
		"profile . --hotpath --lang ts":           "takes no workload",
		"profile . --hotpath --pprof cpu.pb":      "takes no workload",
		"profile /no/such/module-go --hotpath":    "made by `bridge`",
		"mutate /no/such/module-go --hunt --json": "bridge",
	} {
		if _, err := measureRun(t, strings.Fields(args)...); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v (want %q)", args, err, want)
		}
	}
}
