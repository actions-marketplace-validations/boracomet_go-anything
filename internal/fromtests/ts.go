package fromtests

import (
	"fmt"
	"os"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/process"
)

func init() { Capturers.Register(core.LangTS, tsCapturer{}) }

// tsCapturer appends a capture block to each of the unit's files (instrument.go) for the time
// the tests run, and restores them byte for byte after.
type tsCapturer struct{}

func (tsCapturer) Run(r TestRun) (*os.ProcessState, error) {
	restore, err := instrumentJS(r.Root, r.Manifest.Exports, r.Skipped)
	if err != nil {
		return nil, err
	}
	r.Cmd.Env = r.Env
	state, err := process.Status(r.Cmd, process.Tests)
	if rerr := restore.Close(); rerr != nil {
		fmt.Fprintln(os.Stderr, rerr)
	}
	if err != nil {
		return nil, fmt.Errorf("running `%s`: %w", r.Shown, err)
	}
	return state, nil
}
