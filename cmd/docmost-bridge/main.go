package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/lucasmenendez/docmost-ce-bridge/internal/bridge"
	"github.com/lucasmenendez/docmost-ce-bridge/internal/config"
	"github.com/lucasmenendez/docmost-ce-bridge/internal/docmost"
	"github.com/lucasmenendez/docmost-ce-bridge/internal/server"
	mcpserver "github.com/lucasmenendez/docmost-ce-bridge/internal/server/mcp"
	"github.com/lucasmenendez/docmost-ce-bridge/internal/server/middleware"
	"github.com/lucasmenendez/docmost-ce-bridge/internal/server/rest"
	"github.com/lucasmenendez/docmost-ce-bridge/internal/version"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	command := "serve"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		command = args[0]
		args = args[1:]
	}
	switch command {
	case "serve":
		return serve(args)
	case "healthcheck":
		return healthcheck(args)
	case "version":
		return printVersion(args)
	case "generate-token":
		return generateToken(args)
	case "check-config":
		return checkConfig(args)
	default:
		return fmt.Errorf("unknown command %q", command)
	}
}

func serve(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	logger := newLogger(cfg)

	credentials, err := buildCredentials(cfg)
	if err != nil {
		return err
	}

	client, err := docmost.New(docmost.Config{
		BaseURL:         cfg.DocmostURL,
		Email:           cfg.DocmostEmail,
		Password:        cfg.DocmostPassword,
		RequestTimeout:  cfg.DocmostTimeout,
		MaxResponseSize: cfg.MaxResponseSize,
		CAFile:          cfg.DocmostCAFile,
	})
	if err != nil {
		return err
	}

	svc := bridge.New(client, bridge.Options{
		ReadOnly:           cfg.ReadOnly,
		EnableSpaceCreate:  cfg.EnableSpaceCreate,
		EnableDestructive:  cfg.EnableDestructive,
		MaxAttachmentBytes: cfg.MaxAttachmentBytes,
		MaxUploadBytes:     cfg.MaxUploadBytes,
	}, logger)

	info := version.Get()
	features := rest.Features{
		REST:                 cfg.EnableREST,
		MCP:                  cfg.EnableMCP,
		ReadOnly:             cfg.ReadOnly,
		SpaceCreation:        cfg.EnableSpaceCreate,
		DestructiveOperation: cfg.EnableDestructive,
	}

	var restHandler *rest.Handler
	if cfg.EnableREST {
		restHandler = rest.NewHandler(svc, rest.Options{
			MaxBodySize:    cfg.MaxBodySize,
			MaxUploadBytes: cfg.MaxUploadBytes,
			Version:        info,
			Features:       features,
		})
	}

	var mcpHandler http.Handler
	if cfg.EnableMCP {
		mcpHandler = mcpserver.NewHTTPHandler(svc, info, mcpserver.Options{
			MaxBodySize:    cfg.MaxBodySize,
			MaxUploadBytes: cfg.MaxUploadBytes,
		})
	}

	authenticator := middleware.NewAuthenticator(credentials)
	httpServer := server.New(server.Options{
		AllowedHosts:   cfg.AllowedHosts,
		AllowedOrigins: cfg.AllowedOrigins,
		RateLimit:      cfg.RateLimit,
		RateBurst:      cfg.RateBurst,
		MaxConcurrent:  cfg.MaxConcurrent,
		EnableREST:     cfg.EnableREST,
		EnableMCP:      cfg.EnableMCP,
		Auth:           authenticator.Middleware,
		ReadyCheck:     client.Health,
	}, logger, restHandler, mcpHandler)

	srv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           httpServer.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    32 << 10,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		logger.Info("listening",
			"addr", cfg.ListenAddr,
			"rest", cfg.EnableREST,
			"mcp", cfg.EnableMCP,
			"read_only", cfg.ReadOnly,
			"version", info.Version,
		)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		logger.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			return err
		}
	}

	return nil
}

func healthcheck(args []string) error {
	fs := flag.NewFlagSet("healthcheck", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	addr := strings.TrimSpace(os.Getenv("BRIDGE_LISTEN_ADDR"))
	if addr == "" {
		addr = config.DefaultListenAddr
	}
	url, err := localURL(addr)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("healthcheck failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthcheck failed: status %d", resp.StatusCode)
	}
	return nil
}

func localURL(addr string) (string, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", fmt.Errorf("BRIDGE_LISTEN_ADDR: %w", err)
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/health/live", nil
}

func printVersion(args []string) error {
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	info := version.Get()
	fmt.Printf("%s %s (%s)\n", info.Name, info.Version, info.Commit)
	return nil
}

func generateToken(args []string) error {
	fs := flag.NewFlagSet("generate-token", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return err
	}
	fmt.Println(hex.EncodeToString(buf))
	return nil
}

func checkConfig(args []string) error {
	fs := flag.NewFlagSet("check-config", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	fmt.Printf("configuration ok: listen=%s rest=%t mcp=%t tokens=%d read_only=%t\n",
		cfg.ListenAddr, cfg.EnableREST, cfg.EnableMCP, len(cfg.Tokens), cfg.ReadOnly)
	return nil
}

func buildCredentials(cfg *config.Config) ([]bridge.Credential, error) {
	credentials := make([]bridge.Credential, 0, len(cfg.Tokens))
	for _, token := range cfg.Tokens {
		raw, err := hex.DecodeString(token.SHA256)
		if err != nil {
			return nil, fmt.Errorf("token %q: invalid SHA-256: %w", token.ID, err)
		}
		var sum [32]byte
		copy(sum[:], raw)
		scopes := make([]bridge.Scope, 0, len(token.Scopes))
		for _, scope := range token.Scopes {
			scopes = append(scopes, bridge.Scope(scope))
		}
		credentials = append(credentials, bridge.Credential{
			ID:            token.ID,
			TokenSHA256:   sum,
			Scopes:        scopes,
			AllowedSpaces: token.AllowedSpaces,
			AllSpaces:     token.AllSpaces,
		})
	}
	return credentials, nil
}

func newLogger(cfg *config.Config) *slog.Logger {
	level := slog.LevelInfo
	switch cfg.LogLevel {
	case "debug":
		level = slog.LevelDebug
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}
	opts := &slog.HandlerOptions{Level: level}
	var handler slog.Handler
	if cfg.LogFormat == "text" {
		handler = slog.NewTextHandler(os.Stdout, opts)
	} else {
		handler = slog.NewJSONHandler(os.Stdout, opts)
	}
	return slog.New(handler)
}
