package shadow_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/boracomet/go-anything/internal/codegen"
)

// a_second_shadow_loaded_during_a_call_keeps_the_shared_stdout (codegen_ruby.rs): loading the
// stdout proxy again while a call is in flight (a second shadow required from inside a call)
// keeps the class and its count of calls in flight, so $stdout is the app's again afterwards.
func TestParityASecondShadowLoadedDuringACallKeepsTheSharedStdout(t *testing.T) {
	if _, err := exec.LookPath("ruby"); err != nil {
		t.Skip("ruby is not installed")
	}
	helper := filepath.Join(t.TempDir(), "helper.rb")
	if err := os.WriteFile(helper, []byte(codegen.RubyStdout), 0o644); err != nil {
		t.Fatal(err)
	}
	script := "require 'stringio'\nload ARGV[0]\nreal = $stdout\n" +
		"GoAnythingStdout.printed(StringIO.new, false) { load ARGV[0] }\n" +
		"exit($stdout.equal?(real) ? 0 : 1)\n"
	if out, err := exec.Command("ruby", "-W0", "-e", script, helper).CombinedOutput(); err != nil {
		t.Fatalf("$stdout was left on the proxy: %v\n%s", err, out)
	}
}
