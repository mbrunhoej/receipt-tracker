package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"golang.org/x/crypto/bcrypt"

	"common/httpapi"
	"common/metrics"
	"common/ratelimit"
	"common/servicekey"
	"user-manager/src/db"
)

const (
	bcryptCost   = 12
	maxBodyBytes = 64 << 10
	// requestTimeout must stay below the server's WriteTimeout, or the client gets no response.
	requestTimeout = 10 * time.Second

	registrationWindow      = time.Hour
	registrationsPerAddress = 10
	// maxHashes registrations run at a time, because each keeps a processor busy for a while.
	maxHashes = 2
	hashWait  = 3 * time.Second
)

var corsPolicy = httpapi.CORSPolicy{
	Origins: []string{"http://api.receipt-tracker.lan"},
	Methods: "GET, HEAD, OPTIONS, POST",
}

// userStore is the part of db.Store the API needs, so that tests can replace the database.
type userStore interface {
	CountUsers(ctx context.Context) (int64, error)
	InsertUser(ctx context.Context, username, passwordHash string) error
	GetUser(ctx context.Context, username string) (db.User, error)
}

// accountLimit is implemented by systemAccountLimit.
type accountLimit interface {
	// MaxAccounts returns how many accounts there may be. With 0, nobody can register.
	MaxAccounts(ctx context.Context) (int64, error)
}

type api struct {
	config configuration
	store  userStore
	limit  accountLimit

	byAddress *ratelimit.Limiter
	hashes    ratelimit.Gate
}

func newAPI(config configuration, store userStore, limit accountLimit) http.Handler {
	a := &api{
		config: config, store: store, limit: limit,
		byAddress: ratelimit.New(registrationsPerAddress, registrationWindow),
		hashes:    ratelimit.NewGate(maxHashes),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", a.root)
	mux.HandleFunc("POST /user", a.createUser)
	mux.HandleFunc("GET /user/{user}", servicekey.Require(config.serviceKey, writeError, a.getUser))
	mux.HandleFunc("/{$}", httpapi.MethodNotAllowed("GET, HEAD"))
	mux.HandleFunc("/user", httpapi.MethodNotAllowed("POST"))
	mux.HandleFunc("/user/{user}", httpapi.MethodNotAllowed("GET, HEAD"))
	mux.HandleFunc("/", httpapi.NotFound)
	handler := httpapi.StripRootPath(config.rootPath, metrics.Instrument(mux))
	return httpapi.CORS(corsPolicy, httpapi.WithTimeout(requestTimeout, handler))
}

// root asks the database for something, so that it only answers if that works. It does not tell the
// result, because anyone can call it.
func (a *api) root(w http.ResponseWriter, r *http.Request) {
	_, err := a.store.CountUsers(r.Context())
	if err != nil {
		internalError(w, "Counting users failed", err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, struct {
		Version  string `json:"version"`
		RootPath string `json:"root_path"`
	}{a.config.version, a.config.rootPath})
}

func (a *api) createUser(w http.ResponseWriter, r *http.Request) {
	if problem := httpapi.ParseForm(w, r, maxBodyBytes); problem != nil {
		countRegistration("unreadable")
		writeError(w, problem.Status, problem.Message)
		return
	}

	// PostForm leaves out the query string, so credentials are never accepted from the URL.
	username, password := r.PostForm.Get("username"), r.PostForm.Get("password")
	var missing []httpapi.InvalidField
	if username == "" {
		missing = append(missing, httpapi.MissingField("body", "username"))
	}
	if password == "" {
		missing = append(missing, httpapi.MissingField("body", "password"))
	}
	if missing != nil {
		countRegistration("missing_field")
		httpapi.WriteInvalid(w, missing...)
		return
	}

	if err := validateUsername(username); err != nil {
		countRegistration("invalid_username")
		rejectedCredentials.WithLabelValues(ruleLabel(err)).Inc()
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validatePassword(password); err != nil {
		countRegistration("invalid_password")
		rejectedCredentials.WithLabelValues(ruleLabel(err)).Inc()
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// Not earlier, so that correcting a mistake costs nothing. A taken username does count, or this
	// would be a quick way to find out which exist.
	address := httpapi.ClientIP(r, a.config.trustedProxies)
	if wait, ok := a.byAddress.Take(address); !ok {
		countRegistration("rate_limited")
		slog.Warn("Too many registrations", "address", address)
		ratelimit.SetRetryAfter(w, wait)
		writeError(w, http.StatusTooManyRequests, "Too many attempts. Try again later.")
		return
	}
	// Kept until the account is stored, so that few can pass the check for the last place together.
	if err := a.hashes.EnterWithin(r.Context(), hashWait); err != nil {
		countRegistration("busy")
		ratelimit.SetRetryAfter(w, hashWait)
		writeError(w, http.StatusServiceUnavailable, "The server is busy. Try again in a moment.")
		return
	}
	defer a.hashes.Leave()
	open, err := a.hasRoom(r.Context())
	if err != nil {
		countRegistration("error")
		internalError(w, "Checking the number of accounts failed", err)
		return
	}
	if !open {
		countRegistration("closed")
		writeError(w, http.StatusForbidden, "Registration is closed.")
		return
	}
	hash, err := hashPassword(password)
	if err != nil {
		countRegistration("error")
		internalError(w, "Hashing a password failed", err)
		return
	}
	err = a.store.InsertUser(r.Context(), username, hash)
	if errors.Is(err, db.ErrUserExists) {
		countRegistration("username_taken")
		writeError(w, http.StatusBadRequest, "400: Username already exists.")
		return
	}
	if err != nil {
		countRegistration("error")
		internalError(w, "Inserting a user failed", err)
		return
	}
	countRegistration("success")
	slog.Info("User created", "username", username)
	httpapi.WriteJSON(w, http.StatusOK, map[string]string{"result": "success"})
}

// hasRoom says whether there may be another account. The limit can be exceeded by one, or more with
// several replicas, because maxHashes registrations run at a time.
func (a *api) hasRoom(ctx context.Context) (bool, error) {
	allowed, err := a.limit.MaxAccounts(ctx)
	if err != nil {
		return false, err
	}
	count, err := a.store.CountUsers(ctx)
	return count < allowed, err
}

func hashPassword(password string) (string, error) {
	start := time.Now()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	hashDuration.Observe(time.Since(start).Seconds())
	return string(hash), err
}

// getUser is only for other services, which need the service key. It returns the
// password hash because authorization-server checks passwords with it. Never log the response.
func (a *api) getUser(w http.ResponseWriter, r *http.Request) {
	username := r.PathValue("user")
	user, err := a.store.GetUser(r.Context(), username)
	if errors.Is(err, db.ErrUserNotFound) {
		lookups.WithLabelValues("not_found").Inc()
		writeError(w, http.StatusNotFound, "User "+username+" not found.")
		return
	}
	if err != nil {
		lookups.WithLabelValues("error").Inc()
		internalError(w, "Looking up a user failed", err)
		return
	}
	lookups.WithLabelValues("found").Inc()
	httpapi.WriteJSON(w, http.StatusOK, struct {
		ID           int32  `json:"id"`
		Username     string `json:"username"`
		PasswordHash string `json:"password_hash"`
	}{user.ID, user.Username, user.PasswordHash})
}

// internalError logs the cause and keeps it out of the response.
func internalError(w http.ResponseWriter, message string, err error) {
	slog.Error(message, "error", err)
	writeError(w, http.StatusInternalServerError, "Internal server error.")
}

func writeError(w http.ResponseWriter, status int, message string) {
	httpapi.WriteJSON(w, status, map[string]string{"error": message})
}
