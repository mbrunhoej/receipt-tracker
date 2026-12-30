package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/minio/minio-go/v7"
)

// s3Stub answers for one bucket that holds one object, and records changes.
type s3Stub struct {
	mu      sync.Mutex
	changes []string
	body    []byte
}

func (s *s3Stub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w.Header().Set("Content-Type", "application/xml")
	switch {
	case r.URL.Query().Has("location"):
		io.WriteString(w, `<LocationConstraint xmlns="http://s3.amazonaws.com/doc/2006-03-01/"/>`)
	case r.Method == http.MethodPut:
		s.changes = append(s.changes, "PUT "+r.URL.Path)
		s.body, _ = io.ReadAll(r.Body)
		w.Header().Set("ETag", `"abc"`)
	case r.Method == http.MethodDelete:
		s.changes = append(s.changes, "DELETE "+r.URL.Path)
		w.WriteHeader(http.StatusNoContent)
	case r.URL.Path == "/bucket/"+testUUID:
		w.Header().Set("ETag", `"abc"`)
		w.Header().Set("Last-Modified", "Fri, 02 Jan 2026 03:04:05 GMT")
		w.Header().Set("Content-Length", strconv.Itoa(len(testContent)))
		io.WriteString(w, testContent)
	default:
		w.WriteHeader(http.StatusNotFound)
		io.WriteString(w, `<Error><Code>NoSuchKey</Code><Message>No such key</Message></Error>`)
	}
}

func newStubbedStorage(t *testing.T) (*objectStorage, *s3Stub) {
	t.Helper()
	stub := &s3Stub{}
	server := httptest.NewServer(stub)
	t.Cleanup(server.Close)
	storage, err := newObjectStorage(objectStorageConfig{
		address: strings.TrimPrefix(server.URL, "http://"), accessKey: "key", secretKey: "secret",
		bucket: "bucket",
	})
	if err != nil {
		t.Fatal(err)
	}
	return storage, stub
}

// TC30
func TestObjectStorageDownload(t *testing.T) {
	t.Parallel()
	storage, _ := newStubbedStorage(t)

	content, _, err := storage.Download(t.Context(), "missing")
	if err == nil {
		content.Close()
		t.Error("downloading a missing object did not fail")
	} else if code := minio.ToErrorResponse(err).Code; code != "NoSuchKey" {
		t.Errorf("error = %v, want NoSuchKey", err)
	}

	content, size, err := storage.Download(t.Context(), testUUID)
	if err != nil {
		t.Fatal(err)
	}
	defer content.Close()
	got, err := io.ReadAll(content)
	if err != nil || string(got) != testContent || size != int64(len(testContent)) {
		t.Errorf("got %q of size %d, error %v, want %q", got, size, err, testContent)
	}
}

// TC30
func TestObjectStorageUploadAndDelete(t *testing.T) {
	t.Parallel()
	storage, stub := newStubbedStorage(t)
	if err := storage.Upload(t.Context(), testUUID, []byte(testContent)); err != nil {
		t.Fatal(err)
	}
	if err := storage.Delete(t.Context(), testUUID); err != nil {
		t.Fatal(err)
	}
	stub.mu.Lock()
	defer stub.mu.Unlock()
	want := "PUT /bucket/" + testUUID + ", DELETE /bucket/" + testUUID
	if got := strings.Join(stub.changes, ", "); got != want {
		t.Errorf("requests = %s, want %s", got, want)
	}
	// The client may wrap the content in signed chunks.
	if !bytes.Contains(stub.body, []byte(testContent)) {
		t.Errorf("uploaded %q, want it to hold %q", stub.body, testContent)
	}
}
