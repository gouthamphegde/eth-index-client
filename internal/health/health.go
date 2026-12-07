// Package health serves liveness and readiness HTTP probes, plus any extra
// operational routes (such as /metrics) registered with [Server.Handle].
package health

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"time"
)

// Check is a named readiness probe. A nil return means healthy.
type Check func(context.Context) error

// Server exposes /healthz and /readyz over HTTP.
type Server struct {
	addr      string
	logger    *slog.Logger
	readiness map[string]Check
	extra     map[string]http.Handler
}

// New creates a health HTTP server.
func New(addr string, logger *slog.Logger, readiness map[string]Check) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	if readiness == nil {
		readiness = map[string]Check{}
	}
	return &Server{addr: addr, logger: logger, readiness: readiness, extra: map[string]http.Handler{}}
}

// Handle registers an extra route, using http.ServeMux pattern syntax
// (e.g. "GET /metrics"). Call it before Run or Handler.
func (s *Server) Handle(pattern string, h http.Handler) {
	s.extra[pattern] = h
}

// Handler returns the HTTP handler serving /healthz, /readyz and any routes
// added with Handle.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleLive)
	mux.HandleFunc("GET /readyz", s.handleReady)
	for pattern, h := range s.extra {
		mux.Handle(pattern, h)
	}
	return mux
}

// Run listens until ctx is cancelled, then shuts down gracefully.
func (s *Server) Run(ctx context.Context) error {
	srv := &http.Server{
		Addr:              s.addr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	ln, err := net.Listen("tcp", s.addr)
	if err != nil {
		return err
	}
	s.logger.InfoContext(ctx, "health server listening", "addr", ln.Addr().String())

	errCh := make(chan error, 1)
	go func() {
		err := srv.Serve(ln)
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			s.logger.Error("health server shutdown", "error", err)
		}
		return <-errCh
	case err := <-errCh:
		return err
	}
}

func (s *Server) handleLive(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	failures := map[string]string{}
	for name, check := range s.readiness {
		if err := check(r.Context()); err != nil {
			failures[name] = err.Error()
		}
	}
	if len(failures) > 0 {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"status":   "not ready",
			"failures": failures,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func writeJSON(w http.ResponseWriter, code int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(body)
}
