// Package rest implements the HTTP transport for the bridge REST API.
package rest

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/lucasmenendez/docmost-ce-bridge/internal/bridge"
	"github.com/lucasmenendez/docmost-ce-bridge/internal/server/middleware"
)

// SuccessResponse is the standard success envelope.
type SuccessResponse[T any] struct {
	OK   bool `json:"ok"`
	Data T    `json:"data"`
}

// ErrorBody describes a stable error code and safe message.
type ErrorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// ErrorResponse is the standard error envelope.
type ErrorResponse struct {
	OK        bool      `json:"ok"`
	Error     ErrorBody `json:"error"`
	RequestID string    `json:"request_id,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeSuccess[T any](w http.ResponseWriter, status int, data T) {
	writeJSON(w, status, SuccessResponse[T]{OK: true, Data: data})
}

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	var be *bridge.Error
	if !errors.As(err, &be) {
		be = bridge.ErrInternal
	}
	status := be.Status
	if status == 0 {
		status = http.StatusInternalServerError
	}
	code := be.Code
	if code == "" {
		code = "internal_error"
	}
	message := be.Message
	if message == "" {
		message = "An internal error occurred."
	}
	writeJSON(w, status, ErrorResponse{
		OK:        false,
		Error:     ErrorBody{Code: code, Message: message},
		RequestID: middleware.RequestIDFromContext(r.Context()),
	})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, maxBody int64, dst any) error {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return withMessage(bridge.ErrInvalid, "Content-Type must be application/json.")
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return bridge.ErrTooLarge
		}
		return withMessage(bridge.ErrValidation, "The request body is not valid JSON.")
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return withMessage(bridge.ErrValidation, "The request body must contain exactly one JSON object.")
	}
	return nil
}

func withMessage(base *bridge.Error, msg string) *bridge.Error {
	clone := *base
	clone.Message = msg
	return &clone
}

func queryBool(r *http.Request, key string, def bool) (bool, error) {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return def, nil
	}
	switch strings.ToLower(raw) {
	case "true":
		return true, nil
	case "false":
		return false, nil
	default:
		return false, withMessage(bridge.ErrValidation, key+" must be true or false.")
	}
}

func queryInt(r *http.Request, key string, def int) (int, error) {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return def, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, withMessage(bridge.ErrValidation, key+" must be an integer.")
	}
	return n, nil
}
