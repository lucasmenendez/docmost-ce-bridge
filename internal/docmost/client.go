package docmost

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	loginPath = "/api/auth/login"
	authToken = "authToken"

	dialTimeout           = 5 * time.Second
	tlsHandshakeTimeout   = 5 * time.Second
	responseHeaderTimeout = 25 * time.Second
	idleConnTimeout       = 90 * time.Second

	maxIdleConns        = 32
	maxIdleConnsPerHost = 16
	maxConnsPerHost     = 16
	defaultMaxResponse  = 16 << 20
)

// Config configures the upstream Docmost client.
type Config struct {
	BaseURL         string
	Email           string
	Password        string
	RequestTimeout  time.Duration
	MaxResponseSize int64
	CAFile          string
}

// Client is a stateless-over-the-wire Docmost HTTP client with an ephemeral
// in-memory session.
type Client struct {
	baseURL     string
	http        *http.Client
	email       string
	password    string
	maxResponse int64

	mu      sync.Mutex
	session session
	flight  *flight
}

type session struct {
	token      string
	generation uint64
	expiresAt  time.Time
}

type flight struct {
	done chan struct{}
	err  error
}

// New validates cfg and builds a reusable client.
func New(cfg Config) (*Client, error) {
	base, err := url.Parse(strings.TrimRight(cfg.BaseURL, "/"))
	if err != nil {
		return nil, fmt.Errorf("docmost: invalid base URL: %w", err)
	}
	if base.Scheme != "http" && base.Scheme != "https" {
		return nil, errors.New("docmost: base URL scheme must be http or https")
	}
	if base.Host == "" {
		return nil, errors.New("docmost: base URL host is required")
	}
	if base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		return nil, errors.New("docmost: base URL must not contain userinfo, query, or fragment")
	}
	if cfg.Email == "" || cfg.Password == "" {
		return nil, errors.New("docmost: email and password are required")
	}

	timeout := cfg.RequestTimeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	maxResponse := cfg.MaxResponseSize
	if maxResponse <= 0 {
		maxResponse = defaultMaxResponse
	}

	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: dialTimeout, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          maxIdleConns,
		MaxIdleConnsPerHost:   maxIdleConnsPerHost,
		MaxConnsPerHost:       maxConnsPerHost,
		IdleConnTimeout:       idleConnTimeout,
		TLSHandshakeTimeout:   tlsHandshakeTimeout,
		ResponseHeaderTimeout: responseHeaderTimeout,
	}

	if cfg.CAFile != "" {
		pem, err := os.ReadFile(cfg.CAFile)
		if err != nil {
			return nil, fmt.Errorf("docmost: read CA file: %w", err)
		}
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, errors.New("docmost: CA file does not contain valid certificates")
		}
		transport.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}

	return &Client{
		baseURL:     strings.TrimRight(base.String(), "/"),
		http:        &http.Client{Transport: transport, Timeout: timeout, CheckRedirect: noRedirect},
		email:       cfg.Email,
		password:    cfg.Password,
		maxResponse: maxResponse,
	}, nil
}

func noRedirect(_ *http.Request, _ []*http.Request) error {
	return http.ErrUseLastResponse
}

// do performs a request with coordinated session renewal. Writes are never
// retried after an ambiguous network failure.
func (c *Client) do(ctx context.Context, method, endpoint string, payload, out any, write bool) error {
	var body []byte
	if payload != nil {
		var err error
		if body, err = json.Marshal(payload); err != nil {
			return &Error{Kind: KindProtocol, Message: "Could not encode the Docmost request", Err: err}
		}
	}

	for attempt := 0; attempt < 2; attempt++ {
		sess, err := c.ensureSession(ctx)
		if err != nil {
			return err
		}
		resp, err := c.send(ctx, method, endpoint, body, sess.token, "application/json")
		if err != nil {
			return c.networkError(ctx, err, write)
		}
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
			_ = resp.Body.Close()
			if err := c.renew(ctx, sess.generation); err != nil {
				return err
			}
			continue
		}
		return c.handleResponse(resp, out)
	}
	return newError(KindProtocol, "Docmost rejected the session repeatedly")
}

func (c *Client) send(ctx context.Context, method, endpoint string, body []byte, token, accept string) (*http.Response, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+endpoint, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.AddCookie(&http.Cookie{Name: authToken, Value: token})
	}
	return c.http.Do(req)
}

func (c *Client) handleResponse(resp *http.Response, out any) error {
	defer resp.Body.Close()
	body, err := readLimited(resp.Body, c.maxResponse)
	if err != nil {
		var tooLarge *Error
		if errors.As(err, &tooLarge) {
			return tooLarge
		}
		return &Error{Kind: KindProtocol, Message: "Could not read the Docmost response", Err: err}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return statusError(resp.StatusCode)
	}
	if len(bytes.TrimSpace(body)) == 0 || out == nil {
		return nil
	}
	if err := decodePayload(body, out); err != nil {
		return wrapProtocol(err)
	}
	return nil
}

