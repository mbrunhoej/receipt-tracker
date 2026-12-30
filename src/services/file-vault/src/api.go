package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"common/authentication"
	"common/httpapi"
	"common/metrics"
	"common/ratelimit"
	"file-vault/src/db"
)

const (
	// Uploads are held in memory, so this also limits what one request can use.
	maxUploadBytes = 50 << 20
	// maxUploads is how many are held at a time.
	maxUploads = 4
	// uploadWait is how long an upload waits for its turn. It must stay well below the server's
	// ReadTimeout, which has already started.
	uploadWait   = 20 * time.Second
	maxFormBytes = 64 << 10
	// maxNameLength is in characters, for uploading and renaming. receipt-manager has the same.
	maxNameLength = 255
	// requestTimeout must stay above the server's ReadTimeout, so that a slow upload can still be
	// stored, and below its WriteTimeout, or the client gets no response.
	requestTimeout = 2 * time.Minute
)

var corsPolicy = httpapi.CORSPolicy{
	Origins: []string{"https://receipt-tracker.lan"},
	Methods: "DELETE, GET, HEAD, OPTIONS, PATCH, POST",
}

// fileStore is the part of db.Store the API needs, so that tests can replace the database.
type fileStore interface {
	GetFile(ctx context.Context, ownerID, id int32) (db.File, error)
	GetFiles(ctx context.Context, ownerID int32) ([]db.File, error)
	// GetUsage returns how much of their quota the owner has used, in bytes.
	GetUsage(ctx context.Context, ownerID int32) (int64, error)
	InsertFile(ctx context.Context, file db.File) (int32, error)
	// RenameFile returns db.ErrFileNotFound if the owner has no such file.
	RenameFile(ctx context.Context, ownerID, id int32, name string) error
	DeleteFile(ctx context.Context, ownerID, id int32) error
}

// contentStore is the part of objectStorage the API needs, so that tests can replace it.
type contentStore interface {
	Upload(ctx context.Context, name string, content []byte) error
	Download(ctx context.Context, name string) (io.ReadCloser, int64, error)
	Delete(ctx context.Context, name string) error
}

// quotaReader is implemented by systemQuota.
type quotaReader interface {
	// StorageQuota returns how many bytes each user may store.
	StorageQuota(ctx context.Context) (int64, error)
}

type api struct {
	config  configuration
	files   fileStore
	content contentStore
	tokens  authentication.TokenValidator
	quota   quotaReader

	turns   *turns
	uploads ratelimit.Gate
}

