package bridge

import "net/http"

// Error is a semantic bridge error. Code is stable and safe for clients.
type Error struct {
	Code    string
	Status  int
	Message string
	Err     error
}

func (e *Error) Error() string { return e.Message }

func (e *Error) Unwrap() error { return e.Err }

// Is matches errors by stable code.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Code == e.Code
}

// Sentinel errors.
var (
	ErrUnauthorized         = &Error{Code: "unauthorized", Status: http.StatusUnauthorized, Message: "A valid bearer token is required."}
	ErrForbidden            = &Error{Code: "forbidden", Status: http.StatusForbidden, Message: "The token is not allowed to perform this operation."}
	ErrReadOnly             = &Error{Code: "forbidden", Status: http.StatusForbidden, Message: "The bridge is running in read-only mode."}
	ErrNotFound             = &Error{Code: "not_found", Status: http.StatusNotFound, Message: "The requested resource was not found."}
	ErrPageNotFound         = &Error{Code: "page_not_found", Status: http.StatusNotFound, Message: "The requested page was not found."}
	ErrCommentNotFound      = &Error{Code: "comment_not_found", Status: http.StatusNotFound, Message: "The requested comment was not found."}
	ErrSpaceNotFound        = &Error{Code: "space_not_found", Status: http.StatusNotFound, Message: "The requested space was not found."}
	ErrAttachmentNotFound   = &Error{Code: "attachment_not_found", Status: http.StatusNotFound, Message: "The requested attachment was not found."}
	ErrUnsupportedMediaType = &Error{Code: "unsupported_media_type", Status: http.StatusUnsupportedMediaType, Message: "The attachment media type is not allowed."}
	ErrInvalid              = &Error{Code: "invalid_request", Status: http.StatusBadRequest, Message: "The request is invalid."}
	ErrValidation           = &Error{Code: "validation_failed", Status: http.StatusUnprocessableEntity, Message: "The request failed validation."}
	ErrConflict             = &Error{Code: "conflict", Status: http.StatusConflict, Message: "The operation conflicts with the current state."}
	ErrTooLarge             = &Error{Code: "payload_too_large", Status: http.StatusRequestEntityTooLarge, Message: "The request payload is too large."}
	ErrRateLimited          = &Error{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: "Too many requests."}
	ErrInternal             = &Error{Code: "internal_error", Status: http.StatusInternalServerError, Message: "An internal error occurred."}
	ErrUpstream             = &Error{Code: "upstream_error", Status: http.StatusBadGateway, Message: "Docmost returned an error."}
	ErrUpstreamAuth         = &Error{Code: "upstream_auth_failed", Status: http.StatusServiceUnavailable, Message: "The bridge could not authenticate with Docmost."}
	ErrUnavailable          = &Error{Code: "upstream_unavailable", Status: http.StatusServiceUnavailable, Message: "Docmost is unavailable."}
	ErrServerBusy           = &Error{Code: "server_busy", Status: http.StatusServiceUnavailable, Message: "The bridge is at capacity. Retry later."}
	ErrTimeout              = &Error{Code: "upstream_timeout", Status: http.StatusGatewayTimeout, Message: "Docmost did not respond in time."}
	ErrOutcomeUnknown       = &Error{Code: "operation_outcome_unknown", Status: http.StatusGatewayTimeout, Message: "The write may have been applied but its outcome is unknown."}
)

func withMessage(base *Error, msg string) *Error {
	clone := *base
	clone.Message = msg
	return &clone
}
