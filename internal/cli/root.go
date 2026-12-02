// Package cli is the command line. Each area adds its commands in a file of its own
// (`cmd_<area>.go`) that calls Register from init, so two areas never edit the same file.
package cli

import (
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

// Execute runs the command line and returns the process exit code.
func Execute() int {
	if err := NewRoot().Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", core.Name, err)
		return 1
	}
	return 0
}