func newAPI(
	config configuration, files fileStore, content contentStore, tokens authentication.TokenValidator,
	quota quotaReader,
) http.Handler {
	a := &api{
		config: config, files: files, content: measuredStorage{content}, tokens: tokens, quota: quota,
		turns: newTurns(), uploads: ratelimit.NewGate(maxUploads),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", a.root)
	mux.HandleFunc("GET /file", a.authenticated(a.getFile))
	mux.HandleFunc("POST /file", a.authenticated(a.postFile))
	mux.HandleFunc("PATCH /file", a.authenticated(a.renameFile))
	mux.HandleFunc("DELETE /file", a.authenticated(a.deleteFile))
	mux.HandleFunc("GET /file/data", a.authenticated(a.getFileData))
	mux.HandleFunc("GET /files/data/all", a.authenticated(a.getAllFileData))
	mux.HandleFunc("/{$}", httpapi.MethodNotAllowed("GET, HEAD"))
	mux.HandleFunc("/file", httpapi.MethodNotAllowed("DELETE, GET, HEAD, PATCH, POST"))
	mux.HandleFunc("/file/data", httpapi.MethodNotAllowed("GET, HEAD"))
	mux.HandleFunc("/files/data/all", httpapi.MethodNotAllowed("GET, HEAD"))
	mux.HandleFunc("/", httpapi.NotFound)
	handler := httpapi.StripRootPath(config.rootPath, metrics.Instrument(mux))
	return httpapi.CORS(corsPolicy, httpapi.WithTimeout(requestTimeout, handler))
}

// authenticated validates the bearer token and passes the id of its user to the handler. It runs
// before the handler reads the body, so that only users can make the service hold an upload.
func (a *api) authenticated(
	next func(w http.ResponseWriter, r *http.Request, ownerID int32),
) http.HandlerFunc {
	return authentication.Require(a.tokens, writeError,
		func(w http.ResponseWriter, r *http.Request, userID string) {
			ownerID, err := strconv.ParseInt(userID, 10, 32)
			if err != nil {
				internalError(w, "The token's user id is not an integer", err)
				return
			}
			next(w, r, int32(ownerID))
		})
}

func (a *api) root(w http.ResponseWriter, _ *http.Request) {
	httpapi.WriteJSON(w, http.StatusOK, map[string]string{
		"version":   a.config.version,
		"root_path": a.config.rootPath,
	})
}

func (a *api) getFile(w http.ResponseWriter, r *http.Request, ownerID int32) {
	file, ok := a.lookUp(w, r, ownerID, http.StatusNotFound)
	if !ok {
		return
	}
	content, size, err := a.content.Download(r.Context(), file.UUID)
	if err != nil {
		downloads.WithLabelValues("error").Inc()
		internalError(w, "Downloading a file failed", err, "id", file.ID, "uuid", file.UUID)
		return
	}
	defer content.Close()

	httpapi.KeepPrivate(w)
	header := w.Header()
	header.Set("Content-Type", defaultContentType)
	// FormatMediaType quotes or encodes the name, which is whatever the uploader chose.
	header.Set("Content-Disposition",
		mime.FormatMediaType("attachment", map[string]string{"filename": file.Name}))
	header.Set("Content-Length", strconv.FormatInt(size, 10))
	if r.Method == http.MethodHead {
		return
	}
	// The status is already sent. A short body breaks the connection, so the client notices.
	sent, err := io.Copy(w, content)
	downloadBytes.Add(float64(sent))
	if err != nil {
		downloads.WithLabelValues("interrupted").Inc()
		slog.Error("Sending a file failed", "error", err, "id", file.ID, "uuid", file.UUID)
		return
	}
	downloads.WithLabelValues("sent").Inc()
}

func (a *api) getFileData(w http.ResponseWriter, r *http.Request, ownerID int32) {
	if file, ok := a.lookUp(w, r, ownerID, http.StatusNotFound); ok {
		httpapi.WriteJSON(w, http.StatusOK, newFileData(file))
	}
}

func (a *api) getAllFileData(w http.ResponseWriter, r *http.Request, ownerID int32) {
	files, err := a.files.GetFiles(r.Context(), ownerID)
	if err != nil {
		internalError(w, "Listing files failed", err)
		return
	}
	data := make([]fileData, 0, len(files))
	for _, file := range files {
		data = append(data, newFileData(file))
	}
	httpapi.WriteJSON(w, http.StatusOK, data)
}

func (a *api) postFile(w http.ResponseWriter, r *http.Request, ownerID int32) {
	// Nothing of the body is read before it is the upload's turn.
	leave, err := a.waitForTurn(r.Context(), ownerID)
	if err != nil {
		uploads.WithLabelValues("busy").Inc()
		ratelimit.SetRetryAfter(w, uploadWait)
		writeError(w, http.StatusServiceUnavailable, "The server is busy. Try again in a moment.")
		return
	}
	defer leave()
	uploadsInProgress.Inc()
	defer uploadsInProgress.Dec()
	httpapi.LimitBody(w, r, maxUploadBytes)
	content, err := readUpload(r)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			uploads.WithLabelValues("too_large").Inc()
			writeError(w, http.StatusRequestEntityTooLarge, "File is too large.")
			return
		}
		uploads.WithLabelValues("unreadable").Inc()
		httpapi.WriteJSON(w, http.StatusBadRequest,
			map[string]string{"detail": "There was an error parsing the body"})
		return
	}

	query := r.URL.Query()
	var invalid []httpapi.InvalidField
	if !query.Has("name") {
		invalid = append(invalid, httpapi.MissingField("query", "name"))
	}
	name := httpapi.LastValue(query, "name")
	if content == nil {
		invalid = append(invalid, httpapi.MissingField("body", "file_obj"))
	}
	if invalid != nil {
		uploads.WithLabelValues("invalid").Inc()
		httpapi.WriteInvalid(w, invalid...)
		return
	}
	// Postgres cannot store either of these. Find out before the content is stored.
	if strings.ContainsRune(name, 0) {
		uploads.WithLabelValues("invalid").Inc()
		writeError(w, http.StatusBadRequest, "File name must not contain a null character.")
		return
	}
	name = strings.ToValidUTF8(name, "\uFFFD")
	if utf8.RuneCountInString(name) > maxNameLength {
		uploads.WithLabelValues("invalid").Inc()
		writeError(w, http.StatusBadRequest,
			fmt.Sprintf("File name must not be longer than %d characters.", maxNameLength))
		return
	}
	fileType, ok := detectType(content)
	if !ok {
		uploads.WithLabelValues("unsupported_type").Inc()
		writeError(w, http.StatusUnsupportedMediaType, "Only pictures and PDF files can be stored.")
		return
	}
	free, err := a.freeSpace(r.Context(), ownerID)
	if err != nil {
		uploads.WithLabelValues("error").Inc()
		internalError(w, "Reading how much a user may store failed", err)
		return
	}
	if db.CountedSize(int64(len(content))) > free {
		refuseOverQuota(w)
		return
	}

	file := db.File{
		OwnerID: ownerID,
		Name:    name,
		Size:    int32(len(content)), // maxUploadBytes keeps it in range.
		UUID:    newUUID(),
		Type:    fileType,
	}
	// A client that disconnects must not stop this halfway: the object would stay behind without
	// metadata, and so without counting towards the quota.
	ctx, cancel := uncancelled(r.Context())
	defer cancel()
	if err := a.content.Upload(ctx, file.UUID, content); err != nil {
		uploads.WithLabelValues("error").Inc()
		internalError(w, "Uploading a file failed", err, "uuid", file.UUID)
		return
	}
	// If this fails, the object stays behind. Removing it is not safe: the row may have been
	// stored even though the answer was lost, and would then point to nothing.
	id, err := a.files.InsertFile(ctx, file)
	if err != nil {
		uploads.WithLabelValues("error").Inc()
		inconsistencies.WithLabelValues("orphaned_object").Inc()
		internalError(w, "Inserting file metadata failed, leaving its object", err, "uuid", file.UUID)
		return
	}
	uploads.WithLabelValues("stored").Inc()
	uploadSize.WithLabelValues(fileType).Observe(float64(file.Size))
	slog.Info("File stored", "id", id, "uuid", file.UUID, "size", file.Size)
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"result": "success", "id": id})
}

