package middleware

import (
	"net"
	"net/http"
	"net/url"
	"strings"
)

// HostOrigin validates the effective Host header and, when present, Origin.
// Non-browser clients that omit Origin remain allowed.
func HostOrigin(allowedHosts, allowedOrigins []string) Middleware {
	hosts := make(map[string]struct{}, len(allowedHosts))
	for _, h := range allowedHosts {
		hosts[normalizeHost(h)] = struct{}{}
	}
	origins := make(map[string]struct{}, len(allowedOrigins))
	for _, o := range allowedOrigins {
		origins[strings.ToLower(strings.TrimRight(o, "/"))] = struct{}{}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			host := normalizeHost(r.Host)
			if _, ok := hosts[host]; !ok {
				WriteError(w, r, http.StatusForbidden, "forbidden", "The Host header is not allowed.")
				return
			}
			if origin := r.Header.Get("Origin"); origin != "" {
				parsed, err := url.Parse(origin)
				if err != nil || parsed.Scheme == "" || parsed.Host == "" {
					WriteError(w, r, http.StatusForbidden, "forbidden", "The Origin header is invalid.")
					return
				}
				key := strings.ToLower(parsed.Scheme + "://" + parsed.Host)
				if _, ok := origins[key]; !ok {
					WriteError(w, r, http.StatusForbidden, "forbidden", "The Origin is not allowed.")
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

func normalizeHost(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.ToLower(strings.Trim(host, "[]"))
}
