package cli

// The contract of `--json` for tools that read go-anything's output (rust-anything's `main`,
// src/main.rs `wants_json`, `error_code`, `version_json`): `--version --json` names the program,
// its version and the schema of every output, and under `--json` a command that fails prints its
// failure as JSON on stdout too, so a tool never has to parse a sentence from stderr. Both are
// attached to the root from here, so root.go (the integrator's) stays as it is.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/state"
)

// outputSchemas are the commands whose `--json` output carries a schema (rust-anything's
// `state::SCHEMAS`).
var outputSchemas = []string{"map", "gate", "diff", "report", "enable", "disable", "selftest", "error", "spec-check", "spec-approve", "spec-approved", "explore",
	"confidence", "next", "mutate", "contract", "analyze", "profile", "obligations", "evidence", "standing", "fallbacks",
	"equiv", "worth-it", "profile-hotpath"}

func init() {
	cobra.AddTemplateFunc("goAnythingVersionJSON", versionJSON)
	Register(func(root *cobra.Command) {
		root.Flags().Bool("json", false, "with --version: print the name, the version and the schema of every output as JSON")
		// `<name> <version>`, as the reference prints it; the JSON form with --json.
		root.SetVersionTemplate(`{{with goAnythingVersionJSON .}}{{.}}{{else}}{{.Name}} {{.Version}}{{end}}` + "\n")
		root.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
			failAsJSON(cmd)
			return nil
		}
	})
}

// versionJSON is the `--version --json` answer, or "" without --json.
func versionJSON(cmd *cobra.Command) string {
	if on, err := cmd.Flags().GetBool("json"); err != nil || !on {
		return ""
	}
	schemas := map[string]string{}
	for _, c := range outputSchemas {
		schemas[c] = state.Schema(c)
	}
	data, err := json.Marshal(struct {
		Name    string            `json:"name"`
		Version string            `json:"version"`
		Schemas map[string]string `json:"schemas"`
	}{core.Name, Version, schemas})
	if err != nil {
		return ""
	}
	return string(data)
}

// wantsJSON says whether the command was asked for JSON output (`--json` or `--json-events`).
func wantsJSON(cmd *cobra.Command) bool {
	for _, name := range []string{"json", "json-events"} {
		if f := cmd.Flags().Lookup(name); f != nil && f.Value.String() == "true" {
			return true
		}
	}
	return false
}

// failAsJSON makes a failure of cmd, run with --json, print `{"schema": error@1, "error":
// {"code", "message"}}` on stdout; the error still goes back to Execute, which says it on stderr
// and exits 2. A verdict (exit 1) is the command's own JSON answer and is left alone.
func failAsJSON(cmd *cobra.Command) {
	run := cmd.RunE
	if run == nil {
		return
	}
	cmd.RunE = func(c *cobra.Command, args []string) error {
		err := run(c, args)
		var v verdict
		if err == nil || errors.As(err, &v) || !wantsJSON(c) {
			return err
		}
		data, merr := json.Marshal(map[string]any{
			"schema": state.Schema("error"),
			"error":  map[string]string{"code": errorCode(err), "message": err.Error()},
		})
		if merr != nil {
			return err
		}
		fmt.Fprintln(c.OutOrStdout(), string(data))
		return err
	}
}

// errorCode is the code a tool branches on (rust-anything's `error_code`).
func errorCode(err error) string {
	text := err.Error()
	switch {
	case strings.Contains(text, "recorded cases match; switch it on once they all do"):
		return "cases_mismatch"
	case strings.Contains(text, "run `"+core.Name+" bridge` first"):
		return "not_bridged"
	case strings.Contains(text, "run `"+core.Name+" record` first"):
		return "not_recorded"
	case strings.HasPrefix(text, "no folder") || errors.Is(err, os.ErrNotExist) || strings.Contains(text, "no such file or directory"):
		return "not_found"
	}
	return "failed"
}
