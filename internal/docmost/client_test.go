package docmost

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func newTestClient(t *testing.T, base string, maxResponse int64) *Client {
	t.Helper()
	c, err := New(Config{
		BaseURL:         base,
		Email:           "automation@example.com",
		Password:        "secret",
		RequestTimeout:  5 * time.Second,
		MaxResponseSize: maxResponse,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return c
}

func TestSessionReuse(t *testing.T) {
	var logins atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case loginPath:
			logins.Add(1)
			http.SetCookie(w, &http.Cookie{Name: authToken, Value: "tok"})
			_, _ = w.Write([]byte(`{"success":true}`))
		case spacesPath:
			if _, err := r.Cookie(authToken); err != nil {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"items":[{"id":"s1","name":"Engineering"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL, 0)
	for i := 0; i < 3; i++ {
		list, err := c.ListSpaces(context.Background(), ListSpacesParams{Limit: 10})
		if err != nil {
			t.Fatalf("ListSpaces: %v", err)
		}
		if len(list.Items) != 1 || list.Items[0].ID != "s1" {
			t.Fatalf("unexpected list: %+v", list)
		}
	}
	if got := logins.Load(); got != 1 {
		t.Fatalf("logins = %d, want 1", got)
	}
}

func TestConcurrentReauthIsSingleFlight(t *testing.T) {
	var logins atomic.Int32
	var reject atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case loginPath:
			n := logins.Add(1)
			reject.Store(false)
			http.SetCookie(w, &http.Cookie{Name: authToken, Value: fmt.Sprintf("tok-%d", n)})
			_, _ = w.Write([]byte(`{"success":true}`))
		case spacesPath:
			if reject.Load() {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"items":[]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL, 0)
	if _, err := c.ListSpaces(context.Background(), ListSpacesParams{}); err != nil {
		t.Fatalf("prime: %v", err)
	}
	reject.Store(true)

	const workers = 25
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := c.ListSpaces(context.Background(), ListSpacesParams{}); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent ListSpaces: %v", err)
	}
	if got := logins.Load(); got != 2 {
		t.Fatalf("logins = %d, want 2 (initial + one renewal)", got)
	}
}

func TestDecodeEnvelopeAndDirect(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case loginPath:
			http.SetCookie(w, &http.Cookie{Name: authToken, Value: "tok"})
			_, _ = w.Write([]byte(`{}`))
		case spaceInfoPath:
			_, _ = w.Write([]byte(`{"success":true,"data":{"id":"s1","name":"Wrapped"}}`))
		case spacesPath:
			_, _ = w.Write([]byte(`{"items":[{"id":"s1","name":"Direct"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL, 0)
	space, err := c.GetSpace(context.Background(), "s1")
	if err != nil {
		t.Fatalf("GetSpace: %v", err)
	}
	if space.Name != "Wrapped" {
		t.Fatalf("name = %q", space.Name)
	}
	list, err := c.ListSpaces(context.Background(), ListSpacesParams{})
	if err != nil {
		t.Fatalf("ListSpaces: %v", err)
	}
	if len(list.Items) != 1 || list.Items[0].Name != "Direct" {
		t.Fatalf("unexpected list: %+v", list)
	}
}

func TestStatusMapping(t *testing.T) {
	cases := []struct {
		status int
		want   error
	}{
		{http.StatusForbidden, ErrForbidden},
		{http.StatusNotFound, ErrNotFound},
		{http.StatusConflict, ErrConflict},
		{http.StatusTooManyRequests, ErrRateLimited},
		{http.StatusInternalServerError, ErrUpstream},
	}
	for _, tc := range cases {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == loginPath {
					http.SetCookie(w, &http.Cookie{Name: authToken, Value: "tok"})
					return
				}
				w.WriteHeader(tc.status)
			}))
			defer srv.Close()
			c := newTestClient(t, srv.URL, 0)
			_, err := c.ListSpaces(context.Background(), ListSpacesParams{})
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestOversizedResponseRejected(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == loginPath {
			http.SetCookie(w, &http.Cookie{Name: authToken, Value: "tok"})
			return
		}
		_, _ = w.Write([]byte(`{"items":[{"id":"` + strings.Repeat("x", 100) + `"}]}`))
	}))
	defer srv.Close()
	c := newTestClient(t, srv.URL, 16)
	_, err := c.ListSpaces(context.Background(), ListSpacesParams{})
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v, want ErrTooLarge", err)
	}
}

func TestRedirectsNotFollowed(t *testing.T) {
	var followed atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		followed.Store(true)
	}))
	defer target.Close()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == loginPath {
			http.SetCookie(w, &http.Cookie{Name: authToken, Value: "tok"})
			return
		}
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL, 0)
	if _, err := c.ListSpaces(context.Background(), ListSpacesParams{}); err == nil {
		t.Fatal("expected error for redirect")
	}
	if followed.Load() {
		t.Fatal("client followed redirect")
	}
}

func TestLoginWithoutCookieFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":true}`))
	}))
	defer srv.Close()
	c := newTestClient(t, srv.URL, 0)
	_, err := c.ListSpaces(context.Background(), ListSpacesParams{})
	if !errors.Is(err, ErrAuth) {
		t.Fatalf("err = %v, want ErrAuth", err)
	}
}

func TestReadCancellationRemainsTimeout(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == loginPath {
			http.SetCookie(w, &http.Cookie{Name: authToken, Value: "tok"})
			return
		}
		<-release
	}))
	defer srv.Close()
	defer close(release)

	c := newTestClient(t, srv.URL, 0)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err := c.ListSpaces(ctx, ListSpacesParams{})
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("err = %v, want ErrTimeout", err)
	}
}
