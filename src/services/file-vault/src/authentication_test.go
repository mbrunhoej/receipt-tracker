package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"common/authentication"
)

const (
	unauthenticated = `{"result":"error","message":"Unauthenticated"}`
	// Nothing listens on port 1. The port of a closed test server could be reused by another test.
	unreachableURL = "http://127.0.0.1:1"
)

// newGateway answers every introspection request the same way and counts them.
func newGateway(t *testing.T, status int, body string) (gatewayURL string, calls *atomic.Int32) {
	t.Helper()
	calls = new(atomic.Int32)
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(gateway.Close)
	return gateway.URL, calls
}

func sendThrough(b *fakeBackend, gatewayURL string, request *http.Request) *httptest.ResponseRecorder {
	return serve(newHandlerWith(b, authentication.NewIntrospector(gatewayURL)), request)
}

// protectedRequests returns a valid request without credentials for every route that needs them.
func protectedRequests(t *testing.T) map[string]*http.Request {
	t.Helper()
	contentType, body := multipartBody(t, []byte(pdfContent))
	return map[string]*http.Request{
		"upload":   postRequest(uploadPath("receipt.pdf"), contentType, body),
		"download": httptest.NewRequest(http.MethodGet, "/file?id=7", nil),
		"head":     httptest.NewRequest(http.MethodHead, "/file?id=7", nil),
		"data":     httptest.NewRequest(http.MethodGet, "/file/data?id=7", nil),
		"delete":   httptest.NewRequest(http.MethodDelete, "/file?id=7", nil),
		"rename":   renameRequest("/file?id=7", "kettle.pdf"), // Rename TC10
		"list":     httptest.NewRequest(http.MethodGet, "/files/data/all", nil),
	}
}

// assertAnswer leaves out the body of a HEAD request, which only the recorder keeps.
func assertAnswer(
	t *testing.T, request *http.Request, response *httptest.ResponseRecorder, status int, want string,
) {
	t.Helper()
	if request.Method == http.MethodHead {
		if response.Code != status {
			t.Errorf("status = %d, want %d", response.Code, status)
		}
		return
	}
	assertJSON(t, response, status, want)
}

// UP1
func TestNoCredentials(t *testing.T) {
	t.Parallel()
	for _, authorization := range []string{"none", "", "Basic abc", "Bearer "} {
		for name, request := range protectedRequests(t) {
			t.Run(name+" with "+authorization, func(t *testing.T) {
				t.Parallel()
				if authorization != "none" {
					request.Header.Set("Authorization", authorization)
				}
				gatewayURL, calls := newGateway(t, 200, `{"active":true,"id":"3"}`)
				b := newBackend(row7())
				response := sendThrough(b, gatewayURL, request)
				assertAnswer(t, request, response, 401, `{"detail":"Not authenticated"}`)
				if got := response.Header().Get("WWW-Authenticate"); got != "Bearer" {
					t.Errorf("WWW-Authenticate = %q, want Bearer", got)
				}
				if got := calls.Load(); got != 0 {
					t.Errorf("introspection calls = %d, want 0", got)
				}
				assertCalls(t, b)
			})
		}
	}
}

// The exact bodies also prove that nothing about the cause leaks.
func TestIntrospectionResults(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name         string
		status       int
		body         string
		wantedStatus int
		want         string
	}{
		// UP2
		{"rejected", 401, `{"detail":"no"}`, 401, unauthenticated},
		{"inactive", 200, `{"active":false,"id":"3"}`, 401, unauthenticated},
		// UP3
		{"status 500", 500, "upstream text", 500, internalBody},
		{"not JSON", 200, "upstream text", 500, internalBody},
		// UP5
		{"id abc", 200, `{"active":true,"id":"abc"}`, 500, internalBody},
		{"id 1.5", 200, `{"active":true,"id":"1.5"}`, 500, internalBody},
		{"id 2^31", 200, `{"active":true,"id":"2147483648"}`, 500, internalBody},
		{"id wraps to 3", 200, `{"active":true,"id":"4294967299"}`, 500, internalBody},
	} {
		for name, request := range protectedRequests(t) {
			t.Run(test.name+" on "+name, func(t *testing.T) {
				t.Parallel()
				gatewayURL, _ := newGateway(t, test.status, test.body)
				b := newBackend(row7())
				response := sendThrough(b, gatewayURL, as("tok-1", request))
				assertAnswer(t, request, response, test.wantedStatus, test.want)
				assertCalls(t, b)
			})
		}
	}
}

// UP3
func TestIntrospectionUnreachable(t *testing.T) {
	t.Parallel()
	for name, request := range protectedRequests(t) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := newBackend(row7())
			response := sendThrough(b, unreachableURL, as("tok-1", request))
			assertAnswer(t, request, response, 500, internalBody)
			assertCalls(t, b)
		})
	}
}

