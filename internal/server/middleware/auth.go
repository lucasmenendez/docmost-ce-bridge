package middleware

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/lucasmenendez/docmost-ce-bridge/internal/bridge"
)

// Authenticator validates bridge bearer tokens.
type Authenticator struct {
	credentials []bridge.Credential
}

// NewAuthenticator builds an authenticator from a credential list.
func NewAuthenticator(credentials []bridge.Credential) *Authenticator {
	return &Authenticator{credentials: credentials}
}

// Middleware rejects requests without a valid bearer token and attaches the
// matching principal to the request context.
func (a *Authenticator) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := bearerToken(r.Header.Get("Authorization"))
		if !ok {
			WriteError(w, r, http.StatusUnauthorized, "unauthorized", "A valid bearer token is required.")
			return
		}
		sum := bridge.HashToken(token)
		var principal bridge.Principal
		found := false
		for i := range a.credentials {
			if subtle.ConstantTimeCompare(sum[:], a.credentials[i].TokenSHA256[:]) == 1 {
				cred := a.credentials[i]
				principal = bridge.Principal{
					ID:            cred.ID,
					Scopes:        cred.Scopes,
					AllowedSpaces: cred.AllowedSpaces,
					AllSpaces:     cred.AllSpaces,
				}
				found = true
			}
		}
		if !found {
			WriteError(w, r, http.StatusUnauthorized, "unauthorized", "A valid bearer token is required.")
			return
		}
		next.ServeHTTP(w, r.WithContext(bridge.WithPrincipal(r.Context(), principal)))
	})
}

func bearerToken(header string) (string, bool) {
	const prefix = "Bearer "
	if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return "", false
	}
	token := strings.TrimSpace(header[len(prefix):])
	if token == "" {
		return "", false
	}
	return token, true
}
