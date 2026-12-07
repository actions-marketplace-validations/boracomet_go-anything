package doctor

import (
	"fmt"
	"os/exec"

	"github.com/boracomet/go-anything/internal/core"
)

func init() { registerTool(core.LangJava, &javaRuntime) }

// javaRuntime is `javac`, which comes with the `java` that runs the driver: `record` and `diff`
// compile the driver, the original and the wrapper. The wrapper calls the Go library through the
// FFM API (`java.lang.foreign`), final since Java 22, where rust-anything's JNI wrapper needs 17.
// openjdk is keg-only in Homebrew, so neither `java` nor `javac` is linked into its `bin`.
var javaRuntime = runtimeSpec{
	name:    "javac",
	program: fixed("javac"),
	args:    []string{"--version"},
	minimum: Version{22, 0, 0},
	fix: [3]string{
		`brew install openjdk && export PATH="$(brew --prefix openjdk)/bin:$PATH"`,
		"winget install EclipseAdoptium.Temurin.25.JDK",
		"sudo apt install openjdk-25-jdk",
	},
}

// JDKTooOld is why the JDK the programs (javac, java) come from cannot run a Java or Kotlin port,
// whose wrapper loads the Go library through the FFM API: one of them does not run (macOS's
// /usr/bin stubs without a JDK), or its version is older than javac's minimum. "" when they all
// run and are new enough; a program not on PATH is the caller's to report.
func JDKTooOld(programs ...string) string {
	for _, program := range programs {
		if _, err := exec.LookPath(program); err != nil {
			continue
		}
		out, err := exec.Command(program, "--version").CombinedOutput()
		line := bannerLine(string(out))
		if err != nil {
			return fmt.Sprintf("`%s --version` did not run: %s", program, line)
		}
		if v, ok := ParseVersion(line); ok && v.Major < javaRuntime.minimum.Major {
			return fmt.Sprintf("%s is %s; the FFM wrapper needs %d+", program, line, javaRuntime.minimum.Major)
		}
	}
	return ""
}
