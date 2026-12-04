// Package cli is the command line. Each area adds its commands in a file of its own
// (`cmd_<area>.go`) that calls Register from init, so two areas never edit the same file.
package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/core"
)

// Version is set at release with -ldflags "-X .../internal/cli.Version=1.2.3".
var Version = "0.0.0-dev"

var registrations []func(root *cobra.Command)

// Register adds commands to the root when it is built. Call it from init in `cmd_<area>.go`.
func Register(add func(root *cobra.Command)) {
	registrations = append(registrations, add)
}

// NewRoot builds the root command with every registered command attached.
func NewRoot() *cobra.Command {
	root := &cobra.Command{
		Use:   core.Name,
		Short: "Migrate your app to Go, one piece at a time, checked against the original's recorded behavior",
		Long: core.Name + ` ports an app to Go piece by piece. The original stays the source of truth:
record runs it and saves what every call returns, throws and prints; diff replays every
recorded case against the Go port; nothing ships until they all match and gate passes.`,
		Version:       Version,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	for _, add := range registrations {
		add(root)
	}
	return root
}

// verdict is the error of a command whose answer is "no": recorded cases differ, fresh inputs
// found a mismatch. It is not a failure of the command, and the exit status tells the two apart.
type verdict struct{ message string }

func (v verdict) Error() string { return v.message }

// Verdict makes the error a command returns when it ran and its answer is "no". The process
// then exits with status 1; any other error is the command failing, and exits with status 2,
// as rust-anything does.
func Verdict(format string, args ...any) error {
	return verdict{message: fmt.Sprintf(format, args...)}
}

// Execute runs the command line and returns the process exit code: 0, 1 for a verdict that
// says no, 2 for an error.
func Execute() int {
	err := NewRoot().Execute()
	if err == nil {
		return 0
	}
	var v verdict
	if errors.As(err, &v) {
		fmt.Fprintf(os.Stderr, "%s: %v\n", core.Name, err)
		return 1
	}
	// An error (exit 2) reads as rust-anything's: `error: <message>`.
	fmt.Fprintf(os.Stderr, "error: %v\n", err)
	return 2
}
