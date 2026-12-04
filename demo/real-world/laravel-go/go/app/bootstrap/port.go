package bootstrap

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"go.laravel.com/config"
)

// Root is this application's folder: the one above bin/ when the binary was built there (as
// go-anything builds it, so the app finds its own .env wherever it is started from), else the
// module root above the working directory, as Laravel Go finds it.
func Root() string {
	if exe, err := os.Executable(); err == nil {
		if bin := filepath.Dir(exe); filepath.Base(bin) == "bin" {
			if _, err := os.Stat(filepath.Join(filepath.Dir(bin), "go.mod")); err == nil {
				return filepath.Dir(bin)
			}
		}
	}
	return config.Root()
}

// Serve answers requests with handler on SERVER_HOST:SERVER_PORT (PORT, see UsePort) until ctx
// is done, then gives the requests in progress ten seconds. Laravel Go's kernel stamps every
// response with X-Request-Id, which Laravel (PHP) does not send: it is taken off here, so the
// port answers what the original answers.
func Serve(ctx context.Context, handler http.Handler) error {
	UsePort()
	port := os.Getenv("SERVER_PORT")
	if port == "" {
		port = "8000"
	}
	listener, err := net.Listen("tcp", net.JoinHostPort(os.Getenv("SERVER_HOST"), port))
	if err != nil {
		return err
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.ServeHTTP(noRequestID{w}, r)
	})}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	}
	stop, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return server.Shutdown(stop)
}

// noRequestID drops the X-Request-Id header the moment the response starts.
type noRequestID struct{ http.ResponseWriter }

func (w noRequestID) WriteHeader(status int) {
	w.Header().Del("X-Request-Id")
	w.ResponseWriter.WriteHeader(status)
}

func (w noRequestID) Write(b []byte) (int, error) {
	w.Header().Del("X-Request-Id")
	return w.ResponseWriter.Write(b)
}

func (w noRequestID) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// UsePort makes Laravel Go listen on PORT, the variable go-anything and most hosts set, unless
// SERVER_PORT says otherwise.
func UsePort() {
	if os.Getenv("SERVER_PORT") == "" {
		if port := os.Getenv("PORT"); port != "" {
			_ = os.Setenv("SERVER_PORT", port)
		}
	}
}
