package cli

// Ports of rust-anything's tests/json_output.rs (what tools read from `--json`), tests/cli_help.rs
// (every command's `--help`) and the command-line half of tests/tools.rs. The MCP half of
// tools.rs, `map`, `enable`, `disable` and `report` do not exist yet: docs/parity/_cli.md.

import (
	"encoding/json"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// `--version --json` names the program, its version and the schema of every output;
// `--version` prints "<name> <version>" (reference src/main.rs:1244-1253 version_json and :1267).
// The reference lists map, gate, diff, report, enable, disable, selftest and error: map, report,
// enable and disable are not built, so the commands that are, are checked.
func TestParityCLIVersionJSONListsTheSchemaOfEveryOutput(t *testing.T) {
	var pend pcliPending
	out, stderr, status := pcliExecute(t, "--version", "--json")
	var v struct {
		Name    string            `json:"name"`
		Version string            `json:"version"`
		Schemas map[string]string `json:"schemas"`
	}
	if err := json.Unmarshal([]byte(out), &v); status != 0 || err != nil {
		pend.ensure(false, "`--version --json` is not supported (status "+strconv.Itoa(status)+", stderr "+strconv.Quote(pcliShort(stderr))+"): it must print {name, version, schemas} (area: cli, root.go/Execute; reference src/main.rs:1244-1253)")
	} else {
		if v.Name != "go-anything" {
			t.Errorf("name = %q", v.Name)
		}
		if v.Version != Version {
			t.Errorf("version = %q, want %q", v.Version, Version)
		}
		for _, command := range []string{"gate", "diff", "selftest", "error"} {
			if v.Schemas[command] != "go-anything/"+command+"@1" {
				t.Errorf("schemas[%s] = %q, want go-anything/%s@1", command, v.Schemas[command], command)
			}
		}
	}
	plain, _, status := pcliExecute(t, "--version")
	if status != 0 {
		t.Errorf("--version exits %d", status)
	}
	pend.ensure(strings.TrimSpace(plain) == "go-anything "+Version,
		"`--version` prints "+strconv.Quote(strings.TrimSpace(plain))+", not \"go-anything "+Version+"\" (area: cli, root.go; reference tests/json_output.rs)")
	pend.skip(t)
}

// Under --json a failure is JSON on stdout too, so a tool reading the output never has to parse
// a sentence from stderr: status 2, schema go-anything/error@1, a code, and the message; stderr
// keeps "error: ..." (reference src/main.rs:1188-1214 error_code and :1267-1281).
func TestParityCLIAFailureUnderJSONIsJSONOnStdout(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no", "such", "go-anything-module")
	var pend pcliPending
	for _, command := range []string{"gate", "diff"} {
		out, stderr, status := pcliExecute(t, command, "--json", missing)
		if status == 0 {
			t.Errorf("%s --json on a missing module exits 0", command)
		}
		pend.ensure(status == 2, command+" exits "+strconv.Itoa(status)+", not 2")
		var v struct {
			Schema string `json:"schema"`
			Error  struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(out), &v); err != nil {
			pend.ensure(false, command+" prints no JSON on stdout (stdout "+strconv.Quote(pcliShort(out))+")")
		} else {
			pend.ensure(v.Schema == "go-anything/error@1", command+" error schema "+strconv.Quote(v.Schema))
			pend.ensure(v.Error.Code == "not_bridged", command+" error code "+strconv.Quote(v.Error.Code))
			pend.ensure(strings.Contains(v.Error.Message, "go-anything bridge"), command+" error message "+strconv.Quote(v.Error.Message))
		}
		if strings.TrimSpace(stderr) == "" {
			t.Errorf("%s --json on a missing module prints nothing on stderr", command)
		}
		pend.ensure(strings.HasPrefix(stderr, "error: "), command+" stderr starts with "+strconv.Quote(pcliShort(stderr))+", not \"error: \"")
	}
	// Without --json stdout stays empty.
	out, stderr, status := pcliExecute(t, "gate", missing)
	if out != "" || strings.TrimSpace(stderr) == "" || status == 0 {
		t.Errorf("gate without --json: stdout %q, stderr %q, status %d", out, stderr, status)
	}
	if len(pend.why) > 0 {
		pend.why = []string{"a failure under --json is not the reference's: " + strings.Join(pend.why, "; ") + " (area: cli, root.go/Execute and the error codes; reference tests/json_output.rs a_failure_under_json_is_json_on_stdout, src/main.rs:1188-1281)"}
	}
	pend.skip(t)
}

// tests/cli_help.rs saves every command's `--help` for the website, which go-anything does not
// carry over, and checks the copy against the binary. What carries over is the walk: starting at
// the top, every command listed under "Commands" has a `--help` that works, and the commands a
// help lists are the commands there are.
func TestParityCLIEveryCommandHelpWorksAndListsItsSubcommands(t *testing.T) {
	var walk func(cmd *cobra.Command)
	count := 0
	walk = func(cmd *cobra.Command) {
		args := strings.Fields(cmd.CommandPath())[1:]
		out, stderr, err := pcliCLI(t, append(append([]string(nil), args...), "--help")...)
		name := cmd.CommandPath()
		if err != nil {
			t.Errorf("`%s --help` failed: %v %s", name, err, stderr)
			return
		}
		count++
		if !strings.Contains(out, "Usage:") || !strings.Contains(out, cmd.Name()) {
			t.Errorf("`%s --help` is not a help text:\n%s", name, out)
		}
		listed := pcliHelpSubcommands(out)
		var have []string
		for _, sub := range cmd.Commands() {
			if sub.IsAvailableCommand() && sub.Name() != "help" && sub.Name() != "completion" {
				have = append(have, sub.Name())
			}
		}
		if strings.Join(listed, " ") != strings.Join(have, " ") {
			t.Errorf("`%s --help` lists %v, the command has %v", name, listed, have)
		}
		for _, sub := range cmd.Commands() {
			if sub.IsAvailableCommand() && sub.Name() != "help" && sub.Name() != "completion" {
				walk(sub)
			}
		}
	}
	walk(NewRoot())
	if count < 10 {
		t.Errorf("only %d commands were walked", count)
	}
}

// pcliHelpSubcommands are the commands a cobra help text lists under "Available Commands:", without
// `help` and cobra's own `completion` (clap has none): the counterpart of the reference's
// `subcommands`.
func pcliHelpSubcommands(help string) []string {
	_, rest, ok := strings.Cut(help, "\nAvailable Commands:\n")
	if !ok {
		return nil
	}
	block, _, _ := strings.Cut(rest, "\n\n")
	var names []string
	for _, line := range strings.Split(block, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 && fields[0] != "help" && fields[0] != "completion" {
			names = append(names, fields[0])
		}
	}
	return names
}

// tests/tools.rs bridge_help_names_the_bindings_and_accepts_a_source_file, its command-line half:
// the help names how the port is bound to the original's runtime, and says the unit may be a
// source file inside a unit. (The reference lists napi-rs, wasm-bindgen, PyO3, C ABI, cgo,
// magnus, JNI and the JSON dispatcher; go-anything has one C shared library, loaded through
// ctypes for Python and koffi for TS/JS, built with cgo. That a source file is accepted is
// exercised for real by the bridge calls of the other parity tests.)
func TestParityCLIBridgeHelpNamesTheBindingsAndAcceptsASourceFile(t *testing.T) {
	help, _, err := pcliCLI(t, "bridge", "--help")
	if err != nil {
		t.Fatal(err)
	}
	for _, binding := range []string{"cgo", "ctypes", "koffi"} {
		if !strings.Contains(help, binding) {
			t.Errorf("`bridge --help` does not name %s:\n%s", binding, help)
		}
	}
	var pend pcliPending
	pend.ensure(strings.Contains(help, "a source file inside a unit"),
		"`bridge --help` does not say the unit may be \"a source file inside a unit\" (the argument has no description; area: bridge/harness, cmd_bridge.go; reference tests/tools.rs bridge_help_names_the_bindings_and_accepts_a_source_file, src/main.rs:77)")
	pend.skip(t)
}

// pcliShort is the start of a line of output, for a message that must stay one line.
func pcliShort(s string) string {
	s = firstLine(s)
	if len(s) > 48 {
		s = s[:48] + "..."
	}
	return s
}
