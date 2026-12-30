package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"common/authentication"
	"common/httpapi"
	"common/metrics"
	"receipt-manager/src/db"
)

const (
	maxBodyBytes = 64 << 10
	// requestTimeout must stay below the server's WriteTimeout, or the client gets no response, and
	// above IntrospectionTimeout and fileVaultTimeout together.
	requestTimeout = 15 * time.Second
)

var corsPolicy = httpapi.CORSPolicy{
	Origins: []string{"https://receipt-tracker.lan"},
	Methods: "DELETE, GET, HEAD, OPTIONS, PATCH, POST, PUT",
}

// receiptStore is the part of db.Store the API needs, so that tests can replace the database.
type receiptStore interface {
	CountReceipts(ctx context.Context, ownerID string) (int64, error)
	ListReceipts(ctx context.Context, ownerID string, start, amount *int64) ([]db.Receipt, error)
	// InsertReceipt returns the new receipt's id, or db.ErrTooManyReceipts.
	InsertReceipt(ctx context.Context, receipt db.NewReceipt) (int32, error)
	// UpdateReceipt returns db.ErrReceiptNotFound if the owner has no such receipt.
	UpdateReceipt(ctx context.Context, id int32, receipt db.NewReceipt) error
	// AttachFile returns db.ErrReceiptNotFound if the owner has no such receipt, and
	// db.ErrTooManyFiles if it is full.
	AttachFile(ctx context.Context, ownerID string, receiptID int32, file db.File) error
	// IsFileShared says whether another receipt has the file too. It returns
	// db.ErrFileNotAttached if the owner has no such receipt with that file.
	IsFileShared(ctx context.Context, ownerID string, receiptID, fileID int32) (bool, error)
	// RenameFile renames the file on all of the owner's receipts.
	RenameFile(ctx context.Context, ownerID string, fileID int32, name string) error
	DetachFile(ctx context.Context, ownerID string, receiptID, fileID int32) error
}

// userFiles is implemented by fileVault.
type userFiles interface {
	// findFile returns the metadata of one of the token's user's files, or errFileNotFound.
	findFile(ctx context.Context, token string, id int32) (db.File, error)
	// renameFile renames one of the token's user's files. It returns errFileNotFound if there is
	// none.
	renameFile(ctx context.Context, token string, id int32, name string) error
	// deleteFile deletes one of the token's user's files. A file that does not exist is not an
	// error.
	deleteFile(ctx context.Context, token string, id int32) error
}

type api struct {
	config configuration
	store  receiptStore
	tokens authentication.TokenValidator
	files  userFiles
}

