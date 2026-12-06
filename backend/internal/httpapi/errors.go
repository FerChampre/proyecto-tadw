package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
)

const (
	ErrCodeInvalidRequest        = "invalid_request"
	ErrCodeNotFound              = "not_found"
	ErrCodeNotReady              = "not_ready"
	ErrCodeDependencyUnavailable = "dependency_unavailable"
	ErrCodeInternal              = "internal_error"

	retryAfterSeconds = "5"
)

type errorEnvelope struct {
	Error errorBody `json:"error"`
}

type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details any    `json:"details"`
}

func writeJSON(writer http.ResponseWriter, status int, payload any) {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	encoder := json.NewEncoder(writer)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(payload)
}

func writeRawJSON(writer http.ResponseWriter, status int, raw json.RawMessage) {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	_, _ = writer.Write(raw)
}

func writeError(writer http.ResponseWriter, status int, code, message string, details any) {
	if status == http.StatusServiceUnavailable {
		writer.Header().Set("Retry-After", retryAfterSeconds)
	}
	writeJSON(writer, status, errorEnvelope{
		Error: errorBody{
			Code:    code,
			Message: message,
			Details: details,
		},
	})
}

func writeMethodNotAllowed(writer http.ResponseWriter, allowed ...string) {
	writer.Header().Set("Allow", strings.Join(allowed, ", "))
	writeError(writer, http.StatusMethodNotAllowed, ErrCodeInvalidRequest, "method not allowed", nil)
}
