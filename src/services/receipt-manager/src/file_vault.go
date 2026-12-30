package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"common/authentication"
	"common/metrics"
	"receipt-manager/src/db"
)

const (
	fileVaultTimeout = 5 * time.Second
	maxFileDataBytes = 64 << 10
)

var errFileNotFound = errors.New("file not found")

// fileVault asks the file-vault service about files, through the gateway.
type fileVault struct {
	url    string
	client *http.Client
}

func newFileVault(gatewayURL string) *fileVault {
	return &fileVault{
		url:    gatewayURL + "/file-vault/file",
		client: &http.Client{Timeout: fileVaultTimeout, Transport: metrics.Transport("file-vault")},
	}
}

// findFile sends the user's own token, so file-vault only finds files that are theirs.
func (f *fileVault) findFile(ctx context.Context, token string, id int32) (db.File, error) {
	response, err := f.send(ctx, http.MethodGet, "/data", token, id, nil)
	if err != nil {
		return db.File{}, err
	}
	defer response.Body.Close()

	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return db.File{}, errFileNotFound
	case http.StatusUnauthorized:
		return db.File{}, authentication.ErrUnauthenticated
	default:
		return db.File{}, fmt.Errorf("file-vault answered with status %d", response.StatusCode)
	}

	var data struct {
		ID   int32  `json:"id"`
		Name string `json:"name"`
		Type string `json:"type"`
		Size int32  `json:"size"`
	}
	body := io.LimitReader(response.Body, maxFileDataBytes)
	if err := json.NewDecoder(body).Decode(&data); err != nil {
		return db.File{}, fmt.Errorf("reading the file-vault response: %w", err)
	}
	if data.ID != id {
		return db.File{}, fmt.Errorf("file-vault answered with file %d instead of %d", data.ID, id)
	}
	return db.File(data), nil
}

// renameFile sends the user's own token, so file-vault only renames files that are theirs.
func (f *fileVault) renameFile(ctx context.Context, token string, id int32, name string) error {
	response, err := f.send(ctx, http.MethodPatch, "", token, id, url.Values{"name": {name}})
	if err != nil {
		return err
	}
	defer response.Body.Close()

	switch response.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusNotFound:
		return errFileNotFound
	case http.StatusUnauthorized:
		return authentication.ErrUnauthenticated
	default:
		return fmt.Errorf("file-vault answered with status %d", response.StatusCode)
	}
}

// deleteFile sends the user's own token, so file-vault only deletes files that are theirs. It
// reports success for a file that does not exist.
func (f *fileVault) deleteFile(ctx context.Context, token string, id int32) error {
	response, err := f.send(ctx, http.MethodDelete, "", token, id, nil)
	if err != nil {
		return err
	}
	defer response.Body.Close()

	switch response.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusUnauthorized:
		return authentication.ErrUnauthenticated
	default:
		return fmt.Errorf("file-vault answered with status %d", response.StatusCode)
	}
}

// send sends the form as the body, unless it is nil.
func (f *fileVault) send(
	ctx context.Context, method, path, token string, id int32, form url.Values,
) (*http.Response, error) {
	address := f.url + path + "?id=" + strconv.Itoa(int(id))
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	request, err := http.NewRequestWithContext(ctx, method, address, body)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Authorization", "Bearer "+token)
	if form != nil {
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	return f.client.Do(request)
}