// uncancelled returns a context that ends at the deadline of the given one, but not before.
func uncancelled(ctx context.Context) (context.Context, context.CancelFunc) {
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(requestTimeout)
	}
	return context.WithDeadline(context.WithoutCancel(ctx), deadline)
}

// waitForTurn returns a function to call when the upload is done.
func (a *api) waitForTurn(ctx context.Context, ownerID int32) (leave func(), err error) {
	ctx, cancel := context.WithTimeout(ctx, uploadWait)
	defer cancel()
	if err := a.turns.enter(ctx, ownerID); err != nil {
		return nil, err
	}
	if err := a.uploads.Enter(ctx); err != nil {
		a.turns.leave(ownerID)
		return nil, err
	}
	return func() {
		a.uploads.Leave()
		a.turns.leave(ownerID)
	}, nil
}

// freeSpace returns how many bytes the user may still store. It is negative if the quota was
// lowered below what they have.
func (a *api) freeSpace(ctx context.Context, ownerID int32) (int64, error) {
	quota, err := a.quota.StorageQuota(ctx)
	if err != nil {
		return 0, err
	}
	used, err := a.files.GetUsage(ctx, ownerID)
	return quota - used, err
}

func refuseOverQuota(w http.ResponseWriter) {
	uploads.WithLabelValues("over_quota").Inc()
	writeError(w, http.StatusRequestEntityTooLarge, "Your storage is full.")
}

func (a *api) renameFile(w http.ResponseWriter, r *http.Request, ownerID int32) {
	id, problem := parseID(r.URL.Query(), "id")
	if problem != nil {
		httpapi.WriteInvalid(w, *problem)
		return
	}
	if problem := httpapi.ParseForm(w, r, maxFormBytes); problem != nil {
		writeError(w, problem.Status, problem.Message)
		return
	}
	name := strings.TrimSpace(httpapi.LastValue(r.PostForm, "name"))
	switch {
	case name == "":
		httpapi.WriteInvalid(w, httpapi.MissingField("body", "name"))
		return
	case !utf8.ValidString(name) || strings.ContainsRune(name, 0):
		writeError(w, http.StatusBadRequest, "File name contains characters that cannot be stored.")
		return
	case utf8.RuneCountInString(name) > maxNameLength:
		writeError(w, http.StatusBadRequest,
			fmt.Sprintf("File name must not be longer than %d characters.", maxNameLength))
		return
	}
	err := a.files.RenameFile(r.Context(), ownerID, id, name)
	if errors.Is(err, db.ErrFileNotFound) {
		writeError(w, http.StatusNotFound, fmt.Sprintf("File with id %d not found.", id))
		return
	}
	if err != nil {
		internalError(w, "Renaming a file failed", err, "id", id)
		return
	}
	renames.Inc()
	slog.Info("File renamed", "id", id)
	httpapi.WriteJSON(w, http.StatusOK, map[string]string{"result": "success"})
}

func (a *api) deleteFile(w http.ResponseWriter, r *http.Request, ownerID int32) {
	// Clients have always been sent 200 when there is no such file.
	file, ok := a.lookUp(w, r, ownerID, http.StatusOK)
	if !ok {
		return
	}
	// The object goes first: if a step fails, the metadata is still there to try again with.
	if err := a.content.Delete(r.Context(), file.UUID); err != nil {
		internalError(w, "Deleting a file failed", err, "id", file.ID, "uuid", file.UUID)
		return
	}
	if err := a.files.DeleteFile(r.Context(), ownerID, file.ID); err != nil {
		inconsistencies.WithLabelValues("missing_object").Inc()
		internalError(w, "Deleting file metadata failed", err, "id", file.ID, "uuid", file.UUID)
		return
	}
	deletions.Inc()
	slog.Info("File deleted", "id", file.ID, "uuid", file.UUID)
	httpapi.WriteJSON(w, http.StatusOK,
		map[string]string{"result": "success", "message": "File deleted successfully"})
}

