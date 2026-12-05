package app_test

import (
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/boracomet/go-anything/internal/doctor"
)

// rust-anything's tests/app.rs `<lang>_cli_records_and_replays` for the languages whose `tcli`
// is compiled or run by a runtime other than python3 and node (those two are
// TestPythonCLIRecordsAndReplays and TestTSCLIRecordsAndReplays): the same seven examples, the
// traps, the replay of the original and of a build whose division-by-zero message changed. The
// front door and wire half of the reference's `record_then_replay` is
// TestParityAppE2EFrontDoorThenWire in internal/cli, which may import the front door.

// paeBuild runs a build step of a fixture in its folder.
func paeBuild(t *testing.T, dir, program string, args ...string) {
	t.Helper()
	cmd := exec.Command(program, args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s %v: %v\n%s", program, args, err, out)
	}
}

func TestParityAppE2ECCLIRecordsAndReplays(t *testing.T) {
	need(t, "cc")
	repo := fixture(t, "c")
	paeBuild(t, repo, "cc", "-O1", "-o", "tcli", "tcli.c")
	addBug(t, repo, "tcli.c", "tcli-bug.c")
	paeBuild(t, repo, "cc", "-O1", "-o", "tcli-bug", "tcli-bug.c")
	recordThenReplay(t, repo, []string{"./tcli"}, "./tcli-bug")
}

func TestParityAppE2EGoCLIRecordsAndReplays(t *testing.T) {
	need(t, "go")
	repo := fixture(t, "go")
	paeBuild(t, repo, "go", "build", "-o", "tcli", ".")
	addBug(t, repo, "main.go", "main.go")
	paeBuild(t, repo, "go", "build", "-o", "tcli-bug", ".")
	recordThenReplay(t, repo, []string{"./tcli"}, "./tcli-bug")
}

func TestParityAppE2ERubyCLIRecordsAndReplays(t *testing.T) {
	need(t, "ruby")
	repo := fixture(t, "ruby")
	addBug(t, repo, "tcli.rb", "tcli_bug.rb")
	recordThenReplay(t, repo, []string{"ruby", "tcli.rb"}, "ruby tcli_bug.rb")
}

func TestParityAppE2EPHPCLIRecordsAndReplays(t *testing.T) {
	need(t, "php")
	repo := fixture(t, "php")
	addBug(t, repo, "tcli.php", "tcli_bug.php")
	recordThenReplay(t, repo, []string{"php", "tcli.php"}, "php tcli_bug.php")
}

func TestParityAppE2EJavaCLIRecordsAndReplays(t *testing.T) {
	need(t, "javac", "java")
	paeJavaWorks(t)
	repo := fixture(t, "java")
	paeBuild(t, repo, "javac", "-d", "classes", "Tcli.java")
	addBug(t, repo, "Tcli.java", "Tcli.java")
	paeBuild(t, repo, "javac", "-d", "classes-bug", "Tcli.java")
	recordThenReplay(t, repo, []string{"java", "-XX:-UsePerfData", "-cp", "./classes", "Tcli"}, "java -XX:-UsePerfData -cp ./classes-bug Tcli")
}

func TestParityAppE2ECSharpCLIRecordsAndReplays(t *testing.T) {
	need(t, "dotnet")
	repo := fixture(t, "csharp")
	paeDotnetBuild(t, repo, "out")
	addBug(t, repo, "Program.cs", "Program.cs")
	paeDotnetBuild(t, repo, "out-bug")
	recordThenReplay(t, repo, []string{"dotnet", filepath.Join("out", "tcli.dll")}, "dotnet out-bug/tcli.dll")
}

func paeDotnetBuild(t *testing.T, repo, out string) {
	t.Helper()
	paeBuild(t, repo, "dotnet", "build", "-c", "Release", "--nologo", "-v", "q", "-o", out)
}

// paeJavaWorks skips where `java` is macOS's stub that only asks for a JDK to be installed.
func paeJavaWorks(t *testing.T) {
	t.Helper()
	if why := doctor.JDKTooOld("javac", "java"); why != "" {
		t.Skip(why)
	}
}
