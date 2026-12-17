package harness

import (
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/doctor"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/mismatch"
)

func init() { Drivers.Register(core.LangRuby, rubyDriver{}) }

//go:embed driver.rb
var driverRb []byte

// rubyDriver runs driver.rb with `ruby -E UTF-8:UTF-8`, requiring the original's files with the
// gem's lib/ on the load path, and on the port side loading ruby/<name>.rb after them
// (rust-anything's `harness_ruby.rs`).
type rubyDriver struct{}

func (rubyDriver) Script() (string, []byte) { return "driver.rb", driverRb }

func (rubyDriver) Command(r Run) (string, []string) {
	args := []string{"-E", "UTF-8:UTF-8"}
	if root, err := r.Manifest.OriginalRoot(r.ModuleDir); err == nil {
		if st, err := os.Stat(filepath.Join(root, "lib")); err == nil && st.IsDir() {
			args = append(args, "-I"+filepath.Join(root, "lib"))
		}
	}
	args = append(append(args, r.Before...), r.Script, r.Inputs, r.Mode)
	wrapper := filepath.Join(r.ModuleDir, codegen.RubyWrapperFile(r.Manifest))
	switch r.Mode {
	case "port":
		args = append(args, wrapper)
	case "bench":
		args = append(args, wrapper, r.MinMs)
	}
	return "ruby", args
}

func (rubyDriver) Env() []string { return nil }

// ErrorsAgree: the same class (rust-anything's Ruby driver compares `error_type` exactly), and
// with --messages the same message. The bindings refusing an argument of the wrong type
// (`TypeError: argument 'x': ...`) agrees with any error of the original handed the same value.
func (rubyDriver) ErrorsAgree(expected, actual jsonv.Value, o mismatch.Options) bool {
	eText, _ := expected.Get("error")
	aText, _ := actual.Get("error")
	if mismatch.ErrorClass(actual) == "TypeError" && strings.HasPrefix(aText.Str(), "argument '") {
		return true
	}
	if mismatch.ErrorClass(expected) != mismatch.ErrorClass(actual) {
		return false
	}
	return !o.Messages || eText.Str() == aText.Str()
}

// rubyVersionErr is the error of a `ruby` on PATH older than the 3.0 the drivers need (macOS's
// system Ruby is 2.6, where keyword arguments are passed differently and every call came back as
// an ArgumentError), with the fix `doctor` gives. A ruby that cannot run is left to the start
// error. Checked once per process, before the existing recording is touched.
var rubyVersionErr = sync.OnceValue(func() error { return checkRuby("ruby") })

func checkRuby(program string) error {
	out, err := exec.Command(program, "--version").Output()
	if err != nil {
		return nil
	}
	have, ok := doctor.ParseVersion(string(out))
	need, known := doctor.Minimum("ruby")
	if !ok || !known || !have.Less(need) {
		return nil
	}
	fix := doctor.InstallCommand("ruby")
	return fmt.Errorf("go-anything needs Ruby %d.%d+ but the `ruby` on PATH is %s; install a current Ruby:\n%s", need.Major, need.Minor, have, fix)
}
