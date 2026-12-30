// Package httpapi holds what the services' HTTP APIs have in common.
//
// Error responses other than the ones here differ per service, and clients depend on them, so
// each service writes its own.
package httpapi

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

// KeepPrivate tells browsers and proxies not to store the response, which can hold a token or a
// user's data, and not to guess another type for it. WriteJSON does this itself.
func KeepPrivate(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}

// WriteJSON never logs the body, because it can hold a token or a password hash.
func WriteJSON(w http.ResponseWriter, status int, body any) {
	KeepPrivate(w)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Error("Writing a response failed", "error", err)
	}
}

// InvalidField describes a rejected input field, in the shape FastAPI uses.
type InvalidField struct {
	Type  string   `json:"type"`
	Loc   []string `json:"loc"`
	Msg   string   `json:"msg"`
	Input any      `json:"input"`
}

// MissingField describes a required field that is absent. The location is "body" or "query".
func MissingField(location, name string) InvalidField {
	return InvalidField{Type: "missing", Loc: []string{location, name}, Msg: "Field required"}
}

// WriteInvalid answers a request that has invalid fields.
func WriteInvalid(w http.ResponseWriter, fields ...InvalidField) {
	WriteJSON(w, http.StatusUnprocessableEntity, map[string]any{"detail": fields})
}

// NotFound handles requests for paths that do not exist.
func NotFound(w http.ResponseWriter, _ *http.Request) {
	WriteJSON(w, http.StatusNotFound, map[string]string{"detail": "Not Found"})
}

// MethodNotAllowed handles requests for a path that exists, with a method it does not have.
func MethodNotAllowed(allow string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Allow", allow)
		WriteJSON(w, http.StatusMethodNotAllowed, map[string]string{"detail": "Method Not Allowed"})
	}
}
