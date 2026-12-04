//go:build unix

package process

import (
	"fmt"
	"os"
	"os/exec"
	"sync"
	"syscall"
)

// The reaper stops the process groups go-anything started when go-anything itself is killed.
// A program run in a process group of its own (so that a time limit stops its descendants too)
// is out of reach of a signal to go-anything's group: an MCP call that is cancelled kills the
// group of the go-anything it started, and a case's descendants would outlive it. In the
// reference the cancellation runs in the same process and kills the groups the call tracked
// (rust-anything's `mcp::track`); here the call is another process, so the tracking is handed to
// a small awk program in a group of its own, which reads `+pgid` and `-pgid` lines and, when its
// input ends (go-anything exited, however it was stopped), kills the groups still listed.
var reaper struct {
	sync.Mutex
	started bool
	w       *os.File // nil when no reaper could start
}

const reaperProgram = `/^\+/ { live[substr($0, 2)] = 1; next }
/^-/ { delete live[substr($0, 2)]; next }
END { for (g in live) system("kill -9 -" g " 2>/dev/null") }`

// Track hands the process group pgid to the reaper until the returned function is called: if
// go-anything is killed meanwhile, the group is killed too. Without awk it does nothing.
func Track(pgid int) (untrack func()) {
	if pgid <= 0 {
		return func() {}
	}
	reaper.Lock()
	defer reaper.Unlock()
	if !reaper.started {
		reaper.started = true
		reaper.w = startReaper()
	}
	if reaper.w == nil {
		return func() {}
	}
	fmt.Fprintf(reaper.w, "+%d\n", pgid)
	return func() {
		reaper.Lock()
		defer reaper.Unlock()
		if reaper.w != nil {
			fmt.Fprintf(reaper.w, "-%d\n", pgid)
		}
	}
}

func startReaper() *os.File {
	awk, err := exec.LookPath("awk")
	if err != nil {
		return nil
	}
	r, w, err := os.Pipe()
	if err != nil {
		return nil
	}
	cmd := exec.Command(awk, reaperProgram)
	cmd.Stdin = r
	// A group of its own, so the signal that kills go-anything's group leaves it running.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		r.Close()
		w.Close()
		return nil
	}
	r.Close()
	go cmd.Wait()
	return w
}
