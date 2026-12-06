// Package config loads and validates the bridge configuration from the
// environment. All secrets are read from environment variables or files and
// are never logged.
package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Default values for optional settings.
const (
	DefaultListenAddr         = ":8000"
	DefaultDocmostTimeout     = 30 * time.Second
	DefaultMaxBodySize        = 2 << 20  // 2 MiB
	DefaultMaxResponseSize    = 16 << 20 // 16 MiB
	DefaultMaxAttachmentBytes = 16 << 20 // 16 MiB
	DefaultMaxUploadBytes     = 16 << 20 // 16 MiB
	DefaultRateLimit          = 120
	DefaultRateBurst          = 20
	DefaultMaxConcurrent      = 16
	DefaultShutdownTimeout    = 15 * time.Second
)

var knownScopes = map[string]struct{}{
	"read":          {},
	"pages:write":   {},
	"pages:move":    {},
	"pages:delete":  {},
	"spaces:write":  {},
	"members:write": {},
	"spaces:delete": {},
}

// Token is a parsed bridge credential. SHA256 is the lowercase hex digest of
// the bearer token.
type Token struct {
	ID            string   `json:"id"`
	SHA256        string   `json:"token_sha256"`
	Scopes        []string `json:"scopes"`
	AllowedSpaces []string `json:"allowed_spaces,omitempty"`
	AllSpaces     bool     `json:"all_spaces,omitempty"`
}

// Config is the fully validated bridge configuration.
type Config struct {
	DocmostURL         string
	DocmostPublicURL   string
	DocmostEmail       string
	DocmostPassword    string
	DocmostCAFile      string
	DocmostTimeout     time.Duration
	ListenAddr         string
	PublicURL          string
	AllowedHosts       []string
	AllowedOrigins     []string
	AllowedSpaces      []string
	ReadOnly           bool
	EnableREST         bool
	EnableMCP          bool
	EnableSpaceCreate  bool
	EnableDestructive  bool
	MaxBodySize        int64
	MaxResponseSize    int64
	MaxAttachmentBytes int64
	MaxUploadBytes     int64
	RateLimit          int
	RateBurst          int
	MaxConcurrent      int
	LogLevel           string
	LogFormat          string
	ShutdownTimeout    time.Duration

	// Tokens are the credentials accepted by the bridge.
	Tokens []Token
}

// Load reads the configuration from the process environment.
func Load() (*Config, error) {
	return LoadFrom(os.Getenv)
}

