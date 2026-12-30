package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The cases are numbered per feature. Those of the metrics are marked "Metrics TC".

const testRootPath = "/api/file-vault"

// one returns the change that counts one event with the given label.
func one(label, value string) map[string]float64 {
	return map[string]float64{label + `="` + value + `"`: 1}
}

// Metrics TC1
func TestMetricsAreNotPublic(t *testing.T) {
	assertNoMetricsRoute(t, newHandler(newBackend(row7())), testRootPath)
}

// Metrics TC6, TC7
func TestRouteLabels(t *testing.T) {
	assertRouted(t, newHandler(newBackend(row7())), testRootPath, []routed{
		{"GET", "/", 200, "/"},
		{"POST", "/", 405, "/"},
		{"GET", "/file?id=7", 200, "/file"},
		{"HEAD", "/file?id=7", 200, "/file"},
		{"GET", "/file?id=99", 404, "/file"},
		{"POST", "/file", 422, "/file"},
		{"PATCH", "/file?id=7", 422, "/file"},
		{"DELETE", "/file", 422, "/file"},
		{"BREW", "/file", 405, "/file"},
		{"GET", "/file/data?id=7", 200, "/file/data"},
		{"BREW", "/file/data", 405, "/file/data"},
		{"GET", "/files/data/all", 200, "/files/data/all"},
		{"BREW", "/files/data/all", 405, "/files/data/all"},
		{"GET", "/file/", 404, "unmatched"},
		{"BREW", "/nowhere", 404, "unmatched"},
	})
}

// Metrics TC5
func TestSeriesAreBounded(t *testing.T) {
	request := func(method, format string) func(i int) *http.Request {
		return func(i int) *http.Request {
			return as("3", httptest.NewRequest(method, fmt.Sprintf(format, i), nil))
		}
	}
	assertBounded(t, newHandler(newBackend(row7())),
		request("GET", "/file?id=%d"), request("GET", "/file/data?id=%d"), request("DELETE", "/file?id=%d"),
		request("GET", "/path%d//x"),
		func(i int) *http.Request {
			return as(fmt.Sprint(i), httptest.NewRequest(fmt.Sprintf("BREW%d", i), "/file", nil))
		},
		func(i int) *http.Request {
			contentType, body := multipartBody(t, []byte(pdfContent))
			return as(fmt.Sprint(i), postRequest(uploadPath(fmt.Sprintf("file%d.pdf", i)), contentType, body))
		})
}

// Metrics TC18
func TestConcurrentHandlers(t *testing.T) {
	assertConcurrent(t, func() http.Handler { return newHandler(newBackend()) })
}

// Metrics TC4
func TestMetricsHoldNoData(t *testing.T) {
	b := newBackend(row7())
	upload(t, b, "marker.pdf", []byte(pdfContent+"marker"))
	uuid := b.files[1].UUID
	for range 2 {
		upload(t, b, "marker.pdf", []byte(pdfContent+"marker"))
		upload(t, b, "marker.txt", []byte("marker"))
		call(b, "GET", "/file?id=7&q=marker")
		call(b, "GET", "/file?id=marker")
		call(b, "GET", "/marker")
		send(b, renameRequest("/file?id=7", "marker-name"))
		serve(newHandler(b), as("marker-token", httptest.NewRequest("GET", "/file?id=7", nil)))
		// For the second round.
		b.errs["Upload"], b.errs["Download"] = errors.New("marker-error"), errors.New("marker-error")
	}
	b.errs = map[string]error{"DeleteFile": errStore}
	call(b, "DELETE", "/file?id=42")
	assertHidden(t, "marker", uuid, testUUID, "receipt.pdf", "internal-host")
}

// Metrics TC14
func TestUploadResults(t *testing.T) {
	pdf := []byte(pdfContent + strings.Repeat("x", 20<<10-len(pdfContent)))
	contentType, body := multipartBody(t, pdf)
	largeType, large := multipartBody(t, make([]byte, 50<<20))
	text, textBody := multipartBody(t, []byte("text"))
	for _, test := range []struct {
		name         string
		request      *http.Request
		fails        string
		status       int
		result       string
		inconsistent map[string]float64
	}{
		{"PDF", postRequest(uploadPath("x.png"), contentType, body), "", 200, "stored", nil},
		{"unsupported type", postRequest(uploadPath("x.pdf"), text, textBody), "", 415, "unsupported_type", nil},
		{"too large", postRequest(uploadPath("x.pdf"), largeType, large), "", 413, "too_large", nil},
		{"cut off", postRequest(uploadPath("x.pdf"), contentType, body[:len(body)/2]), "", 400, "unreadable", nil},
		{"no name", postRequest("/file", contentType, body), "", 422, "invalid", nil},
		{"null in the name", postRequest(uploadPath("a\x00"), contentType, body), "", 400, "invalid", nil},
		{"storage failure", postRequest(uploadPath("x.pdf"), contentType, body), "Upload", 500, "error", nil},
		{"metadata failure", postRequest(uploadPath("x.pdf"), contentType, body), "InsertFile", 500, "error",
			one("kind", "orphaned_object")},
	} {
		t.Run(test.name, func(t *testing.T) {
			b := newBackend()
			if test.fails != "" {
				b.errs[test.fails] = errStore
			}
			before := scrape(t)
			if response := send(b, test.request); response.Code != test.status {
				t.Errorf("status = %d, want %d: %s", response.Code, test.status, response.Body)
			}
			before.assertCounted(t, "files_uploads_total", one("result", test.result))
			before.assertCounted(t, "files_inconsistencies_total", test.inconsistent)
			before.assertCounted(t, "files_uploads_in_progress", nil)
			// The type is that of the content, not of the name.
			stored, size, storageErrors := map[string]float64{}, map[string]float64{}, map[string]float64{}
			if test.result == "stored" {
				stored = one("type", "application/pdf")
				size[`type="application/pdf"`] = float64(len(pdf))
			}
			if test.fails == "Upload" {
				storageErrors = one("operation", "upload")
			}
			before.assertCounted(t, "files_upload_size_bytes_count", stored)
			before.assertCounted(t, "files_upload_size_bytes_sum", size)
			before.assertCounted(t, "object_storage_operation_errors_total", storageErrors)
		})
	}
}

