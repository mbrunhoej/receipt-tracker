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
	"common/ratelimit"
)

const (
	maxBodyBytes = 64 << 10
	// maxPasswordBytes is the most bcrypt can hash. Go ignores what comes after it, which would
	// accept a longer password that only starts with the right one.
	maxPasswordBytes = 72
	// requestTimeout must stay below the server's WriteTimeout, or the client gets no response.
	requestTimeout = 10 * time.Second

	// Both limits apply to loginWindow. The one for an address counts every attempt and the one for
	// a username only those that fail. The first is lower, so that one address cannot use up the
	// attempts of somebody else's username and lock them out.
	loginWindow      = 15 * time.Minute
	loginsPerAddress = 30
	loginsPerUser    = 100
	// knownFor is how long an address stays known for a username after signing in with it last. A known one
	// can still sign in when others have used up the failures of that username.
	knownFor = 30 * 24 * time.Hour
	// maxPasswordChecks run at a time, because each keeps a processor busy for a while.
	maxPasswordChecks = 4
	passwordCheckWait = 3 * time.Second
	// decoyHash is of a random password nobody knows, with the cost user-manager uses.
	decoyHash = "$2a$12$.MuvdCijTNYlm4b4pTm50.fQ96C56zgNwjVXuHG5j9MrIcX5dcUTu"
)

var corsPolicy = httpapi.CORSPolicy{
	Origins: []string{"https://receipt-tracker.lan", "http://localhost:8003"},
	Methods: "GET, HEAD, OPTIONS, POST",
}

var (
	errUserNotFound       = errors.New("user not found")
	errTokenNotFound      = errors.New("token not found")
	errInvalidCredentials = errors.New("invalid credentials")
	errBusy               = errors.New("too many password checks at the same time")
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
	// DeleteToken does nothing if there is no such token.
	DeleteToken(ctx context.Context, token string) error
}

type api struct {
	config   configuration
	users    userFinder
	settings settingsReader
	tokens   tokenStore

	byAddress, byUsername *ratelimit.Limiter
	// known has the pairs of username and address that signed in lately.
	known          *ratelimit.Limiter
	passwordChecks ratelimit.Gate
}

func newAPI(
	config configuration, users userFinder, settings settingsReader, tokens tokenStore,
) http.Handler {
	a := &api{
		config: config, users: users, settings: settings, tokens: tokens,
		byAddress:      ratelimit.New(loginsPerAddress, loginWindow),
		byUsername:     ratelimit.New(loginsPerUser, loginWindow),
		known:          ratelimit.New(1, knownFor),
		passwordChecks: ratelimit.NewGate(maxPasswordChecks),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", a.root)
	mux.HandleFunc("POST /token", a.login)
	mux.HandleFunc("OPTIONS /token", noContent)
	mux.HandleFunc("POST /introspect", a.introspect)
	mux.HandleFunc("POST /logout", a.logout)
	mux.HandleFunc("/{$}", httpapi.MethodNotAllowed("GET, HEAD"))
	mux.HandleFunc("/token", httpapi.MethodNotAllowed("OPTIONS, POST"))
	mux.HandleFunc("/introspect", httpapi.MethodNotAllowed("POST"))
	mux.HandleFunc("/logout", httpapi.MethodNotAllowed("POST"))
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
	address := httpapi.ClientIP(r, a.config.trustedProxies)
	// An address has no spaces, so two pairs cannot give the same text.
	pair := address + " " + username
	wait, ok := a.byAddress.Take(address)
	counted := false
	// An address that is known for the username neither uses its failures nor is stopped by them. The
	// limit for the address still applies.
	if ok && !a.known.Used(pair) {
		wait, ok = a.byUsername.Take(username)
		counted = ok
	}
	// The answer is the same for usernames that do not exist.
	if !ok {
		logins.WithLabelValues("rate_limited").Inc()
		slog.Warn("Too many logins", "address", address)
		ratelimit.SetRetryAfter(w, wait)
		writeError(w, http.StatusTooManyRequests, "Too many attempts. Try again later.")
		return
	}
	token, err := a.authenticate(r.Context(), username, r.PostForm.Get("password"))
	countLogin(err)
	// Counted beforehand and given back here, so that simultaneous guesses cannot slip past.
	if counted && !errors.Is(err, errInvalidCredentials) {
		a.byUsername.Return(username)
	}
	if errors.Is(err, errInvalidCredentials) {
		slog.Info("Login rejected", "username", username, "address", address)
		writeError(w, http.StatusUnauthorized, "Invalid credentials.")
		return
	}
	if errors.Is(err, errBusy) {
		ratelimit.SetRetryAfter(w, passwordCheckWait)
		writeError(w, http.StatusServiceUnavailable, "The server is busy. Try again in a moment.")
		return
	}
	if err != nil {
		slog.Error("Login failed", "username", username, "error", err)
		writeError(w, http.StatusInternalServerError, "Internal server error.")
		return
	}
	a.known.Restart(pair)
	slog.Info("User logged in", "username", username)
	httpapi.WriteJSON(w, http.StatusOK, map[string]string{"access_token": token, "token_type": "bearer"})
}

// authenticate returns a new token, or errInvalidCredentials. It does not tell the caller
// whether the username or the password was wrong, and checks a password in every case, because the
// time it takes would tell.
func (a *api) authenticate(ctx context.Context, username, password string) (string, error) {
	user, err := a.users.GetUser(ctx, username)
	if errors.Is(err, errUserNotFound) {
		if err := a.checkPassword(ctx, decoyHash, password); errors.Is(err, errBusy) {
			return "", err
		}
		return "", errUnknownUser
	}
	if err != nil {
		return "", loginError{"find_user", err}
	}
	err = a.checkPassword(ctx, user.PasswordHash, password)
	if errors.Is(err, errBusy) {
		return "", err
	}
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

// checkPassword returns bcrypt.ErrMismatchedHashAndPassword if the password is wrong, and errBusy if
// it could not be checked in time.
func (a *api) checkPassword(ctx context.Context, hash, password string) error {
	if err := a.passwordChecks.EnterWithin(ctx, passwordCheckWait); err != nil {
		return errBusy
	}
	defer a.passwordChecks.Leave()
	start := time.Now()
	err := bcrypt.CompareHashAndPassword(
		[]byte(hash), []byte(password[:min(len(password), maxPasswordBytes)]))
	passwordCheckDuration.Observe(time.Since(start).Seconds())
	if err == nil && len(password) > maxPasswordBytes {
		return bcrypt.ErrMismatchedHashAndPassword
	}
	return err
}

// logout ends the token it is sent with. It answers the same if the token had already ended.
func (a *api) logout(w http.ResponseWriter, r *http.Request) {
	token := bearerToken(r)
	if token == "" {
		logouts.WithLabelValues("missing").Inc()
		w.Header().Set("WWW-Authenticate", "Bearer")
		httpapi.WriteJSON(w, http.StatusUnauthorized, map[string]string{"detail": "Not authenticated"})
		return
	}
	if err := a.tokens.DeleteToken(r.Context(), token); err != nil {
		logouts.WithLabelValues("error").Inc()
		slog.Error("Deleting a token failed", "error", err)
		writeError(w, http.StatusInternalServerError, "Internal server error.")
		return
	}
	logouts.WithLabelValues("success").Inc()
	httpapi.WriteJSON(w, http.StatusOK, map[string]string{"status": "success"})
}

// bearerToken returns "" if the request has none.
func bearerToken(r *http.Request) string {
	scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if !strings.EqualFold(scheme, "bearer") {
		return ""
	}
	return strings.TrimSpace(token)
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
