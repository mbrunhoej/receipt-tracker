package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"common/httpapi"
	"common/metrics"
)

const (
	maxBodyBytes = 64 << 10
	// maxPasswordBytes is the most bcrypt can hash. Go ignores what comes after it, which would
	// accept a longer password that only starts with the right one.
	maxPasswordBytes = 72
	// requestTimeout must stay below the server's WriteTimeout, or the client gets no response.
	requestTimeout = 10 * time.Second
)

var corsPolicy = httpapi.CORSPolicy{
	Origins: []string{"https://receipt-tracker.lan", "http://localhost:8003"},
	Methods: "GET, HEAD, OPTIONS, POST",
}

var (
	errUserNotFound       = errors.New("user not found")
	errTokenNotFound      = errors.New("token not found")
	errInvalidCredentials = errors.New("invalid credentials")
	// These two are only for the metrics. A client must not learn which one it was.
	errUnknownUser  = fmt.Errorf("%w: unknown user", errInvalidCredentials)
	errUnusableHash = fmt.Errorf("%w: unusable hash", errInvalidCredentials)
)

// userFinder, settingsReader and tokenStore are interfaces so that tests need no gateway and no Valkey.
type userFinder interface {
	// GetUser returns errUserNotFound when there is no such user.
	GetUser(ctx context.Context, username string) (user, error)
}

type settingsReader interface {
	// TokenExpire returns how long a new token stays valid. Zero means forever.
	TokenExpire(ctx context.Context) (time.Duration, error)
}

type tokenStore interface {
	SaveToken(ctx context.Context, token, userID string, expire time.Duration) error
	// FindToken returns the id of the token's user, or errTokenNotFound.
	FindToken(ctx context.Context, token string) (string, error)
}

type api struct {
	config   configuration
	users    userFinder
	settings settingsReader
	tokens   tokenStore
}

func newAPI(
	config configuration, users userFinder, settings settingsReader, tokens tokenStore,
) http.Handler {
	a := &api{config: config, users: users, settings: settings, tokens: tokens}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", a.root)
	mux.HandleFunc("POST /token", a.login)
	mux.HandleFunc("OPTIONS /token", noContent)
	mux.HandleFunc("POST /introspect", a.introspect)
	mux.HandleFunc("/{$}", httpapi.MethodNotAllowed("GET, HEAD"))
	mux.HandleFunc("/token", httpapi.MethodNotAllowed("OPTIONS, POST"))
	mux.HandleFunc("/introspect", httpapi.MethodNotAllowed("POST"))
	mux.HandleFunc("/", httpapi.NotFound)
	handler := httpapi.StripRootPath(config.rootPath, metrics.Instrument(mux))
	return httpapi.CORS(corsPolicy, httpapi.WithTimeout(requestTimeout, handler))
}

func (a *api) root(w http.ResponseWriter, _ *http.Request) {
	httpapi.WriteJSON(w, http.StatusOK, struct {
		Version  string `json:"version"`
		RootPath string `json:"root_path"`
	}{a.config.version, a.config.rootPath})
}

func (a *api) login(w http.ResponseWriter, r *http.Request) {
	if problem := httpapi.ParseForm(w, r, maxBodyBytes); problem != nil {
		logins.WithLabelValues("unreadable").Inc()
		writeError(w, problem.Status, problem.Message)
		return
	}
	if invalid := validateLogin(r); invalid != nil {
		logins.WithLabelValues("invalid").Inc()
		httpapi.WriteInvalid(w, invalid...)
		return
	}

	username := r.PostForm.Get("username")
	token, err := a.authenticate(r.Context(), username, r.PostForm.Get("password"))
	countLogin(err)
	if errors.Is(err, errInvalidCredentials) {
		slog.Info("Login rejected", "username", username)
		writeError(w, http.StatusUnauthorized, "Invalid credentials.")
		return
	}
	if err != nil {
		slog.Error("Login failed", "username", username, "error", err)
		writeError(w, http.StatusInternalServerError, "Internal server error.")
		return
	}
	slog.Info("User logged in", "username", username)
	httpapi.WriteJSON(w, http.StatusOK, map[string]string{"access_token": token, "token_type": "bearer"})
}

