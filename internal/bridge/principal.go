package bridge

import (
	"context"
	"crypto/sha256"
)

// Scope is a capability granted to a bridge token.
type Scope string

const (
	ScopeRead         Scope = "read"
	ScopePagesWrite   Scope = "pages:write"
	ScopePagesMove    Scope = "pages:move"
	ScopePagesDelete  Scope = "pages:delete"
	ScopeSpacesWrite  Scope = "spaces:write"
	ScopeMembersWrite Scope = "members:write"
	ScopeSpacesDelete Scope = "spaces:delete"
)

// Principal is the authenticated consumer of the bridge.
type Principal struct {
	ID            string
	Scopes        []Scope
	AllowedSpaces []string
	AllSpaces     bool
}

// HasScope reports whether the principal holds scope.
func (p Principal) HasScope(scope Scope) bool {
	for _, s := range p.Scopes {
		if s == scope {
			return true
		}
	}
	return false
}

// CanAccessSpace reports whether the principal may access spaceID. An empty
// allowlist never means global access unless AllSpaces is explicitly set.
func (p Principal) CanAccessSpace(spaceID string) bool {
	if p.AllSpaces {
		return true
	}
	for _, s := range p.AllowedSpaces {
		if s == spaceID {
			return true
		}
	}
	return false
}

// Credential is a token together with its policy.
type Credential struct {
	ID            string
	TokenSHA256   [32]byte
	Scopes        []Scope
	AllowedSpaces []string
	AllSpaces     bool
}

// HashToken returns the SHA-256 digest used for credential comparison.
func HashToken(token string) [32]byte {
	return sha256.Sum256([]byte(token))
}

type principalKey struct{}

// WithPrincipal stores the authenticated principal in ctx.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// PrincipalFromContext retrieves the authenticated principal.
func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(Principal)
	return p, ok
}
