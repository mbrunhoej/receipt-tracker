// Package authentication checks bearer tokens by asking authorization-server through the gateway.
package authentication

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"common/httpapi"
	"common/metrics"
)

const (
	// IntrospectionTimeout must stay below a service's request timeout, or there is no time left
	// for the request itself.
	IntrospectionTimeout  = 5 * time.Second
	maxIntrospectionBytes = 64 << 10
)

var tokenChecks = metrics.StartAtZero(promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "token_checks_total",
	Help: "Requests to protected routes, by token: valid, missing, rejected, or error if it could not be checked.",
}, []string{"result"}), "valid", "missing", "rejected", "error")

// ErrUnauthenticated means that the token was rejected.
var ErrUnauthenticated = errors.New("invalid or expired token")

// TokenValidator is implemented by Introspector. Tests can replace it.
type TokenValidator interface {
	// ValidateToken returns the id of the token's user. It returns ErrUnauthenticated if the
	// token is rejected, and another error if it could not be checked.
	ValidateToken(ctx context.Context, token string) (userID string, err error)
}

// Introspector validates tokens by asking authorization-server through the gateway.
type Introspector struct {
	url string
	// Client is exported so that a service's tests can replace its transport.
	Client *http.Client
}

// NewIntrospector takes the gateway's URL without a trailing slash.
func NewIntrospector(gatewayURL string) *Introspector {
	return &Introspector{
		url: gatewayURL + "/authorization-server/introspect",
		Client: &http.Client{
			Timeout:   IntrospectionTimeout,
			Transport: metrics.Transport("authorization-server"),
		},
	}
}

// ValidateToken implements TokenValidator.
func (i *Introspector) ValidateToken(ctx context.Context, token string) (string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, i.url, nil)
	if err != nil {
		return "", err
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := i.Client.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()

	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized:
		return "", ErrUnauthenticated
	default:
		return "", fmt.Errorf("introspection failed with status %d", response.StatusCode)
	}

	var result struct {
		Active bool   `json:"active"`
		ID     string `json:"id"`
	}
	body := io.LimitReader(response.Body, maxIntrospectionBytes)
	if err := json.NewDecoder(body).Decode(&result); err != nil {
		return "", fmt.Errorf("reading the introspection response: %w", err)
	}
	if !result.Active {
		return "", ErrUnauthenticated
	}
	if result.ID == "" {
		return "", errors.New("the introspection response has no user id")
	}
	return result.ID, nil
}

// BearerToken reads the token from the Authorization header. It returns "" if there is none.
func BearerToken(r *http.Request) string {
	scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(token)
}

// Require validates the bearer token and passes the id of its user to next. The service supplies
// writeError, because each one has its own shape for error responses.
func Require(
	tokens TokenValidator,
	writeError func(w http.ResponseWriter, status int, message string),
	next func(w http.ResponseWriter, r *http.Request, userID string),
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := BearerToken(r)
		if token == "" {
			tokenChecks.WithLabelValues("missing").Inc()
			w.Header().Set("WWW-Authenticate", "Bearer")
			httpapi.WriteJSON(w, http.StatusUnauthorized, map[string]string{"detail": "Not authenticated"})
			return
		}
		userID, err := tokens.ValidateToken(r.Context(), token)
		if errors.Is(err, ErrUnauthenticated) {
			tokenChecks.WithLabelValues("rejected").Inc()
			writeError(w, http.StatusUnauthorized, "Unauthenticated")
			return
		}
		// Not 401, because the web UI signs the user out on that.
		if err != nil {
			tokenChecks.WithLabelValues("error").Inc()
			slog.Error("Validating a token failed", "error", err)
			writeError(w, http.StatusInternalServerError, "Internal server error.")
			return
		}
		tokenChecks.WithLabelValues("valid").Inc()
		next(w, r, userID)
	}
}