// authenticate returns a new token, or errInvalidCredentials. It does not tell the caller
// whether the username or the password was wrong.
func (a *api) authenticate(ctx context.Context, username, password string) (string, error) {
	user, err := a.users.GetUser(ctx, username)
	if errors.Is(err, errUserNotFound) {
		return "", errUnknownUser
	}
	if err != nil {
		return "", loginError{"find_user", err}
	}
	if len(password) > maxPasswordBytes {
		return "", errInvalidCredentials
	}
	start := time.Now()
	err = bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password))
	passwordCheckDuration.Observe(time.Since(start).Seconds())
	if err != nil {
		if !errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
			slog.Error("The stored password hash is unusable", "username", username)
			return "", errUnusableHash
		}
		return "", errInvalidCredentials
	}
	// Read at every login, so that a change needs no restart here.
	expire, err := a.settings.TokenExpire(ctx)
	if err != nil {
		return "", loginError{"read_settings", err}
	}
	token, err := createToken(user, a.config.hashingKey)
	if err != nil {
		return "", loginError{"sign_token", err}
	}
	err = a.tokens.SaveToken(ctx, token, strconv.FormatInt(user.ID, 10), expire)
	if err != nil {
		return "", loginError{"save_token", err}
	}
	tokenLifetime.Set(expire.Seconds())
	return token, nil
}

// introspect returns the user id as a string, as the Python version did.
func (a *api) introspect(w http.ResponseWriter, r *http.Request) {
	scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if !strings.EqualFold(scheme, "bearer") {
		introspections.WithLabelValues("missing").Inc()
		w.Header().Set("WWW-Authenticate", "Bearer")
		httpapi.WriteJSON(w, http.StatusUnauthorized, map[string]string{"detail": "Not authenticated"})
		return
	}

	token = strings.TrimSpace(token)
	userID, err := a.tokens.FindToken(r.Context(), token)
	if errors.Is(err, errTokenNotFound) || err == nil && userID == "" {
		introspections.WithLabelValues("not_found").Inc()
		writeInactive(w, "Token not found.")
		return
	}
	if err != nil {
		introspections.WithLabelValues("error").Inc()
		slog.Error("Looking up a token failed", "error", err)
		httpapi.WriteJSON(w, http.StatusInternalServerError, map[string]string{"message": "Cache error."})
		return
	}
	if err := verifyToken(token, a.config.hashingKey); err != nil {
		introspections.WithLabelValues("bad_signature").Inc()
		slog.Warn("A stored token failed verification", "user_id", userID)
		writeInactive(w, "Token is invalid.")
		return
	}
	introspections.WithLabelValues("active").Inc()
	httpapi.WriteJSON(w, http.StatusOK, struct {
		Active bool   `json:"active"`
		ID     string `json:"id"`
	}{true, userID})
}

func writeInactive(w http.ResponseWriter, message string) {
	httpapi.WriteJSON(w, http.StatusUnauthorized, struct {
		Active  bool   `json:"active"`
		Message string `json:"message"`
	}{false, message})
}

// validateLogin checks the OAuth2 password form. It reads PostForm, which leaves out the query
// string, so credentials are never accepted from the URL.
func validateLogin(r *http.Request) []httpapi.InvalidField {
	var invalid []httpapi.InvalidField
	if grant := r.PostForm.Get("grant_type"); grant != "" && grant != "password" {
		invalid = append(invalid, httpapi.InvalidField{
			Type:  "string_pattern_mismatch",
			Loc:   []string{"body", "grant_type"},
			Msg:   "String should match pattern '^password$'",
			Input: grant,
		})
	}
	for _, name := range []string{"username", "password"} {
		if r.PostForm.Get(name) == "" {
			invalid = append(invalid, httpapi.MissingField("body", name))
		}
	}
	return invalid
}

func noContent(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func writeError(w http.ResponseWriter, status int, message string) {
	httpapi.WriteJSON(w, status, map[string]string{"status": "error", "message": message})
}
