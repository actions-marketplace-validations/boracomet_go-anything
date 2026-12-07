package frontdoor

import (
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
)

// IsStub says a glue file still holds the stub `wire` wrote.
func IsStub(glue string) bool { return isStub(glue) }

// Ident is a unit's name as the Go package of its glue.
func Ident(name string) string { return ident(name) }

// GlueFile is a wired unit's glue in the front door at appDir.
func GlueFile(appDir, unit string) string {
	return filepath.Join(appDir, "units", ident(unit), ident(unit)+".go")
}

// Lock takes the lock one wire or lift holds at a time; call the function it returns to release it.
func Lock(repo string) (func(), error) { return lockRepo(repo) }

// GeneratedMain is main.go as `app front-door` wrote it, gofmt'ed: a main.go still equal to it
// is the front door's own, which the lift replaces.
func GeneratedMain(s *State) string {
	text := strings.ReplaceAll(cliMainGo, "MODULE", s.Module)
	if s.IsLaravelGo() {
		text = laravelMainGo
	} else if s.IsSpring() {
		text = strings.ReplaceAll(springMainGo, "MODULE", s.Module)
	} else if s.isHTTP() {
		text = strings.ReplaceAll(httpMainGo, "MODULE", s.Module)
	}
	out, err := format.Source([]byte(text))
	if err != nil {
		return text
	}
	return string(out)
}

// IsGeneratedMain says main.go is still the one `app front-door` wrote, whatever its spacing.
func IsGeneratedMain(code string, s *State) bool {
	squash := func(s string) string { return strings.Join(strings.Fields(s), "") }
	return squash(code) == squash(GeneratedMain(s))
}

const liftedCLIMainGo = `// The app, in Go: lifted by ` + "`" + core.Name + " app lift`" + ` from its front door.
package main

import (
	"fmt"
	"os"

	"MODULE/cli"
	"MODULE/units"
)

func main() {
	command, matches, ok := cli.Parse(os.Args[1:])
	if !ok {
		fmt.Fprintf(os.Stderr, "%s: cannot read the arguments %q\n", cli.Root, os.Args[1:])
		os.Exit(2)
	}
	code, answered := units.Dispatch(command, matches)
	if !answered {
		fmt.Fprintf(os.Stderr, "%s: no handler for ` + "`%s`" + `\n", cli.Root, command)
		os.Exit(2)
	}
	os.Exit(code)
}
`

const liftedHTTPMainGo = `// The server, in Go: lifted by ` + "`" + core.Name + " app lift`" + ` from its front door.
package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"MODULE/units"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	listener, err := net.Listen("tcp", ":"+port)
	if err != nil {
		fmt.Fprintf(os.Stderr, "binding port %s: %v\n", port, err)
		os.Exit(1)
	}
	server := &http.Server{Handler: units.Router()}
	go func() { _ = server.Serve(listener) }()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = server.Shutdown(ctx)
}
`

// liftedUnitsGo is units/units.go once lifted: the wired units answer everything, with no
// switch back to an original that is gone.
func liftedUnitsGo(s *State) string {
	if s.isHTTP() {
		text := httpUnitsGo(s.Module, s)
		text = strings.Replace(text, "it is rewritten on every wire.", "lifted by `"+core.Name+" app lift`: every route is answered in Go.", 1)
		text = strings.Replace(text, "\t\""+s.Module+"/original\"\n", "", 1)
		text = strings.Replace(text, "func Router(orig *original.Original) http.Handler {", "func Router() http.Handler {", 1)
		text = strings.Replace(text, "\t\t\tif sentToOriginal(rt.unit) {\n\t\t\t\tbreak\n\t\t\t}\n", "", 1)
		text = strings.Replace(text, "\t\torig.Proxy(w, r)\n", "\t\tw.WriteHeader(http.StatusNotFound)\n", 1)
		text = strings.Replace(text, "// Router answers the wired routes and sends every other request to the original.", "// Router answers the wired routes, and 404 to every other request.", 1)
		return dropSwitch(text)
	}
	var b strings.Builder
	b.WriteString("// Package units hands commands to the units. Lifted by `" + core.Name + " app lift`: every command is\n// answered in Go.\npackage units\n\nimport (\n\t\"" + s.Module + "/cli\"\n")
	for _, u := range s.Units {
		fmt.Fprintf(&b, "\t%q\n", s.Module+"/units/"+ident(u.Name))
	}
	b.WriteString(")\n\n// Dispatch runs a command; false when no unit answers it.\nfunc Dispatch(command string, matches *cli.Matches) (int, bool) {\n\tswitch command {\n")
	for _, u := range s.Units {
		if len(u.Commands) == 0 {
			continue
		}
		quoted := make([]string, len(u.Commands))
		for i, c := range u.Commands {
			quoted[i] = fmt.Sprintf("%q", c)
		}
		fmt.Fprintf(&b, "\tcase %s:\n\t\treturn %s.Run(command, matches), true\n", strings.Join(quoted, ", "), ident(u.Name))
	}
	b.WriteString("\t}\n\treturn 0, false\n}\n")
	return b.String()
}

// dropSwitch takes the kill switch out of a lifted server's units.go.
func dropSwitch(text string) string {
	start := strings.Index(text, "// sentToOriginal:")
	if start < 0 {
		return text
	}
	end := strings.Index(text[start:], "\n\n")
	if end < 0 {
		return text
	}
	text = text[:start] + text[start+end+2:]
	if !strings.Contains(text, "os.") {
		text = strings.Replace(text, "\t\"os\"\n", "", 1)
	}
	return text
}

// LiftApp makes the front door at appDir (a staged copy) a pure Go app: main.go without the
// fallback when it is still the generated one, no original/ package, units/units.go without the
// kill switches, and the state marked lifted.
func LiftApp(appDir string, s *State) error {
	if s.IsLaravelGo() {
		return laravelLiftApp(appDir, s)
	}
	if s.IsSpring() {
		return springLiftApp(appDir, s)
	}
	main := filepath.Join(appDir, "main.go")
	current, err := os.ReadFile(main)
	if err != nil {
		return err
	}
	if IsGeneratedMain(string(current), s) {
		lifted := liftedCLIMainGo
		if s.isHTTP() {
			lifted = liftedHTTPMainGo
		}
		if err := (genFile{"main.go", strings.ReplaceAll(lifted, "MODULE", s.Module)}).write(appDir); err != nil {
			return err
		}
	}
	if err := os.RemoveAll(filepath.Join(appDir, "original")); err != nil {
		return err
	}
	cli := filepath.Join(appDir, "cli", "cli.go")
	if text, err := os.ReadFile(cli); err == nil {
		updated := strings.Replace(string(text), "Anything Parse does not accept runs the original, so it never\n// has to match every way the original accepts its arguments.", "Lifted by `"+core.Name+" app lift`.", 1)
		if err := os.WriteFile(cli, []byte(updated), 0o644); err != nil {
			return err
		}
	}
	s.Lifted = true
	if err := (genFile{"units/units.go", liftedUnitsGo(s)}).write(appDir); err != nil {
		return err
	}
	return s.saveIn(appDir)
}

// AppDirOf is the front door's folder in a repository.
func AppDirOf(repo string) string { return filepath.Join(repo, filepath.FromSlash(AppDir)) }
