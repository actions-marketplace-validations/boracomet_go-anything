package app

import (
	"context"
	"errors"
	"sync"
	"time"
)

// Server records and replays an app that is a server (`app record --http`): its cases are
// requests, kept in `go/app-cases/http/` (rust-anything's `http.rs`). It is the one seam
// between this package and the package that implements servers (internal/apphttp), which calls
// RegisterServer from its init. Until then, a server recording fails with ErrServersNotBuilt.
type Server interface {
	// Record runs the original server on its cases, writes them, and saves the configuration
	// with its server settings merged in (the `--fresh` snapshot is the server's to take, in
	// `http/files/`).
	Record(ctx context.Context, req ServerRecord) (*RecordOutcome, error)
	// Replay runs a build against the recorded requests.
	Replay(ctx context.Context, req ServerReplay) (*ReplayOutcome, error)
}

// ServerRecord is what Server.Record is given.
type ServerRecord struct {
	Repo string
	// Config is the configuration `app record` merged; Config.HTTP holds the saved server
	// settings (`{}` for a first server recording), for the server to merge its options into.
	Config *Config
	// Existing is the configuration saved before this recording, nil for none.
	Existing    *Config
	Normalizers *Normalizers
	Options     RecordOptions
}

// ServerReplay is what Server.Replay is given.
type ServerReplay struct {
	Repo        string
	Config      *Config
	Normalizers *Normalizers
	Command     []string
	Port        int // 0: a free port through PORT and `{port}`
	Case        string
	Timeout     time.Duration
}

// ErrServersNotBuilt is what a server recording or replay answers before servers are built.
var ErrServersNotBuilt = errors.New("servers are not built yet: `app record --http` and replaying an `--http` recording come in a later step of milestone M4; record the app as a CLI for now")

var (
	serverMu sync.RWMutex
	server   Server
)

// RegisterServer installs the server implementation. Its package calls it from init.
func RegisterServer(s Server) {
	serverMu.Lock()
	defer serverMu.Unlock()
	server = s
}

func theServer() (Server, error) {
	serverMu.RLock()
	defer serverMu.RUnlock()
	if server == nil {
		return nil, ErrServersNotBuilt
	}
	return server, nil
}