func newAPI(
	config configuration, store receiptStore, tokens authentication.TokenValidator, files userFiles,
) http.Handler {
	a := &api{config: config, store: store, tokens: tokens, files: files}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", a.root)
	mux.HandleFunc("GET /receipt/count", a.authenticated(a.countReceipts))
	mux.HandleFunc("GET /receipts", a.authenticated(a.listReceipts))
	mux.HandleFunc("GET /receipt/{id}", a.authenticated(a.getReceipt))
	mux.HandleFunc("POST /receipt", a.authenticated(a.createReceipt))
	mux.HandleFunc("PUT /receipt/{id}", a.authenticated(a.updateReceipt))
	mux.HandleFunc("POST /receipt/{id}/files", a.authenticated(a.attachFile))
	mux.HandleFunc("PATCH /receipt/{id}/files/{file_id}", a.authenticated(a.renameFile))
	mux.HandleFunc("DELETE /receipt/{id}/files/{file_id}", a.authenticated(a.removeFile))
	mux.HandleFunc("/{$}", httpapi.MethodNotAllowed("GET, HEAD"))
	// By method, because a pattern for all of them would conflict with PUT /receipt/{id}.
	for _, method := range []string{"DELETE", "PATCH", "POST", "PUT"} {
		mux.HandleFunc(method+" /receipt/count", httpapi.MethodNotAllowed("GET, HEAD"))
	}
	mux.HandleFunc("/receipts", httpapi.MethodNotAllowed("GET, HEAD"))
	mux.HandleFunc("/receipt/{id}", httpapi.MethodNotAllowed("GET, HEAD, PUT"))
	mux.HandleFunc("/receipt/{id}/files", httpapi.MethodNotAllowed("POST"))
	mux.HandleFunc("/receipt/{id}/files/{file_id}", httpapi.MethodNotAllowed("DELETE, PATCH"))
	mux.HandleFunc("/receipt", httpapi.MethodNotAllowed("POST"))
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

func (a *api) countReceipts(w http.ResponseWriter, r *http.Request, userID string) {
	count, err := a.store.CountReceipts(r.Context(), userID)
	if err != nil {
		internalError(w, "Counting receipts failed", err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, struct {
		Status string `json:"status"`
		Count  int64  `json:"count"`
	}{"success", count})
}

type fileResponse struct {
	ID   int32  `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
	Size int32  `json:"size"`
}

type receiptResponse struct {
	ID                         int32          `json:"id"`
	OwnerID                    string         `json:"owner_id"`
	Name                       string         `json:"name"`
	RightOfComplaintExpiration *string        `json:"rightOfComplaintExpiration"`
	WarrantyExpiration         *string        `json:"warrantyExpiration"`
	PurchaseDate               *string        `json:"purchaseDate"`
	Identifier                 *string        `json:"identifier"`
	Shop                       *string        `json:"shop"`
	CreatedAt                  *string        `json:"created_at"`
	UpdatedAt                  *string        `json:"updated_at"`
	Files                      []fileResponse `json:"files"`
}

func (a *api) listReceipts(w http.ResponseWriter, r *http.Request, userID string) {
	start, amount, problems := parsePaging(r.URL.Query())
	if problems != nil {
		httpapi.WriteInvalid(w, problems...)
		return
	}
	receipts, err := a.store.ListReceipts(r.Context(), userID, start, amount)
	if err != nil {
		internalError(w, "Listing receipts failed", err)
		return
	}
	listSize.Observe(float64(len(receipts)))
	// Not nil, because that would be written as null instead of [].
	responses := make([]receiptResponse, 0, len(receipts))
	for _, receipt := range receipts {
		files := make([]fileResponse, 0, len(receipt.Files))
		for _, file := range receipt.Files {
			files = append(files, fileResponse(file))
		}
		responses = append(responses, receiptResponse{
			ID:                         receipt.ID,
			OwnerID:                    receipt.OwnerID,
			Name:                       receipt.Name,
			RightOfComplaintExpiration: formatDate(receipt.RightOfComplaintExpiration),
			WarrantyExpiration:         formatDate(receipt.WarrantyExpiration),
			PurchaseDate:               formatDate(receipt.PurchaseDate),
			Identifier:                 receipt.Identifier,
			Shop:                       receipt.Shop,
			CreatedAt:                  formatDate(receipt.CreatedAt),
			UpdatedAt:                  formatDate(receipt.UpdatedAt),
			Files:                      files,
		})
	}
	httpapi.WriteJSON(w, http.StatusOK, struct {
		Status   string            `json:"status"`
		Receipts []receiptResponse `json:"receipts"`
	}{"success", responses})
}

// getReceipt is not built yet. When it is, it must check that the user owns the receipt.
func (a *api) getReceipt(w http.ResponseWriter, _ *http.Request, _ string) {
	writeError(w, http.StatusNotImplemented, "Not implemented.")
}

func (a *api) createReceipt(w http.ResponseWriter, r *http.Request, userID string) {
	receipt, ok := readReceipt(w, r, userID)
	if !ok {
		return
	}
	id, err := a.store.InsertReceipt(r.Context(), receipt)
	if errors.Is(err, db.ErrTooManyReceipts) {
		receiptsRejected.WithLabelValues("too_many").Inc()
		writeError(w, http.StatusConflict, "You cannot have more receipts.")
		return
	}
	if err != nil {
		internalError(w, "Inserting a receipt failed", err)
		return
	}
	countSaved("create", receipt)
	slog.Info("Receipt created", "id", id, "owner_id", userID)
	httpapi.WriteJSON(w, http.StatusOK, struct {
		Success bool  `json:"success"`
		ID      int32 `json:"id"`
	}{true, id})
}

// updateReceipt replaces everything the form holds, so a field that is left out is cleared.
func (a *api) updateReceipt(w http.ResponseWriter, r *http.Request, userID string) {
	id, ok := pathID(r, "id")
	if !ok {
		receiptsRejected.WithLabelValues("not_found").Inc()
		writeError(w, http.StatusNotFound, "Receipt not found.")
		return
	}
	receipt, ok := readReceipt(w, r, userID)
	if !ok {
		return
	}
	err := a.store.UpdateReceipt(r.Context(), id, receipt)
	if errors.Is(err, db.ErrReceiptNotFound) {
		receiptsRejected.WithLabelValues("not_found").Inc()
		writeError(w, http.StatusNotFound, "Receipt not found.")
		return
	}
	if err != nil {
		internalError(w, "Updating a receipt failed", err)
		return
	}
	countSaved("update", receipt)
	slog.Info("Receipt updated", "id", id, "owner_id", userID)
	httpapi.WriteJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// readReceipt reads the user's receipt from the request's form. If it cannot, it writes the
// response and returns false.
func readReceipt(w http.ResponseWriter, r *http.Request, userID string) (db.NewReceipt, bool) {
	if problem := httpapi.ParseForm(w, r, maxBodyBytes); problem != nil {
		receiptsRejected.WithLabelValues("unreadable").Inc()
		writeError(w, problem.Status, problem.Message)
		return db.NewReceipt{}, false
	}
	// PostForm leaves out the query string.
	if httpapi.LastValue(r.PostForm, "name") == "" {
		receiptsRejected.WithLabelValues("missing_name").Inc()
		httpapi.WriteInvalid(w, httpapi.MissingField("body", "name"))
		return db.NewReceipt{}, false
	}
	receipt, err := parseReceipt(r.PostForm)
	if err != nil {
		receiptsRejected.WithLabelValues("invalid_value").Inc()
		writeError(w, http.StatusBadRequest, err.Error())
		return db.NewReceipt{}, false
	}
	receipt.OwnerID = userID
	return receipt, true
}

// attachFile links a file that the user has already uploaded to file-vault to a receipt.
func (a *api) attachFile(w http.ResponseWriter, r *http.Request, userID string) {
	receiptID, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusNotFound, "Receipt not found.")
		return
	}
	if problem := httpapi.ParseForm(w, r, maxBodyBytes); problem != nil {
		writeError(w, problem.Status, problem.Message)
		return
	}
	fileID, problem := parseFileID(r.PostForm)
	if problem != nil {
		httpapi.WriteInvalid(w, *problem)
		return
	}
	// file-vault answers for the token's user, so this also proves that the file is theirs.
	file, err := a.files.findFile(r.Context(), authentication.BearerToken(r), fileID)
	switch {
	case errors.Is(err, authentication.ErrUnauthenticated):
		writeError(w, http.StatusUnauthorized, "Unauthenticated")
		return
	case errors.Is(err, errFileNotFound):
		writeError(w, http.StatusNotFound, "File not found.")
		return
	case err != nil:
		internalError(w, "Looking up a file failed", err)
		return
	}
	err = a.store.AttachFile(r.Context(), userID, receiptID, file)
	if errors.Is(err, db.ErrReceiptNotFound) {
		writeError(w, http.StatusNotFound, "Receipt not found.")
		return
	}
	if errors.Is(err, db.ErrTooManyFiles) {
		writeError(w, http.StatusConflict, "The receipt cannot have more files.")
		return
	}
	if err != nil {
		internalError(w, "Attaching a file failed", err)
		return
	}
	fileOperations.WithLabelValues("attach").Inc()
	slog.Info("File attached", "receipt_id", receiptID, "file_id", file.ID, "owner_id", userID)
	httpapi.WriteJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// renameFile renames an attached file, here and in file-vault.
func (a *api) renameFile(w http.ResponseWriter, r *http.Request, userID string) {
	receiptID, receiptOK := pathID(r, "id")
	fileID, fileOK := pathID(r, "file_id")
	if !receiptOK || !fileOK {
		writeError(w, http.StatusNotFound, "File not found.")
		return
	}
	if problem := httpapi.ParseForm(w, r, maxBodyBytes); problem != nil {
		writeError(w, problem.Status, problem.Message)
		return
	}
	name := strings.TrimSpace(httpapi.LastValue(r.PostForm, "name"))
	if name == "" {
		httpapi.WriteInvalid(w, httpapi.MissingField("body", "name"))
		return
	}
	if err := validateText("name", name, db.MaxFileNameLength); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// Only whether the file is on this receipt matters here, not whether others have it too.
	_, err := a.store.IsFileShared(r.Context(), userID, receiptID, fileID)
	if errors.Is(err, db.ErrFileNotAttached) {
		writeError(w, http.StatusNotFound, "File not found.")
		return
	}
	if err != nil {
		internalError(w, "Looking up an attached file failed", err)
		return
	}
	// If the second step fails, the names differ until the user repeats the request.
	err = a.files.renameFile(r.Context(), authentication.BearerToken(r), fileID, name)
	switch {
	case errors.Is(err, authentication.ErrUnauthenticated):
		writeError(w, http.StatusUnauthorized, "Unauthenticated")
		return
	case errors.Is(err, errFileNotFound):
		writeError(w, http.StatusNotFound, "File not found.")
		return
	case err != nil:
		internalError(w, "Renaming a file failed", err)
		return
	}
	if err := a.store.RenameFile(r.Context(), userID, fileID, name); err != nil {
		fileInconsistencies.WithLabelValues("rename").Inc()
		internalError(w, "Renaming an attached file failed", err)
		return
	}
	fileOperations.WithLabelValues("rename").Inc()
	slog.Info("File renamed", "receipt_id", receiptID, "file_id", fileID, "owner_id", userID)
	httpapi.WriteJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// removeFile takes a file off a receipt and deletes it from file-vault.
func (a *api) removeFile(w http.ResponseWriter, r *http.Request, userID string) {
	receiptID, receiptOK := pathID(r, "id")
	fileID, fileOK := pathID(r, "file_id")
	if !receiptOK || !fileOK {
		writeError(w, http.StatusNotFound, "File not found.")
		return
	}
	shared, err := a.store.IsFileShared(r.Context(), userID, receiptID, fileID)
	if errors.Is(err, db.ErrFileNotAttached) {
		writeError(w, http.StatusNotFound, "File not found.")
		return
	}
	if err != nil {
		internalError(w, "Looking up an attached file failed", err)
		return
	}
	// The file goes before the link: if a step fails, the link is still there to try again with.
	if !shared {
		err := a.files.deleteFile(r.Context(), authentication.BearerToken(r), fileID)
		if errors.Is(err, authentication.ErrUnauthenticated) {
			writeError(w, http.StatusUnauthorized, "Unauthenticated")
			return
		}
		if err != nil {
			internalError(w, "Deleting a file failed", err)
			return
		}
	}
	if err := a.store.DetachFile(r.Context(), userID, receiptID, fileID); err != nil {
		if !shared {
			fileInconsistencies.WithLabelValues("delete").Inc()
		}
		internalError(w, "Detaching a file failed", err)
		return
	}
	operation := "delete"
	if shared {
		operation = "detach"
	}
	fileOperations.WithLabelValues(operation).Inc()
	slog.Info("File removed", "receipt_id", receiptID, "file_id", fileID, "owner_id", userID,
		"deleted", !shared)
	httpapi.WriteJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// pathID reads an id from the path. One that does not fit a Postgres INTEGER cannot exist.
func pathID(r *http.Request, name string) (int32, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 32)
	return int32(id), err == nil
}

// authenticated validates the bearer token and passes the id of its user to the handler.
func (a *api) authenticated(
	next func(w http.ResponseWriter, r *http.Request, userID string),
) http.HandlerFunc {
	return authentication.Require(a.tokens, writeError, next)
}

// internalError logs the cause and keeps it out of the response.
func internalError(w http.ResponseWriter, message string, err error) {
	slog.Error(message, "error", err)
	writeError(w, http.StatusInternalServerError, "Internal server error.")
}

func writeError(w http.ResponseWriter, status int, message string) {
	httpapi.WriteJSON(w, status, map[string]string{"error": message})
}
