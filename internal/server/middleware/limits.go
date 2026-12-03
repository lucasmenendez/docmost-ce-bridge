package middleware

import (
	"net/http"
	"sync"
	"time"

	"github.com/lucasmenendez/docmost-ce-bridge/internal/bridge"
)

// Concurrency bounds in-flight requests. It rejects immediately instead of
// building an unbounded queue.
func Concurrency(max int) Middleware {
	sem := make(chan struct{}, max)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
				next.ServeHTTP(w, r)
			default:
				WriteError(w, r, http.StatusServiceUnavailable, "server_busy", "The bridge is at capacity. Retry later.")
			}
		})
	}
}

type rateBucket struct {
	tokens float64
	last   time.Time
}

type rateLimiter struct {
	mu          sync.Mutex
	buckets     map[string]*rateBucket
	perSecond   float64
	burst       float64
	lastCleanup time.Time
}

// RateLimit applies a token bucket per authenticated principal.
func RateLimit(perMinute, burst int) Middleware {
	limiter := &rateLimiter{
		buckets:     make(map[string]*rateBucket),
		perSecond:   float64(perMinute) / 60,
		burst:       float64(burst),
		lastCleanup: time.Now(),
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			key := "anonymous"
			if p, ok := bridge.PrincipalFromContext(r.Context()); ok {
				key = p.ID
			}
			ok, retry := limiter.allow(key)
			if !ok {
				seconds := int(retry.Seconds())
				if seconds < 1 {
					seconds = 1
				}
				w.Header().Set("Retry-After", itoa(seconds))
				WriteError(w, r, http.StatusTooManyRequests, "rate_limited", "Too many requests.")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (l *rateLimiter) allow(key string) (bool, time.Duration) {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()

	l.cleanupLocked(now)
	b, ok := l.buckets[key]
	if !ok {
		b = &rateBucket{tokens: l.burst, last: now}
		l.buckets[key] = b
	}
	elapsed := now.Sub(b.last).Seconds()
	if elapsed > 0 {
		b.tokens += elapsed * l.perSecond
		if b.tokens > l.burst {
			b.tokens = l.burst
		}
	}
	b.last = now
	if b.tokens < 1 {
		missing := 1 - b.tokens
		return false, time.Duration(missing / l.perSecond * float64(time.Second))
	}
	b.tokens--
	return true, 0
}

func (l *rateLimiter) cleanupLocked(now time.Time) {
	if now.Sub(l.lastCleanup) < time.Minute {
		return
	}
	l.lastCleanup = now
	for key, b := range l.buckets {
		if now.Sub(b.last) > 10*time.Minute {
			delete(l.buckets, key)
		}
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
