// Package lift is the part of `app lift` (rust-anything's `lift.rs`) that does not need the
// front door: the checklist's checks of a lifted Go app (no process that runs the original, no
// embedded interpreter, no path into the original's repository; the files it reads at run time;
// the targets named in go/DECISIONS.md), and hiding the original while the lifted binary is
// replayed.
//
// What waits for the front door (`app front-door`, `app wire`): the lift itself, which reads
// the front door's state, refuses while a unit's glue is a stub or still calls the original,
// builds and replays the front door, gates each unit, stages a copy of go/, strips the units'
// bindings and the fallback, replays the pure binary with the original hidden, and commits the
// copy through a journal. See Lift.
package lift

import (
	"errors"
	"fmt"
	"io"
)

// Mark is how a checklist line came out.
type Mark string

const (
	Pass Mark = "pass"
	Warn Mark = "warn"
	Fail Mark = "fail"
	Skip Mark = "skip"
)

// Item is one line of the lift checklist.
type Item struct {
	Name   string `json:"name"`
	Mark   Mark   `json:"mark"`
	Detail string `json:"detail"`
}

func item(name string, mark Mark, detail string) Item {
	return Item{Name: name, Mark: mark, Detail: detail}
}

// ErrNeedsFrontDoor is what the lift answers until the front door is built.
var ErrNeedsFrontDoor = errors.New("`app lift` needs the front door (`app front-door` and `app wire`), which is not built yet: the checks of a lifted app are in internal/lift, the lift itself comes with the front door")

// Lift is `app lift`. It needs the front door's state (the app's kind, its commands and wired
// units) and its Go app in go/app, so until they exist it answers ErrNeedsFrontDoor.
func Lift(repo string) error { return ErrNeedsFrontDoor }

// NoOriginal is the checklist's "no original" lines for the Go sources of dirs (the lifted app
// and its units): a process that runs the original, an embedded interpreter, a path into the
// original's repository, the original's entry point by name.
func NoOriginal(repo string, run []string, dirs []string) []Item {
	failures, warnings := newEscapeScan(repo, run).scan(dirs)
	var items []Item
	for _, f := range failures {
		items = append(items, item("no original", Fail, f))
	}
	for _, w := range warnings {
		items = append(items, item("no original", Warn, w))
	}
	if len(items) == 0 {
		items = append(items, item("no original", Pass, "no process is started, no interpreter is embedded and no path leads into the original in go/app or the units"))
	}
	return items
}

// Say writes the checklist one line per item, as `[pass] name: detail`.
func Say(w io.Writer, items []Item) {
	for _, i := range items {
		fmt.Fprintf(w, "[%s] %s: %s\n", i.Mark, i.Name, i.Detail)
	}
}
