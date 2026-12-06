package docmost

import "fmt"

// Kind classifies an upstream failure.
type Kind string

const (
	KindAuth           Kind = "upstream_auth_failed"
	KindForbidden      Kind = "forbidden"
	KindNotFound       Kind = "not_found"
	KindInvalid        Kind = "invalid_request"
	KindConflict       Kind = "conflict"
	KindRateLimited    Kind = "rate_limited"
	KindTooLarge       Kind = "payload_too_large"
	KindUnsupported    Kind = "unsupported_media_type"
	KindUpstream       Kind = "upstream_error"
	KindUnavailable    Kind = "upstream_unavailable"
	KindTimeout        Kind = "upstream_timeout"
	KindProtocol       Kind = "upstream_protocol_error"
	KindOutcomeUnknown Kind = "operation_outcome_unknown"
)

// Error is a typed Docmost client error. Its message is safe to expose to
// clients: it never contains upstream bodies, credentials, or cookies.
type Error struct {
	Kind    Kind
	Message string
	Status  int
	Err     error
}

func (e *Error) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return string(e.Kind)
}

func (e *Error) Unwrap() error { return e.Err }

// Is lets callers match errors by kind with errors.Is.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Kind == e.Kind
}

// Sentinel errors for errors.Is matching.
var (
	ErrAuth           = &Error{Kind: KindAuth, Message: "Docmost authentication failed"}
	ErrForbidden      = &Error{Kind: KindForbidden, Message: "Docmost denied the operation"}
	ErrNotFound       = &Error{Kind: KindNotFound, Message: "Docmost resource not found"}
	ErrInvalid        = &Error{Kind: KindInvalid, Message: "Docmost rejected the request"}
	ErrConflict       = &Error{Kind: KindConflict, Message: "Docmost reported a conflict"}
	ErrRateLimited    = &Error{Kind: KindRateLimited, Message: "Docmost rate limited the request"}
	ErrTooLarge       = &Error{Kind: KindTooLarge, Message: "Docmost response exceeded the size limit"}
	ErrUnsupported    = &Error{Kind: KindUnsupported, Message: "Docmost rejected the media type"}
	ErrUpstream       = &Error{Kind: KindUpstream, Message: "Docmost returned an error"}
	ErrUnavailable    = &Error{Kind: KindUnavailable, Message: "Docmost is unavailable"}
	ErrTimeout        = &Error{Kind: KindTimeout, Message: "Docmost request timed out"}
	ErrProtocol       = &Error{Kind: KindProtocol, Message: "Docmost returned an unexpected response"}
	ErrOutcomeUnknown = &Error{Kind: KindOutcomeUnknown, Message: "The write may have been applied but its outcome is unknown"}
)

func newError(kind Kind, msg string) *Error {
	return &Error{Kind: kind, Message: msg}
}

func statusError(status int) *Error {
	switch status {
	case 400, 422:
		return &Error{Kind: KindInvalid, Message: "Docmost rejected the request", Status: status}
	case 401:
		return &Error{Kind: KindAuth, Message: "Docmost authentication failed", Status: status}
	case 403:
		return &Error{Kind: KindForbidden, Message: "Docmost denied the operation", Status: status}
	case 404:
		return &Error{Kind: KindNotFound, Message: "Docmost resource not found", Status: status}
	case 409:
		return &Error{Kind: KindConflict, Message: "Docmost reported a conflict", Status: status}
	case 413:
		return &Error{Kind: KindTooLarge, Message: "Docmost rejected an oversized payload", Status: status}
	case 415:
		return &Error{Kind: KindUnsupported, Message: "Docmost rejected the media type", Status: status}
	case 429:
		return &Error{Kind: KindRateLimited, Message: "Docmost rate limited the request", Status: status}
	default:
		return &Error{Kind: KindUpstream, Message: "Docmost returned an error", Status: status}
	}
}

func wrapProtocol(err error) error {
	return &Error{Kind: KindProtocol, Message: "Docmost returned an unexpected response", Err: err}
}

var errNoToken = fmt.Errorf("login response did not include an authToken cookie: %w", ErrAuth)
