package mcp

import (
	"os"
	"runtime"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lift"
)

// failureKind is one kind of tool failure: a stable code, whether the same call may succeed
// when retried, and the next step, where {path} is the call's module, repo or root.
type failureKind struct {
	code      string
	retryable bool
	matches   func(text string) bool
	next      string
}

// failures are checked in order; the first match wins, `failed` otherwise.
var failures = []failureKind{
	// `force` or `accept_*` without the user's word for it (see refuseLoosening).
	{"owner_decision_required", false, func(t string) bool {
		return strings.HasPrefix(t, "`") && strings.Contains(t, ownerDecides) && !strings.Contains(t, "\n")
	}, "ask the user, and wait for their answer"},
	// An argument of the wrong type: checked first, since the value it quotes may contain text
	// another rule matches, such as "still running after".
	{"invalid_arguments", false, func(t string) bool {
		return strings.HasPrefix(t, "`") && strings.Contains(t, "` must be ") && !strings.Contains(t, "\n")
	}, ""},
	{"invalid_arguments", false, func(t string) bool {
		return strings.HasPrefix(t, "`") && strings.Contains(t, "` is not an argument of `") && !strings.Contains(t, "\n")
	}, ""},
	{"invalid_arguments", false, func(t string) bool {
		return strings.HasPrefix(t, "`arguments` must be ") && !strings.Contains(t, "\n")
	}, ""},
	// A combination the command refuses: the device flags without the android profile.
	{"invalid_arguments", false, func(t string) bool {
		return strings.HasPrefix(t, "`--") && !strings.Contains(t, "\n") &&
			(strings.Contains(t, "` need `--profile android`") || strings.Contains(t, "` needs `--profile android`"))
	}, ""},
	// Before the other substantive rules: a refusal of `app_lift` also lists other blockers
	// (replay, gate) whose text could look like another entry; this one is recognised by the very
	// sentences `lift` writes for the registry, not by a copy.
	{"obligations_open", false, func(t string) bool {
		for _, line := range strings.Split(t, "\n") {
			if lift.IsObligationBlocker(line) {
				return true
			}
		}
		return false
	}, core.Name + " obligations {path} --check"},
	// A folder that is not there, a module that was never bridged and a recording that no longer
	// matches are named as such, not as the code a crash gets (upstream #1470, #1561, #1326).
	{"not_found", false, func(t string) bool { return strings.HasPrefix(t, "no folder ") }, ""},
	{"not_bridged", false, func(t string) bool { return strings.Contains(t, "run `"+core.Name+" bridge` first") },
		core.Name + " bridge <repo> <unit>"},
	{"cases_mismatch", false, func(t string) bool {
		return strings.Contains(t, "recorded cases match; switch it on once they all do")
	}, core.Name + " diff {path}"},
	{"program_not_found", false, func(t string) bool {
		return strings.HasPrefix(t, "check the workload command (`") && strings.HasSuffix(t, " not found)")
	}, "give a command that exists after `--`"},
	{"timed_out", true, func(t string) bool { return strings.Contains(t, "still running after") },
		"retry; if it times out again, restart the MCP server with " + EnvCommandTimeout + " set higher"},
	{"no_recording", false, func(t string) bool {
		return (strings.Contains(t, "no recorded cases") || strings.Contains(t, "no cases in")) && strings.Contains(t, "app record")
	}, core.Name + " app record {path} -- <command that runs the original>"},
	{"no_recording", false, func(t string) bool {
		return strings.Contains(t, "no recorded cases") || strings.Contains(t, "holds no recorded case")
	}, core.Name + " record {path}"},
	// `enable` after a gate that found a wrong answer; before stale_recording, since the check it
	// quotes may name an original that changed.
	{"gate_failed", false, func(t string) bool {
		return strings.HasPrefix(t, "not switching ") && strings.Contains(t, "the last `gate` of this port failed on ")
	}, "fix what it names, then " + core.Name + " gate {path}"},
	{"stale_recording", false, func(t string) bool { return strings.Contains(t, "changed since it was recorded") },
		core.Name + " record {path}"},
	{"missing_tool", false, func(t string) bool {
		return strings.Contains(t, "not found") && strings.Contains(t, "`"+core.Name+" doctor`")
	}, core.Name + " doctor"},
	// A library that is not the port's as it is now (build.RequireCurrent).
	{"stale_build", false, func(t string) bool {
		return strings.Contains(t, "so this would not test the current port; run `"+core.Name+" build ")
	}, core.Name + " build {path}"},
	{"build_failed", false, func(t string) bool {
		return strings.Contains(t, "go build") && strings.Contains(t, "failed")
	}, "fix the compiler errors in the message, then " + core.Name + " build {path}"},
	{"invalid_arguments", false, func(t string) bool {
		return strings.HasPrefix(t, "missing `") && !strings.Contains(t, "\n") && !strings.Contains(t, ": ")
	}, ""},
	{"unknown_tool", false, func(t string) bool { return strings.HasPrefix(t, "unknown tool `") },
		"call tools/list for the tool names"},
}

// failure is the structuredContent of a failed tool call: a code to branch on, the message,
// whether the same call may succeed when retried, and the next step.
func failure(text string, args map[string]any) map[string]any {
	out := map[string]any{"code": "failed", "message": text, "retryable": false, "next": nil}
	for _, k := range failures {
		if !k.matches(text) {
			continue
		}
		out["code"], out["retryable"] = k.code, k.retryable
		if k.next != "" {
			out["next"] = strings.ReplaceAll(k.next, "{path}", failurePath(args))
		}
		break
	}
	return out
}

// failurePath is the call's module, repo or root as a person would type it after a command.
func failurePath(args map[string]any) string {
	for _, key := range []string{"module", "repo", "root"} {
		if p, ok := args[key].(string); ok {
			return cliPath(p)
		}
	}
	return "<module>"
}

// cliPath is a path as a person types it in a shell: bare when it is plain, quoted when it is
// not. On Windows outside a Unix-like shell the quote is a double quote.
func cliPath(path string) string {
	plain := path != ""
	for _, r := range path {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_./:@%+=,-", r)) {
			plain = false
		}
	}
	if plain {
		return path
	}
	if runtime.GOOS == "windows" && os.Getenv("MSYSTEM") == "" {
		return `"` + path + `"`
	}
	return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
}