func readLimited(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, &Error{Kind: KindTooLarge, Message: "Docmost response exceeded the size limit"}
	}
	return data, nil
}

// decodePayload accepts both {"success":true,"data":...} envelopes and direct
// JSON responses. Envelopes are only unwrapped when the success field exists.
func decodePayload(data []byte, out any) error {
	var env struct {
		Success *bool           `json:"success"`
		Data    json.RawMessage `json:"data"`
		Message string          `json:"message"`
		Error   string          `json:"error"`
	}
	if err := json.Unmarshal(data, &env); err == nil && env.Success != nil {
		if !*env.Success {
			return newError(KindUpstream, "Docmost reported a failed operation")
		}
		if len(env.Data) == 0 {
			return nil
		}
		return json.Unmarshal(env.Data, out)
	}
	return json.Unmarshal(data, out)
}

func (c *Client) ensureSession(ctx context.Context) (session, error) {
	c.mu.Lock()
	if c.validLocked() {
		s := c.session
		c.mu.Unlock()
		return s, nil
	}
	if f := c.flight; f != nil {
		done := f.done
		c.mu.Unlock()
		select {
		case <-done:
		case <-ctx.Done():
			return session{}, contextError(ctx)
		}
		c.mu.Lock()
		s, err := c.session, f.err
		c.mu.Unlock()
		if err != nil {
			return session{}, err
		}
		if s.token == "" {
			return session{}, ErrAuth
		}
		return s, nil
	}
	f := &flight{done: make(chan struct{})}
	c.flight = f
	c.mu.Unlock()

	c.loginAndStore(ctx, f)

	c.mu.Lock()
	s, err := c.session, f.err
	c.mu.Unlock()
	return s, err
}

func (c *Client) renew(ctx context.Context, generation uint64) error {
	c.mu.Lock()
	if c.session.generation != generation && c.session.token != "" {
		c.mu.Unlock()
		return nil
	}
	if f := c.flight; f != nil {
		done := f.done
		c.mu.Unlock()
		select {
		case <-done:
		case <-ctx.Done():
			return contextError(ctx)
		}
		c.mu.Lock()
		err := f.err
		c.mu.Unlock()
		return err
	}
	f := &flight{done: make(chan struct{})}
	c.flight = f
	c.mu.Unlock()

	c.loginAndStore(ctx, f)

	c.mu.Lock()
	err := f.err
	c.mu.Unlock()
	return err
}

func (c *Client) validLocked() bool {
	if c.session.token == "" {
		return false
	}
	if c.session.expiresAt.IsZero() {
		return true
	}
	return time.Now().Before(c.session.expiresAt.Add(-30 * time.Second))
}

func (c *Client) loginAndStore(ctx context.Context, f *flight) {
	s, err := c.login(ctx)
	c.mu.Lock()
	f.err = err
	if err == nil {
		s.generation = c.session.generation + 1
		c.session = s
	}
	c.flight = nil
	close(f.done)
	c.mu.Unlock()
}

func (c *Client) login(ctx context.Context) (session, error) {
	body, err := json.Marshal(map[string]string{"email": c.email, "password": c.password})
	if err != nil {
		return session{}, err
	}
	resp, err := c.send(ctx, http.MethodPost, loginPath, body, "", "application/json")
	if err != nil {
		return session{}, c.networkError(ctx, err, false)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))

	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return session{}, ErrAuth
		}
		return session{}, statusError(resp.StatusCode)
	}
	for _, cookie := range resp.Cookies() {
		if cookie.Name == authToken && cookie.Value != "" {
			s := session{token: cookie.Value}
			if !cookie.Expires.IsZero() {
				s.expiresAt = cookie.Expires
			}
			return s, nil
		}
	}
	return session{}, errNoToken
}

func (c *Client) networkError(ctx context.Context, err error, write bool) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		if write {
			return &Error{Kind: KindOutcomeUnknown, Message: ErrOutcomeUnknown.Message, Err: ctxErr}
		}
		return contextError(ctx)
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		if write {
			return &Error{Kind: KindOutcomeUnknown, Message: ErrOutcomeUnknown.Message, Err: err}
		}
		return &Error{Kind: KindTimeout, Message: ErrTimeout.Message, Err: err}
	}
	if write {
		return &Error{Kind: KindOutcomeUnknown, Message: ErrOutcomeUnknown.Message, Err: err}
	}
	return &Error{Kind: KindUnavailable, Message: ErrUnavailable.Message, Err: err}
}

func contextError(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return &Error{Kind: KindTimeout, Message: ErrTimeout.Message, Err: ctx.Err()}
	}
	return &Error{Kind: KindTimeout, Message: "Docmost request was canceled", Err: ctx.Err()}
}
