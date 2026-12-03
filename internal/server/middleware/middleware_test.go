package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/lucasmenendez/docmost-ce-bridge/internal/bridge"
)

func TestAuthenticator(t *testing.T) {
	sum := bridge.HashToken("secret")
	auth := NewAuthenticator([]bridge.Credential{{
		ID:          "test",
		TokenSHA256: sum,
		Scopes:      []bridge.Scope{bridge.ScopeRead},
		AllSpaces:   true,
	}})

	var got bridge.Principal
	handler := auth.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, _ = bridge.PrincipalFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	}))

	t.Run("valid", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Authorization", "Bearer secret")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d", rec.Code)
		}
		if got.ID != "test" {
			t.Fatalf("principal = %+v", got)
		}
	})

	t.Run("missing", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d", rec.Code)
		}
	})

	t.Run("wrong", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Authorization", "Bearer nope")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d", rec.Code)
		}
	})
}

func TestHostOrigin(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	handler := HostOrigin([]string{"bridge.example.com"}, []string{"https://app.example.com"})(next)

	cases := []struct {
		name   string
		host   string
		origin string
		want   int
	}{
		{"no origin", "bridge.example.com", "", http.StatusOK},
		{"allowed origin", "bridge.example.com:8443", "https://app.example.com", http.StatusOK},
		{"bad host", "evil.example", "", http.StatusForbidden},
		{"bad origin", "bridge.example.com", "https://evil.example", http.StatusForbidden},
		{"malformed origin", "bridge.example.com", "not-a-url", http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Host = tc.host
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d", rec.Code, tc.want)
			}
		})
	}
}

func TestRateLimit(t *testing.T) {
	handler := RateLimit(60, 1)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req = req.WithContext(bridge.WithPrincipal(req.Context(), bridge.Principal{ID: "a"}))

	first := httptest.NewRecorder()
	handler.ServeHTTP(first, req)
	if first.Code != http.StatusOK {
		t.Fatalf("first status = %d", first.Code)
	}
	second := httptest.NewRecorder()
	handler.ServeHTTP(second, req)
	if second.Code != http.StatusTooManyRequests {
		t.Fatalf("second status = %d, want 429", second.Code)
	}
}
