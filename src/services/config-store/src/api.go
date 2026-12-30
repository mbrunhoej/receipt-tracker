package main

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"common/authentication"
	"common/httpapi"
	"config-store/src/db"
)

const (
	maxBodyBytes = 64 << 10
	// requestTimeout must stay below the server's WriteTimeout, or the client gets no response, and
	// above IntrospectionTimeout.
	requestTimeout = 10 * time.Second
)

var corsPolicy = httpapi.CORSPolicy{
	Origins: []string{"https://receipt-tracker.lan"},
	Methods: "GET, HEAD, OPTIONS, PUT",
}

// settingsStore is the part of db.Store the API needs, so that tests can replace the database.
type settingsStore interface {
	SystemSettings(ctx context.Context) (db.Settings, error)
	// UserSettings returns only what the owner has saved.
	UserSettings(ctx context.Context, ownerID string) (db.Settings, error)
	SaveUserSettings(ctx context.Context, ownerID string, settings db.Settings) error
}

type api struct {
	config configuration
	store  settingsStore
}

func newAPI(
	config configuration, store settingsStore, tokens authentication.TokenValidator,
) http.Handler {
	a := &api{config: config, store: store}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", a.root)
	mux.HandleFunc("GET /system", a.getSystemSettings)
	mux.HandleFunc("GET /settings", authentication.Require(tokens, writeError, a.getUserSettings))
	mux.HandleFunc("PUT /settings", authentication.Require(tokens, writeError, a.putUserSettings))
	mux.HandleFunc("/{$}", httpapi.MethodNotAllowed("GET, HEAD"))
	mux.HandleFunc("/system", httpapi.MethodNotAllowed("GET, HEAD"))
	mux.HandleFunc("/settings", httpapi.MethodNotAllowed("GET, HEAD, PUT"))
	mux.HandleFunc("/", httpapi.NotFound)
	handler := httpapi.StripRootPath(config.rootPath, mux)
	return httpapi.CORS(corsPolicy, httpapi.WithTimeout(requestTimeout, handler))
}

func (a *api) root(w http.ResponseWriter, _ *http.Request) {
	httpapi.WriteJSON(w, http.StatusOK, struct {
		Version  string `json:"version"`
		RootPath string `json:"root_path"`
	}{a.config.version, a.config.rootPath})
}

// getSystemSettings needs no token, because authorization-server reads them to sign a user in.
func (a *api) getSystemSettings(w http.ResponseWriter, r *http.Request) {
	system, err := a.store.SystemSettings(r.Context())
	if err != nil {
		internalError(w, "Reading the system settings failed", err)
		return
	}
	writeSettings(w, systemSettings, system)
}

func (a *api) getUserSettings(w http.ResponseWriter, r *http.Request, userID string) {
	saved, err := a.store.UserSettings(r.Context(), userID)
	if err != nil {
		internalError(w, "Reading a user's settings failed", err)
		return
	}
	system, err := a.store.SystemSettings(r.Context())
	if err != nil {
		internalError(w, "Reading the system settings failed", err)
		return
	}
	writeSettings(w, userSettings, saved, system)
}

func (a *api) putUserSettings(w http.ResponseWriter, r *http.Request, userID string) {
	if problem := httpapi.ParseForm(w, r, maxBodyBytes); problem != nil {
		writeError(w, problem.Status, problem.Message)
		return
	}
	// PostForm leaves out the query string.
	settings, problems := parseForm(userSettings, r.PostForm)
	if problems != nil {
		httpapi.WriteInvalid(w, problems...)
		return
	}
	if err := a.store.SaveUserSettings(r.Context(), userID, settings); err != nil {
		internalError(w, "Saving a user's settings failed", err)
		return
	}
	slog.Info("Settings saved", "owner_id", userID)
	writeSettings(w, userSettings, settings)
}

// writeSettings answers with the given settings, each from the first source that has it.
func writeSettings(w http.ResponseWriter, settings []setting, sources ...db.Settings) {
	response, err := respond(settings, sources...)
	if err != nil {
		internalError(w, "A stored setting cannot be used", err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, response)
}

// internalError logs the cause and keeps it out of the response.
func internalError(w http.ResponseWriter, message string, err error) {
	slog.Error(message, "error", err)
	writeError(w, http.StatusInternalServerError, "Internal server error.")
}

func writeError(w http.ResponseWriter, status int, message string) {
	httpapi.WriteJSON(w, status, map[string]string{"error": message})
}