// lookUp finds the owner's file that the id parameter names. Another user's file is treated as one
// that does not exist. If it cannot, it writes the response and
// returns false.
func (a *api) lookUp(
	w http.ResponseWriter, r *http.Request, ownerID int32, missingStatus int,
) (db.File, bool) {
	id, problem := parseID(r.URL.Query(), "id")
	if problem != nil {
		httpapi.WriteInvalid(w, *problem)
		return db.File{}, false
	}
	file, err := a.files.GetFile(r.Context(), ownerID, id)
	if errors.Is(err, db.ErrFileNotFound) {
		writeError(w, missingStatus, fmt.Sprintf("File with id %d not found.", id))
		return db.File{}, false
	}
	if err != nil {
		internalError(w, "Looking up a file failed", err, "id", id)
		return db.File{}, false
	}
	return file, true
}

// readUpload returns the content of the file_obj part, or nil if there is none. It reads the
// parts itself because ParseMultipartForm writes large files to a temporary folder, which the
// container image does not have.
func readUpload(r *http.Request) ([]byte, error) {
	reader, err := r.MultipartReader()
	if errors.Is(err, http.ErrNotMultipart) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var content []byte
	for {
		// NextRawPart leaves the bytes as they were sent.
		part, err := reader.NextRawPart()
		if errors.Is(err, io.EOF) {
			return content, nil
		}
		if err != nil {
			return nil, err
		}
		if part.FormName() != "file_obj" {
			continue
		}
		if content, err = io.ReadAll(part); err != nil {
			return nil, err
		}
		// This is what a browser sends when no file was selected.
		if len(content) == 0 && part.FileName() == "" {
			content = nil
		}
	}
}

// fileData is the metadata as clients see it.
type fileData struct {
	ID        int32   `json:"id"`
	OwnerID   int32   `json:"owner_id"`
	Name      string  `json:"name"`
	Size      int32   `json:"size"`
	UUID      string  `json:"uuid"`
	Type      string  `json:"type"`
	CreatedAt *string `json:"created_at"`
}

func newFileData(file db.File) fileData {
	data := fileData{
		ID:      file.ID,
		OwnerID: file.OwnerID,
		Name:    file.Name,
		Size:    file.Size,
		UUID:    file.UUID,
		Type:    file.Type,
	}
	if file.CreatedAt != nil {
		// As in Pydantic: six decimals, or none for a whole second.
		layout := "2006-01-02T15:04:05.000000Z07:00"
		if file.CreatedAt.Nanosecond() == 0 {
			layout = time.RFC3339
		}
		createdAt := file.CreatedAt.UTC().Format(layout)
		data.CreatedAt = &createdAt
	}
	return data
}

// newUUID returns a random (version 4) UUID.
func newUUID() string {
	var b [16]byte
	rand.Read(b[:]) // Never returns an error.
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// parseID reads a query parameter that is stored in a Postgres INTEGER.
func parseID(query url.Values, name string) (int32, *httpapi.InvalidField) {
	if !query.Has(name) {
		field := httpapi.MissingField("query", name)
		return 0, &field
	}
	value := httpapi.LastValue(query, name)
	// When out of range, ParseInt returns the nearest limit, so the sign is still right.
	id, err := strconv.ParseInt(strings.TrimSpace(value), 10, 32)
	field := httpapi.InvalidField{Loc: []string{"query", name}, Input: value}
	switch {
	case err == nil:
		return int32(id), nil
	case !errors.Is(err, strconv.ErrRange):
		field.Type = "int_parsing"
		field.Msg = "Input should be a valid integer, unable to parse string as an integer"
	case id > 0:
		field.Type = "less_than_equal"
		field.Msg = fmt.Sprintf("Input should be less than or equal to %d", math.MaxInt32)
	default:
		field.Type = "greater_than_equal"
		field.Msg = fmt.Sprintf("Input should be greater than or equal to %d", math.MinInt32)
	}
	return 0, &field
}

// internalError logs the cause and keeps it out of the response.
func internalError(w http.ResponseWriter, message string, err error, details ...any) {
	slog.Error(message, append([]any{"error", err}, details...)...)
	writeError(w, http.StatusInternalServerError, "Internal server error.")
}

func writeError(w http.ResponseWriter, status int, message string) {
	httpapi.WriteJSON(w, status, map[string]string{"result": "error", "message": message})
}