// UP4 (a)
func TestRejectedTokenBeforeValidation(t *testing.T) {
	t.Parallel()
	contentType, body := multipartBody(t, []byte(pdfContent))
	largeType, largeBody := multipartBody(t, make([]byte, 50<<20))
	for name, request := range map[string]*http.Request{
		"missing name":   postRequest("/file", contentType, body),
		"bad id":         httptest.NewRequest(http.MethodGet, "/file?id=abc", nil),
		"bad id, data":   httptest.NewRequest(http.MethodGet, "/file/data?id=abc", nil),
		"bad id, delete": httptest.NewRequest(http.MethodDelete, "/file?id=abc", nil),
		// Rename TC10
		"bad id, rename": renameRequest("/file?id=abc", "kettle.pdf"),
		"blank name":     renameRequest("/file?id=7", " "),
		"no boundary":    postRequest(uploadPath("receipt.pdf"), "multipart/form-data", body),
		"cut off":        postRequest(uploadPath("receipt.pdf"), contentType, body[:len(body)-10]),
		"too large":      postRequest(uploadPath("receipt.pdf"), largeType, largeBody),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			gatewayURL, _ := newGateway(t, 401, "")
			b := newBackend(row7())
			assertJSON(t, sendThrough(b, gatewayURL, as("tok-1", request)), 401, unauthenticated)
			assertCalls(t, b)
		})
	}
}

type countingReader struct {
	io.Reader
	reads int
}

func (c *countingReader) Read(p []byte) (int, error) {
	c.reads++
	return c.Reader.Read(p)
}

// UP4 (b): only users can make the service hold an upload in memory.
func TestRejectedTokenBeforeReadingBody(t *testing.T) {
	t.Parallel()
	contentType, content := multipartBody(t, []byte(pdfContent))
	for _, test := range []struct {
		name          string
		introspection int
		wantedStatus  int
		read          bool
	}{
		{"rejected", 401, 401, false},
		// Shows that the reader would have noticed.
		{"accepted", 200, 200, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			gatewayURL, _ := newGateway(t, test.introspection, `{"active":true,"id":"3"}`)
			body := &countingReader{Reader: bytes.NewReader(content)}
			request := httptest.NewRequest(http.MethodPost, uploadPath("receipt.pdf"), body)
			request.Header.Set("Content-Type", contentType)
			response := sendThrough(newBackend(), gatewayURL, as("tok-1", request))
			if response.Code != test.wantedStatus {
				t.Errorf("status = %d, want %d", response.Code, test.wantedStatus)
			}
			if (body.reads > 0) != test.read {
				t.Errorf("the body was read %d times, want any: %t", body.reads, test.read)
			}
		})
	}
}

// UP5, TC26
func TestUploadLargestOwnerID(t *testing.T) {
	t.Parallel()
	gatewayURL, _ := newGateway(t, 200, `{"active":true,"id":"2147483647"}`)
	contentType, body := multipartBody(t, []byte(pdfContent))
	b := newBackend()
	request := as("tok-1", postRequest(uploadPath("receipt.pdf"), contentType, body))
	assertJSON(t, sendThrough(b, gatewayURL, request), 200, `{"result":"success","id":42}`)
	if len(b.files) != 1 || b.files[0].OwnerID != 2147483647 {
		t.Errorf("rows = %+v, want one of owner 2147483647", b.files)
	}
}

// UP6, and TC22 without a token
func TestPublicRequests(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		method, path string
		status       int
		want         string // Empty means that there is no body.
	}{
		{"GET", "/", 200, `{"version":"1.2.3","root_path":"/api/file-vault"}`},
		{"OPTIONS", "/file", 200, ""},
		{"GET", "/file/", 404, `{"detail":"Not Found"}`},
		{"PUT", "/file", 405, `{"detail":"Method Not Allowed"}`},
	} {
		t.Run(test.method+test.path, func(t *testing.T) {
			t.Parallel()
			gatewayURL, calls := newGateway(t, 500, "")
			request := httptest.NewRequest(test.method, test.path, nil)
			if test.method == http.MethodOptions {
				request.Header.Set("Origin", "https://receipt-tracker.lan")
				request.Header.Set("Access-Control-Request-Method", http.MethodPost)
			}
			b := newBackend()
			response := sendThrough(b, gatewayURL, request)
			if test.want != "" {
				assertJSON(t, response, test.status, test.want)
			} else if response.Code != test.status {
				t.Errorf("status = %d, want %d", response.Code, test.status)
			}
			if got := calls.Load(); got != 0 {
				t.Errorf("introspection calls = %d, want 0", got)
			}
			assertCalls(t, b)
		})
	}
}
