package doctor

import "github.com/boracomet/go-anything/internal/core"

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
