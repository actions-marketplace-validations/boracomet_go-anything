package apphttp

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/effects"
)

// What `app shadow` (internal/appshadow) uses of the server runner: rust-anything's
// `pub(crate)` items of http.rs that app_shadow.rs calls.

// LoadConfig reads the saved `http` settings of a server recording.
func LoadConfig(raw json.RawMessage) (*Config, error) { return loadConfig(raw) }

// Ready is how long a start waits for the port: the saved `--ready-timeout`, or a minute.
func (c *Config) Ready() time.Duration { return c.ready() }

// IsSkippedHeader is a header whose value is never compared.
func IsSkippedHeader(name string) bool { return contains(skipHeaders, name) }

// NoisyHeaders are the response headers whose value differed between the original's own runs
// in some recorded case (a `[..]` in the recorded value), by lower-case name.
func NoisyHeaders(repo string) map[string]bool {
	out := map[string]bool{}
	specs, _ := loadSpecs(filepath.Join(app.Dir(repo), Dir))
	for _, s := range specs {
		for k, v := range s.headers {
			if strings.Contains(v, "[..]") {
				out[strings.ToLower(k)] = true
			}
		}
	}
	return out
}

// BodyBytes is the request body and whether there is one.
func (r *Req) BodyBytes() ([]byte, bool, error) { return r.bodyBytes() }

// ReqBody is a body as a Req holds it: text when it is UTF-8, base64 otherwise.
func ReqBody(b []byte) (body, bodyBase64 *string) { return fromBodyBytes(b) }

// Launch is how a server is started.
type Launch struct {
	Args []string
	// Files is the --fresh snapshot to start from, "" for the repository itself.
	Files        string
	Ready        time.Duration
	ReadyRequest string
	// Effects are the sinks and database commands, nil for none.
	Effects *effects.Config
}

// Running is a started server; stop it with Stop.
type Running struct{ r *running }

// Start starts command on port, or on a free port when port is nil, and waits until it
// listens (and answers the ready request).
func Start(command []string, l Launch, repo string, port *int) (*Running, error) {
	in := launch{args: l.Args, files: l.Files, ready: l.Ready, readyRequest: l.ReadyRequest, effects: l.Effects}
	var r *running
	var err error
	if port != nil {
		r, err = start(command, in, repo, *port)
	} else {
		r, err = startEphemeral(command, in, repo)
	}
	if err != nil {
		return nil, err
	}
	return &Running{r}, nil
}

// Addr is the loopback address that answered while waiting for the server.
func (s *Running) Addr() string { return s.r.addr }

// Stop ends the server and everything in its process group.
func (s *Running) Stop() { s.r.stop() }

// DrainEffects empties the sinks, for a server whose effects are not compared.
func (s *Running) DrainEffects() { s.r.takeEffects() }
