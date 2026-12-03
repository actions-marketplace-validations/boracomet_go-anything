package python

// The tests of rust-anything's `python/expand.rs` and the expansion tests of `python/tests.rs`.

import (
	"reflect"
	"testing"

	"github.com/boracomet/go-anything/internal/obligations"
)

func names(command string) []string { return shellNames(command).names }

func TestShellVariablesAreNamedAndSpecialParametersAreNot(t *testing.T) {
	for command, want := range map[string][]string{
		"pg_dump $DATABASE_URL":           {"DATABASE_URL"},
		"echo ${GREETING}":                {"GREETING"},
		"echo ${PORT:-80} ${#NAME}":       {"PORT", "NAME"},
		"echo $1 $? $$ $! $# $@ $* $0 $-": nil,
		"echo '$QUOTED' \"$DOUBLE\"":      {"DOUBLE"},
		"echo \\$ESCAPED":                 nil,
		"X=1; echo $X $Y":                 {"Y"},
		"for f in *; do echo $f; done":    nil,
		"read -r line; echo $line":        nil,
		"echo $(date) $(echo $INNER)":     {"INNER"},
		"ls ~/x ~user":                    {"HOME"},
	} {
		if got := names(command); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %q, want %q", command, got, want)
		}
	}
	for _, command := range []string{"echo $((COUNT + 1))", "echo %GREETING%", "echo ${!REF}"} {
		if shellNames(command).opaque == "" {
			t.Errorf("%q: an expansion that cannot be named must be reported", command)
		}
	}
}

func TestExpandvarsReadsDollarFormsAndPercentFormsOnWindowsOnly(t *testing.T) {
	for _, c := range []struct {
		text    string
		windows bool
		want    []string
	}{
		{"$APP_HOME/config.toml", false, []string{"APP_HOME"}},
		{"${A}/$B/$1/${C:-x}", false, []string{"A", "B"}},
		{"%USERPROFILE%\\x", false, nil},
		{"%USERPROFILE%\\x", true, []string{"USERPROFILE"}},
	} {
		if got := expandvarsNames(c.text, c.windows); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q (windows %v): got %q, want %q", c.text, c.windows, got, c.want)
		}
	}
}

func TestVariablesExpandedByAShellOrExpandvarsAreRead(t *testing.T) {
	source := `import os, subprocess
a = os.path.expandvars('$HOME/${CACHE_DIR}/x')
os.system('echo $GREETING')
os.popen('ls $LS_DIR')
subprocess.run('make $TARGET', shell=True)
subprocess.run(['echo', '$NOT_EXPANDED'])
subprocess.run('echo $1 $? $$ $(date) && X=1 && echo $X', shell=True)
`
	eq(t, "found", found(source, obligations.Env), []string{"CACHE_DIR", "GREETING", "HOME", "LS_DIR", "TARGET"})
	eq(t, "unresolved", unresolved(source, obligations.Env), none())
	computed := "import os\nos.system(cmd)\nos.path.expandvars(p)\n"
	if n := len(unresolved(computed, obligations.Env)); n != 2 {
		t.Errorf("computed: %d sites", n)
	}
	eq(t, "computed found", found(computed, obligations.Env), none())
}

func TestAShellListGoesThroughTheShellAfterDashC(t *testing.T) {
	source := "import subprocess\nsubprocess.run(['sh', '-c', 'echo $FROM_LIST'])\nsubprocess.run(['bash', '--norc', 'echo $NOT_C'])\nsubprocess.run(['git', 'status', '$NOT_EXPANDED'])\n"
	eq(t, "found", found(source, obligations.Env), []string{"FROM_LIST"})
}

