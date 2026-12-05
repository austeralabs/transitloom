// Package httpx holds the few helpers every module's handlers share: JSON in and out, and errors in
// the one shape the web app reads, {"error": "..."}.
package httpx

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
)

// MaxJSONBody caps a JSON request body; uploads have their own limits.
const MaxJSONBody = 1 << 20

func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Debug("writing response", "err", err)
	}
}

func OK(w http.ResponseWriter, v any) { JSON(w, http.StatusOK, v) }

func NoContent(w http.ResponseWriter) { w.WriteHeader(http.StatusNoContent) }

// Error writes {"error": message}.
func Error(w http.ResponseWriter, status int, message string) {
	JSON(w, status, map[string]string{"error": message})
}

func BadRequest(w http.ResponseWriter, message string) { Error(w, http.StatusBadRequest, message) }
func NotFound(w http.ResponseWriter)                   { w.WriteHeader(http.StatusNotFound) }
func Unauthorized(w http.ResponseWriter)               { w.WriteHeader(http.StatusUnauthorized) }
func Forbidden(w http.ResponseWriter, message string)  { Error(w, http.StatusForbidden, message) }

// Internal logs err and answers 500 without details: they may hold paths or SQL.
func Internal(w http.ResponseWriter, r *http.Request, err error) {
	slog.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
	Error(w, http.StatusInternalServerError, "Something went wrong. Try again.")
}

// Decode reads a JSON body into v. On failure it has already answered 400 and returns false.
func Decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, MaxJSONBody)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			Error(w, http.StatusRequestEntityTooLarge, "The request is too large.")
		} else {
			BadRequest(w, "The request body is not valid JSON.")
		}
		return false
	}
	return true
}

// Middleware wraps a handler; modules use it for sign-in and role checks.
type Middleware func(http.Handler) http.Handler