// LoadFrom reads the configuration using getenv, which makes testing possible
// without touching the process environment.
func LoadFrom(getenv func(string) string) (*Config, error) {
	get := func(key, def string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return def
	}

	cfg := &Config{
		DocmostURL:       get("DOCMOST_URL", ""),
		DocmostPublicURL: get("DOCMOST_PUBLIC_URL", ""),
		DocmostEmail:     get("DOCMOST_EMAIL", ""),
		DocmostCAFile:    get("DOCMOST_CA_FILE", ""),
		ListenAddr:       get("BRIDGE_LISTEN_ADDR", DefaultListenAddr),
		PublicURL:        get("BRIDGE_PUBLIC_URL", ""),
		LogLevel:         strings.ToLower(get("BRIDGE_LOG_LEVEL", "info")),
		LogFormat:        strings.ToLower(get("BRIDGE_LOG_FORMAT", "json")),
	}

	var err error
	if cfg.DocmostTimeout, err = duration(get("DOCMOST_TIMEOUT", DefaultDocmostTimeout.String())); err != nil {
		return nil, fmt.Errorf("DOCMOST_TIMEOUT: %w", err)
	}
	if cfg.ShutdownTimeout, err = duration(get("BRIDGE_SHUTDOWN_TIMEOUT", DefaultShutdownTimeout.String())); err != nil {
		return nil, fmt.Errorf("BRIDGE_SHUTDOWN_TIMEOUT: %w", err)
	}
	if cfg.MaxBodySize, err = int64Value(get("BRIDGE_MAX_BODY_SIZE", strconv.FormatInt(DefaultMaxBodySize, 10))); err != nil {
		return nil, fmt.Errorf("BRIDGE_MAX_BODY_SIZE: %w", err)
	}
	if cfg.MaxResponseSize, err = int64Value(get("BRIDGE_MAX_RESPONSE_SIZE", strconv.FormatInt(DefaultMaxResponseSize, 10))); err != nil {
		return nil, fmt.Errorf("BRIDGE_MAX_RESPONSE_SIZE: %w", err)
	}
	if cfg.MaxAttachmentBytes, err = int64Value(get("BRIDGE_MAX_ATTACHMENT_BYTES", strconv.FormatInt(DefaultMaxAttachmentBytes, 10))); err != nil {
		return nil, fmt.Errorf("BRIDGE_MAX_ATTACHMENT_BYTES: %w", err)
	}
	if cfg.MaxUploadBytes, err = int64Value(get("BRIDGE_MAX_UPLOAD_BYTES", strconv.FormatInt(DefaultMaxUploadBytes, 10))); err != nil {
		return nil, fmt.Errorf("BRIDGE_MAX_UPLOAD_BYTES: %w", err)
	}
	if cfg.RateLimit, err = intValue(get("BRIDGE_RATE_LIMIT", strconv.Itoa(DefaultRateLimit))); err != nil {
		return nil, fmt.Errorf("BRIDGE_RATE_LIMIT: %w", err)
	}
	if cfg.RateBurst, err = intValue(get("BRIDGE_RATE_BURST", strconv.Itoa(DefaultRateBurst))); err != nil {
		return nil, fmt.Errorf("BRIDGE_RATE_BURST: %w", err)
	}
	if cfg.MaxConcurrent, err = intValue(get("BRIDGE_MAX_CONCURRENT", strconv.Itoa(DefaultMaxConcurrent))); err != nil {
		return nil, fmt.Errorf("BRIDGE_MAX_CONCURRENT: %w", err)
	}
	if cfg.ReadOnly, err = boolValue(get("BRIDGE_READ_ONLY", "false")); err != nil {
		return nil, fmt.Errorf("BRIDGE_READ_ONLY: %w", err)
	}
	if cfg.EnableREST, err = boolValue(get("BRIDGE_ENABLE_REST", "true")); err != nil {
		return nil, fmt.Errorf("BRIDGE_ENABLE_REST: %w", err)
	}
	if cfg.EnableMCP, err = boolValue(get("BRIDGE_ENABLE_MCP", "true")); err != nil {
		return nil, fmt.Errorf("BRIDGE_ENABLE_MCP: %w", err)
	}
	if cfg.EnableSpaceCreate, err = boolValue(get("BRIDGE_ENABLE_SPACE_CREATION", "false")); err != nil {
		return nil, fmt.Errorf("BRIDGE_ENABLE_SPACE_CREATION: %w", err)
	}
	if cfg.EnableDestructive, err = boolValue(get("BRIDGE_ENABLE_DESTRUCTIVE", "false")); err != nil {
		return nil, fmt.Errorf("BRIDGE_ENABLE_DESTRUCTIVE: %w", err)
	}

	cfg.AllowedSpaces = splitList(get("BRIDGE_ALLOWED_SPACES", ""))
	cfg.AllowedHosts = splitList(get("BRIDGE_ALLOWED_HOSTS", ""))
	cfg.AllowedOrigins = splitList(get("BRIDGE_ALLOWED_ORIGINS", ""))

	// Exactly one authentication source.
	sources := 0
	if get("BRIDGE_TOKEN", "") != "" {
		sources++
	}
	if get("BRIDGE_TOKEN_FILE", "") != "" {
		sources++
	}
	if get("BRIDGE_AUTH_FILE", "") != "" {
		sources++
	}
	switch sources {
	case 0:
		return nil, errors.New("one of BRIDGE_TOKEN, BRIDGE_TOKEN_FILE or BRIDGE_AUTH_FILE is required")
	case 1:
	default:
		return nil, errors.New("BRIDGE_TOKEN, BRIDGE_TOKEN_FILE and BRIDGE_AUTH_FILE are mutually exclusive")
	}

	if cfg.DocmostPassword, err = secret(getenv, "DOCMOST_PASSWORD", "DOCMOST_PASSWORD_FILE"); err != nil {
		return nil, err
	}

	if authFile := get("BRIDGE_AUTH_FILE", ""); authFile != "" {
		tokens, err := loadAuthFile(authFile)
		if err != nil {
			return nil, err
		}
		cfg.Tokens = tokens
	} else {
		raw, err := secret(getenv, "BRIDGE_TOKEN", "BRIDGE_TOKEN_FILE")
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256([]byte(raw))
		scopes := []string{"read"}
		if !cfg.ReadOnly {
			scopes = append(scopes, "pages:write")
		}
		cfg.Tokens = []Token{{
			ID:            "default",
			SHA256:        hex.EncodeToString(sum[:]),
			Scopes:        scopes,
			AllowedSpaces: cfg.AllowedSpaces,
			AllSpaces:     len(cfg.AllowedSpaces) == 0,
		}}
	}

	cfg.deriveHostsAndOrigins()
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func (c *Config) deriveHostsAndOrigins() {
	if len(c.AllowedHosts) == 0 {
		c.AllowedHosts = []string{"localhost", "127.0.0.1", "::1"}
		if c.PublicURL != "" {
			if u, err := url.Parse(c.PublicURL); err == nil && u.Hostname() != "" {
				c.AllowedHosts = append(c.AllowedHosts, u.Hostname())
			}
		}
	}
	if len(c.AllowedOrigins) == 0 && c.PublicURL != "" {
		if u, err := url.Parse(c.PublicURL); err == nil && u.Scheme != "" && u.Host != "" {
			c.AllowedOrigins = []string{u.Scheme + "://" + u.Host}
		}
	}
}

func (c *Config) validate() error {
	if c.DocmostURL == "" {
		return errors.New("DOCMOST_URL is required")
	}
	if err := validateHTTPURL(c.DocmostURL, "DOCMOST_URL"); err != nil {
		return err
	}
	if c.DocmostPublicURL != "" {
		if err := validateHTTPURL(c.DocmostPublicURL, "DOCMOST_PUBLIC_URL"); err != nil {
			return err
		}
	}
	if c.DocmostEmail == "" {
		return errors.New("DOCMOST_EMAIL is required")
	}
	if c.DocmostPassword == "" {
		return errors.New("DOCMOST_PASSWORD or DOCMOST_PASSWORD_FILE is required")
	}
	if c.PublicURL != "" {
		if err := validateHTTPURL(c.PublicURL, "BRIDGE_PUBLIC_URL"); err != nil {
			return err
		}
	}
	if !c.EnableREST && !c.EnableMCP {
		return errors.New("at least one of BRIDGE_ENABLE_REST or BRIDGE_ENABLE_MCP must be true")
	}
	if c.MaxBodySize <= 0 || c.MaxResponseSize <= 0 || c.MaxAttachmentBytes <= 0 || c.MaxUploadBytes <= 0 {
		return errors.New("body, response, attachment and upload size limits must be positive")
	}
	if c.RateLimit <= 0 || c.RateBurst <= 0 || c.MaxConcurrent <= 0 {
		return errors.New("rate and concurrency limits must be positive")
	}
	if c.DocmostTimeout <= 0 || c.ShutdownTimeout <= 0 {
		return errors.New("timeouts must be positive")
	}
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("BRIDGE_LOG_LEVEL %q is not one of debug, info, warn, error", c.LogLevel)
	}
	switch c.LogFormat {
	case "json", "text":
	default:
		return fmt.Errorf("BRIDGE_LOG_FORMAT %q is not one of json, text", c.LogFormat)
	}
	if len(c.Tokens) == 0 {
		return errors.New("no bridge tokens configured")
	}
	ids := make(map[string]struct{}, len(c.Tokens))
	for i, tok := range c.Tokens {
		if tok.ID == "" {
			return fmt.Errorf("token %d: id is required", i)
		}
		if _, dup := ids[tok.ID]; dup {
			return fmt.Errorf("duplicate token id %q", tok.ID)
		}
		ids[tok.ID] = struct{}{}
		if _, err := hex.DecodeString(tok.SHA256); err != nil || len(tok.SHA256) != sha256.Size*2 {
			return fmt.Errorf("token %q: token_sha256 must be 64 hex characters", tok.ID)
		}
		if len(tok.Scopes) == 0 {
			return fmt.Errorf("token %q: at least one scope is required", tok.ID)
		}
		for _, s := range tok.Scopes {
			if _, ok := knownScopes[s]; !ok {
				return fmt.Errorf("token %q: unknown scope %q", tok.ID, s)
			}
		}
		if len(tok.AllowedSpaces) == 0 && !tok.AllSpaces {
			return fmt.Errorf("token %q: allowed_spaces is empty and all_spaces is false", tok.ID)
		}
	}
	return nil
}

