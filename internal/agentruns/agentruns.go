// Package agentruns keeps what each port cost in tokens: `go --agent` appends one line per turn it
// hands to a coding agent to `<repo>/go/agent-runs.jsonl`, next to the audit log, and `worth-it`
// reads them back. A line holds counts and names of functions and models, never a prompt, an
// answer, a user name or an absolute path, so it can be committed with the port.
package agentruns

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/boracomet/go-anything/internal/audit"
)

// File is the record, relative to the repository.
const File = "go/agent-runs.jsonl"

// Tokens are what the agent reports it used. Input is without what was read from or written to the
// prompt cache.
type Tokens struct {
	Input      int64 `json:"input"`
	Output     int64 `json:"output"`
	CacheRead  int64 `json:"cache_read"`
	CacheWrite int64 `json:"cache_write"`
}

func (t *Tokens) add(o Tokens) {
	t.Input += o.Input
	t.Output += o.Output
	t.CacheRead += o.CacheRead
	t.CacheWrite += o.CacheWrite
}

// Entry is one line: one turn handed to the agent, or, with Finished, the end of the port the
// lines before it are about.
type Entry struct {
	Time      string `json:"time"`
	Module    string `json:"module"`
	ModuleDir string `json:"module_dir"`
	Function  string `json:"function"`
	Language  string `json:"language"`
	// Agent is `claude`, `codex` or `other`: a command of the user's own is not written down.
	Agent string `json:"agent,omitempty"`
	// Round is the turn of this `go` run, from 1.
	Round int `json:"round,omitempty"`
	// Turns are the agent's own steps in it, where it reports them.
	Turns  int      `json:"turns,omitempty"`
	Models []string `json:"models,omitempty"`
	// Tokens is absent when the agent did not report them in a way go-anything reads.
	Tokens *Tokens `json:"tokens,omitempty"`
	// Finished: every recorded case matched and gate passed.
	Finished bool   `json:"finished,omitempty"`
	Version  string `json:"version"`
}

// Record stamps the entry with the time and the module's names and appends it.
func Record(moduleDir, version string, e Entry) error {
	repo, names, ok := audit.ModuleEntry(moduleDir)
	if !ok {
		return fmt.Errorf("%s is not a port module", moduleDir)
	}
	e.Time, e.Version = audit.UTC(audit.Clock()), version
	e.Module, e.ModuleDir = names.Module, names.ModuleDir
	line, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return audit.AppendLine(filepath.Join(repo, filepath.FromSlash(File)), append(line, '\n'))
}

// Port is a finished port and what it took.
type Port struct {
	Module, Function, Language string
	// Rounds are the turns `go` handed to the agent, from the first to the one that passed.
	Rounds int
	Tokens Tokens
}

// Finished reads the repository's record: the finished ports whose tokens are all known, and how
// many finished ones had a turn without them. A repository without a record has none of either.
func Finished(repo string) (ports []Port, unknown int, err error) {
	data, err := os.ReadFile(filepath.Join(repo, filepath.FromSlash(File)))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	type open struct {
		Port
		unknown bool
	}
	under := map[string]*open{}
	for _, line := range bytes.Split(data, []byte("\n")) {
		var e Entry
		if json.Unmarshal(line, &e) != nil || e.ModuleDir == "" {
			continue // a torn line, or a hand edit
		}
		o := under[e.ModuleDir]
		if o == nil {
			o = &open{Port: Port{Module: e.Module, Function: e.Function, Language: e.Language}}
			under[e.ModuleDir] = o
		}
		if !e.Finished {
			o.Rounds++
			if e.Tokens == nil {
				o.unknown = true
			} else {
				o.Tokens.add(*e.Tokens)
			}
			continue
		}
		delete(under, e.ModuleDir)
		switch {
		case o.unknown:
			unknown++
		case o.Rounds > 0:
			ports = append(ports, o.Port)
		}
	}
	return ports, unknown, nil
}