// Metrics TC14
func TestDownloadAndDeleteResults(t *testing.T) {
	for _, test := range []struct {
		name, method, path, fails string
		status                    int
		want                      map[string]map[string]float64
	}{
		{"download", "GET", "/file?id=7", "", 200, map[string]map[string]float64{
			"files_downloads_total":      one("result", "sent"),
			"files_download_bytes_total": {"": float64(len(testContent))},
		}},
		{"HEAD", "HEAD", "/file?id=7", "", 200, nil},
		{"missing file", "GET", "/file?id=99", "", 404, nil},
		{"storage failure", "GET", "/file?id=7", "Download", 500, map[string]map[string]float64{
			"files_downloads_total":                 one("result", "error"),
			"object_storage_operation_errors_total": one("operation", "download"),
		}},
		{"delete", "DELETE", "/file?id=7", "", 200, map[string]map[string]float64{
			"files_deleted_total": {"": 1},
		}},
		{"delete a missing file", "DELETE", "/file?id=99", "", 200, nil},
		{"delete with a storage failure", "DELETE", "/file?id=7", "Delete", 500, map[string]map[string]float64{
			"object_storage_operation_errors_total": one("operation", "delete"),
		}},
		{"delete with a metadata failure", "DELETE", "/file?id=7", "DeleteFile", 500,
			map[string]map[string]float64{"files_inconsistencies_total": one("kind", "missing_object")}},
	} {
		t.Run(test.name, func(t *testing.T) {
			b := newBackend(row7())
			if test.fails != "" {
				b.errs[test.fails] = errStore
			}
			before := scrape(t)
			if response := call(b, test.method, test.path); response.Code != test.status {
				t.Errorf("status = %d, want %d", response.Code, test.status)
			}
			for _, metric := range []string{
				"files_downloads_total", "files_download_bytes_total", "files_deleted_total",
				"files_inconsistencies_total", "object_storage_operation_errors_total",
			} {
				before.assertCounted(t, metric, test.want[metric])
			}
		})
	}
}

func TestRenamesAreCounted(t *testing.T) {
	b := newBackend(row7())
	before := scrape(t)
	send(b, renameRequest("/file?id=7", "a.pdf"))
	send(b, renameRequest("/file?id=99", "a.pdf"))
	b.errs["RenameFile"] = errStore
	send(b, renameRequest("/file?id=7", "a.pdf"))
	before.assertCounted(t, "files_renamed_total", map[string]float64{"": 1})
}

// Metrics TC14
func TestTypeLabel(t *testing.T) {
	for fileType, want := range map[string]string{
		"application/pdf": "application/pdf", "image/jpeg": "image/jpeg", "image/heic": "image/heic",
		"text/html": "other", "marker": "other", "": "other", "application/pdf; x=1": "other",
	} {
		if got := typeLabel(fileType); got != want {
			t.Errorf("label of %q = %q, want %q", fileType, got, want)
		}
	}
}

// Metrics TC8
func TestInterruptedDownloadIsCounted(t *testing.T) {
	half := strings.Repeat("x", 1<<20)
	b := newBackend(row7())
	b.download = func() (io.ReadCloser, int64) {
		return io.NopCloser(io.MultiReader(strings.NewReader(half), failingReader{})), 2 << 20
	}
	before := scrape(t)
	server := httptest.NewServer(newHandler(b))
	request, err := http.NewRequest(http.MethodGet, server.URL+"/file?id=7", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := server.Client().Do(as("3", request))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadAll(response.Body); err == nil {
		t.Error("the client got a complete-looking body")
	}
	response.Body.Close()
	server.Close() // Waits for the handler.
	before.assertCounted(t, "files_downloads_total", one("result", "interrupted"))
	before.assertCounted(t, "files_download_bytes_total", map[string]float64{"": 1 << 20})
	before.assertCounted(t, "http_requests_total", map[string]float64{`code="200",method="GET",route="/file"`: 1})
	before.assertCounted(t, "http_requests_in_flight", nil)
	before.assertCounted(t, "http_requests_aborted_total", map[string]float64{`method="GET",route="/file"`: 1})
}

// Metrics TC10
func TestLargeUploadClosesTheConnection(t *testing.T) {
	contentType, body := multipartBody(t, make([]byte, 50<<20))
	before := scrape(t)
	response, err := sendToServer(t, newBackend(), http.MethodPost, uploadPath("big.pdf"), contentType, body)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusRequestEntityTooLarge || !response.Close {
		t.Errorf("status = %d, Connection: close = %t, want 413 and true", response.StatusCode, response.Close)
	}
	before.assertCounted(t, "files_uploads_total", one("result", "too_large"))
}