func TestAShellGivenItsOwnEnvironmentReadsOnlyWhatItInherits(t *testing.T) {
	// `env=` replaces the environment: a literal key is not read from the application's.
	own := "import subprocess\nsubprocess.run('echo $A $B', shell=True, env={'A': '1'})\n"
	eq(t, "own", found(own, obligations.Env), none())
	inherited := "import os, subprocess\nsubprocess.run('echo $A $B', shell=True, env={**os.environ, 'A': '1'})\n"
	eq(t, "inherited", found(inherited, obligations.Env), []string{"B"})
	computed := "import subprocess\nsubprocess.run('echo $A', shell=True, env=make_env())\n"
	if n := len(unresolved(computed, obligations.Env)); n != 1 {
		t.Errorf("computed env: %d sites", n)
	}
}

func TestAComputedShellFlagMayGoThroughAShell(t *testing.T) {
	source := "import subprocess\nsubprocess.run('echo $A', shell=flag)\nsubprocess.run('echo plain', shell=flag)\n"
	eq(t, "unresolved", unresolved(source, obligations.Env), []string{
		"a command may be run by a shell (shell= is not a literal); the environment variables it expands are not enumerated",
	})
}

func TestStandardLibraryFunctionsThatReadTheEnvironmentForTheApplication(t *testing.T) {
	source := `import getpass, tempfile, webbrowser, shutil, time, locale
a = getpass.getuser()
b = tempfile.gettempdir()
c = tempfile.mkdtemp()
d = tempfile.mkdtemp(dir="/x")
webbrowser.open("http://x")
size = shutil.get_terminal_size()
time.tzset()
`
	eq(t, "found", found(source, obligations.Env), []string{
		"BROWSER", "COLUMNS", "LINES", "LNAME", "LOGNAME", "TEMP", "TEMP", "TMP", "TMP", "TMPDIR", "TMPDIR", "TZ", "USER", "USERNAME",
	})
	if d, _ := detail(source, obligations.Env, "BROWSER"); d != "read by webbrowser.open" {
		t.Errorf("BROWSER detail %q", d)
	}
}

func TestExpanduserReadsHomeOnlyForATilde(t *testing.T) {
	source := `import os
a = os.path.expanduser("~/x")
b = os.path.expanduser("/abs/x")
c = os.path.expanduser(p)
`
	eq(t, "found", found(source, obligations.Env), []string{"HOME", "USERPROFILE"})
	if n := len(unresolved(source, obligations.Env)); n != 1 {
		t.Errorf("%d sites", n)
	}
	if d, _ := detail(source, obligations.Env, "USERPROFILE"); d != "read by os.path.expanduser on Windows" {
		t.Errorf("USERPROFILE detail %q", d)
	}
	path := "from pathlib import Path\nhome = Path.home()\nx = Path('~/y').expanduser()\n"
	eq(t, "Path", found(path, obligations.Env), []string{"HOME", "HOME", "USERPROFILE", "USERPROFILE"})
}

func TestSetlocaleWithAnEmptyLocaleReadsTheEnvironment(t *testing.T) {
	source := "import locale\nlocale.setlocale(locale.LC_ALL, '')\nlocale.setlocale(locale.LC_ALL, 'C')\n"
	if n := len(unresolved(source, obligations.Env)); n != 1 {
		t.Errorf("%d sites", n)
	}
}

func TestWhichAndGetExecPathReadPath(t *testing.T) {
	source := `import os, shutil, subprocess
a = shutil.which('git')
b = os.get_exec_path()
subprocess.run(['git', 'status'])
`
	eq(t, "found", found(source, obligations.Env), []string{"PATH", "PATH", "PATHEXT"})
	if d, _ := detail(source, obligations.Env, "PATHEXT"); d != "read by shutil.which on Windows" {
		t.Errorf("PATHEXT detail %q", d)
	}
	// Controls: a given path, a program named by its path, a process started.
	silent := `import os, shutil, subprocess
a = shutil.which('git', path='/opt/bin')
b = shutil.which('/usr/bin/git')
c = os.get_exec_path({'PATH': '/x'})
subprocess.run(['git', 'status'])
os.execvp('git', ['git'])
`
	eq(t, "silent found", found(silent, obligations.Env), none())
	eq(t, "silent unresolved", unresolved(silent, obligations.Env), none())
}
