package cli

import (
	"errors"
	"testing"
)

// Expected outputs are ESLint 10.15.0's (node bin/eslint.js), recorded in a scratch folder.
func TestRunStylishColorBOM(t *testing.T) {
	args := []string{"--no-config-lookup", "--rule", `{"eqeqeq":"error","no-debugger":"warn"}`, "--color", "--stdin", "--stdin-filename", "src/x.js"}
	res, err := Run(args, "\xef\xbb\xbfvar a = b == c;\n", "/w")
	if err != nil {
		t.Fatal(err)
	}
	want := "\x1b[0m\n\x1b[4m/w/src/x.js\x1b[24m\n  \x1b[2m1:11\x1b[22m  \x1b[31merror\x1b[39m  Expected '===' and instead saw '=='  \x1b[2meqeqeq\x1b[22m\n\n" +
		"\x1b[31m\x1b[1m✖ 1 problem (1 error, 0 warnings)\x1b[22m\x1b[39m\n\x1b[0m\n"
	if res.Stdout != want || res.Code != 1 || res.Stderr != "" {
		t.Errorf("got %q (code %d, stderr %q)\nwant %q", res.Stdout, res.Code, res.Stderr, want)
	}
}

func TestRunJSONNoProblems(t *testing.T) {
	args := []string{"--no-config-lookup", "--rule", `{"eqeqeq":"error","no-debugger":"warn"}`, "-f", "json", "--report-unused-disable-directives", "--stdin", "--stdin-filename", "src/x.js"}
	res, err := Run(args, "var a = 1;\nfor (var i = 0; i < 3; i++) {}\n", "/w")
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"filePath":"/w/src/x.js","messages":[],"suppressedMessages":[],"errorCount":0,"fatalErrorCount":0,"warningCount":0,"fixableErrorCount":0,"fixableWarningCount":0,"usedDeprecatedRules":[]}]` + "\n"
	if res.Stdout != want || res.Code != 0 {
		t.Errorf("got %q code %d", res.Stdout, res.Code)
	}
}

func TestRunUnsupported(t *testing.T) {
	for _, args := range [][]string{
		{"--stdin", "--rule", "eqeqeq: error"},                                    // config lookup
		{"--no-config-lookup", "--stdin", "--rule", "semi: error"},                // rule not ported
		{"--no-config-lookup", "--stdin", "-f", "compact"},                        // formatter
		{"--no-config-lookup", "--stdin", "--stdin-filename", "../x.js"},          // outside cwd
		{"--no-config-lookup", "--stdin", "--rule", "eqeqeq: [error, sometimes]"}, // invalid options
		{"--no-config-lookup", "--rule", "eqeqeq: error"},                         // not stdin
	} {
		_, err := Run(args, "a == b;\n", "/w")
		var u *Unsupported
		if !errors.As(err, &u) {
			t.Errorf("%q: want Unsupported, got %v", args, err)
		}
	}
}