func validateHTTPURL(raw, name string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("%s: scheme must be http or https", name)
	}
	if u.Host == "" {
		return fmt.Errorf("%s: host is required", name)
	}
	if u.User != nil {
		return fmt.Errorf("%s: userinfo is not allowed", name)
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("%s: query and fragment are not allowed", name)
	}
	return nil
}

func loadAuthFile(path string) ([]Token, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("BRIDGE_AUTH_FILE: %w", err)
	}
	var doc struct {
		Tokens []Token `json:"tokens"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("BRIDGE_AUTH_FILE: %w", err)
	}
	if len(doc.Tokens) == 0 {
		return nil, errors.New("BRIDGE_AUTH_FILE: no tokens configured")
	}
	return doc.Tokens, nil
}

func secret(getenv func(string) string, valueKey, fileKey string) (string, error) {
	value := strings.TrimSpace(getenv(valueKey))
	file := strings.TrimSpace(getenv(fileKey))
	if value != "" && file != "" {
		return "", fmt.Errorf("%s and %s are mutually exclusive", valueKey, fileKey)
	}
	if value != "" {
		return value, nil
	}
	if file == "" {
		return "", nil
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return "", fmt.Errorf("%s: %w", fileKey, err)
	}
	return strings.TrimSpace(string(data)), nil
}

func splitList(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func duration(raw string) (time.Duration, error) {
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, err
	}
	if d <= 0 {
		return 0, errors.New("must be positive")
	}
	return d, nil
}

func intValue(raw string) (int, error) {
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, err
	}
	if n <= 0 {
		return 0, errors.New("must be positive")
	}
	return n, nil
}

func int64Value(raw string) (int64, error) {
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, err
	}
	if n <= 0 {
		return 0, errors.New("must be positive")
	}
	return n, nil
}

func boolValue(raw string) (bool, error) {
	return strconv.ParseBool(raw)
}
