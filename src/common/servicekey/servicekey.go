// Package servicekey protects routes that only other services may call. They are reachable from the
// internet like all others, so they ask for a secret that the services share.
package servicekey

import (
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"log/slog"
	"net/http"

	"common/environment"
)

const (
	// Header carries the key. Never log it.
	Header    = "X-Service-Key"
	minLength = 32
)

// Load reads the key from SERVICE_KEY. There is no default, because a known key protects nothing.
func Load() (string, error) {
	key := environment.String("SERVICE_KEY", "")
	if len(key) < minLength {
		return "", fmt.Errorf("SERVICE_KEY must be set to a secret of at least %d characters", minLength)
	}
	return key, nil
}

// Require calls next only if the request has the key. An empty key lets nobody in.
func Require(
	key string,
	writeError func(w http.ResponseWriter, status int, message string),
	next http.HandlerFunc,
) http.HandlerFunc {
	// Hashes have equal lengths, so comparing them does not reveal the length of the key.
	expected := sha256.Sum256([]byte(key))
	return func(w http.ResponseWriter, r *http.Request) {
		given := sha256.Sum256([]byte(r.Header.Get(Header)))
		if key == "" || subtle.ConstantTimeCompare(given[:], expected[:]) != 1 {
			slog.Warn("A request without the service key was refused", "route", r.Pattern)
			writeError(w, http.StatusUnauthorized, "Unauthenticated")
			return
		}
		next(w, r)
	}
}
