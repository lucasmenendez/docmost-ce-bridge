// Package server wires the REST and MCP transports together with the shared
// HTTP middleware.
package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/lucasmenendez/docmost-ce-bridge/internal/server/middleware"
	"github.com/lucasmenendez/docmost-ce-bridge/internal/server/rest"
)

// Options configures the HTTP server.
type Options struct {
	AllowedHosts   []string
	AllowedOrigins []string
	RateLimit      int
	RateBurst      int
	MaxConcurrent  int
	EnableREST     bool
	EnableMCP      bool
	Auth           middleware.Middleware
	ReadyCheck     func(context.Context) error
}

// Server owns the HTTP routing tree.
type Server struct {
	opts   Options
	logger *slog.Logger
	rest   *rest.Handler
	mcp    http.Handler

	readyMu sync.Mutex
	readyAt time.Time
	readyOK bool
	checkMu sync.Mutex
}

// New builds a server. restHandler and mcpHandler may be nil when the
// corresponding transport is disabled.
func New(opts Options, logger *slog.Logger, restHandler *rest.Handler, mcpHandler http.Handler) *Server {
	return &Server{opts: opts, logger: logger, rest: restHandler, mcp: mcpHandler}
}

// Handler returns the fully wrapped HTTP handler.
func (s *Server) Handler() http.Handler {
	base := http.NewServeMux()
	base.HandleFunc("GET /health/live", s.live)
	base.HandleFunc("GET /health/ready", s.ready)
	base.HandleFunc("GET /health", s.ready)

	protected := []middleware.Middleware{
		middleware.HostOrigin(s.opts.AllowedHosts, s.opts.AllowedOrigins),
	}
	if s.opts.Auth != nil {
		protected = append(protected, s.opts.Auth)
	}
	protected = append(protected,
		middleware.RateLimit(s.opts.RateLimit, s.opts.RateBurst),
		middleware.Concurrency(s.opts.MaxConcurrent),
	)

	if s.opts.EnableREST && s.rest != nil {
		api := http.NewServeMux()
		rest.Register(api, s.rest)
		base.Handle("/bridge/", middleware.Chain(api, protected...))
	}
	if s.opts.EnableMCP && s.mcp != nil {
		base.Handle("/mcp", middleware.Chain(s.mcp, protected...))
	}

	base.HandleFunc("/", s.notFound)

	return middleware.Chain(base,
		middleware.RequestID(),
		middleware.Recovery(s.logger),
		middleware.Logging(s.logger),
	)
}

func (s *Server) live(w http.ResponseWriter, _ *http.Request) {
	writeStatus(w, http.StatusOK, "alive")
}

func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	if s.readyCheck(r.Context()) {
		writeStatus(w, http.StatusOK, "ready")
		return
	}
	writeStatus(w, http.StatusServiceUnavailable, "not_ready")
}

func (s *Server) readyCheck(ctx context.Context) bool {
	s.readyMu.Lock()
	if time.Since(s.readyAt) < 5*time.Second {
		ok := s.readyOK
		s.readyMu.Unlock()
		return ok
	}
	s.readyMu.Unlock()

	s.checkMu.Lock()
	defer s.checkMu.Unlock()

	s.readyMu.Lock()
	if time.Since(s.readyAt) < 5*time.Second {
		ok := s.readyOK
		s.readyMu.Unlock()
		return ok
	}
	s.readyMu.Unlock()

	ok := false
	if s.opts.ReadyCheck != nil {
		checkCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		ok = s.opts.ReadyCheck(checkCtx) == nil
		cancel()
	}

	s.readyMu.Lock()
	s.readyOK = ok
	s.readyAt = time.Now()
	s.readyMu.Unlock()
	return ok
}

func (s *Server) notFound(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusNotFound)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok": false,
		"error": map[string]string{
			"code":    "not_found",
			"message": "The requested endpoint was not found.",
		},
		"request_id": middleware.RequestIDFromContext(r.Context()),
	})
}

func writeStatus(w http.ResponseWriter, status int, value string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"status": value})
}
