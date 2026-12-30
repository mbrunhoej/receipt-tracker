package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// The cases are numbered per feature. Those of renaming are marked "Rename TC".

const renamedBody = `{"result":"success"}`

func patchRequest(path, contentType, body string) *http.Request {
	request := httptest.NewRequest(http.MethodPatch, path, strings.NewReader(body))
	request.Header.Set("Content-Type", contentType)
	return request
}

func renameRequest(path, name string) *http.Request {
	return patchRequest(path, "application/x-www-form-urlencoded",
		url.Values{"name": {name}}.Encode())
}

// assertOnlyRenamed checks that file 7 has the name, and that nothing else differs from a backend
// with rows 7 and 8.
func assertOnlyRenamed(t *testing.T, b *fakeBackend, name string) {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	want := newBackend(row7(), row8())
	want.files[0].Name = name
	if !reflect.DeepEqual(b.files, want.files) {
		t.Errorf("rows = %+v, want %+v", b.files, want.files)
	}
	if !reflect.DeepEqual(b.objects, want.objects) {
		t.Errorf("objects = %q, want %q", b.objects, want.objects)
	}
}

// Rename TC1
func TestRename(t *testing.T) {
	t.Parallel()
	multipartType, multipartForm := multipartBody(t, nil, [2]string{"name", "kettle.pdf"})
	for name, request := range map[string]*http.Request{
		"urlencoded":        renameRequest("/file?id=7", "kettle.pdf"),
		"multipart":         patchRequest("/file?id=7", multipartType, string(multipartForm)),
		"root path":         renameRequest("/api/file-vault/file?id=7", "kettle.pdf"),
		"surrounding space": renameRequest("/file?id=7", "  kettle.pdf "),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := newBackend(row7(), row8())
			assertJSON(t, send(b, request), 200, renamedBody)
			// The object storage was not called.
			assertCalls(t, b, "RenameFile 7 of 3")
			assertOnlyRenamed(t, b, "kettle.pdf")

			want := strings.Replace(row7JSON, "receipt.pdf", "kettle.pdf", 1)
			assertJSON(t, call(b, http.MethodGet, "/file/data?id=7"), 200, want)
			assertJSON(t, call(b, http.MethodGet, "/files/data/all"), 200, "["+want+"]")
			download := call(b, http.MethodGet, "/file?id=7")
			if download.Code != 200 || download.Body.String() != testContent {
				t.Errorf("download = %d %q, want 200 %q", download.Code, download.Body, testContent)
			}
			assertAttachment(t, download.Header(), "kettle.pdf")
		})
	}
}

// Rename TC4
func TestRenameToCurrentName(t *testing.T) {
	t.Parallel()
	b := newBackend(row7(), row8())
	for range 2 {
		assertJSON(t, send(b, renameRequest("/file?id=7", "receipt.pdf")), 200, renamedBody)
		assertOnlyRenamed(t, b, "receipt.pdf")
	}
}

// Rename TC5, TC6, TC8
func TestRenameInvalidName(t *testing.T) {
	t.Parallel()
	const formType = "application/x-www-form-urlencoded"
	for _, test := range []struct {
		name    string
		request *http.Request
		status  int
	}{
		{"missing", patchRequest("/file?id=7", formType, ""), 422},
		{"no body", httptest.NewRequest(http.MethodPatch, "/file?id=7", nil), 422},
		{"only in the query", patchRequest("/file?id=7&name=kettle.pdf", formType, ""), 422},
		{"empty", renameRequest("/file?id=7", ""), 422},
		{"spaces", renameRequest("/file?id=7", "   "), 422},
		{"NUL", renameRequest("/file?id=7", "a\x00b.pdf"), 400},
		{"invalid UTF-8", renameRequest("/file?id=7", "a\xffb.pdf"), 400},
		{"256 characters", renameRequest("/file?id=7", strings.Repeat("æ", 256)), 400},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			b := newBackend(row7(), row8())
			response := send(b, test.request)
			if test.status == 422 {
				assertJSON(t, response, 422, detail(missing("body", "name")))
			} else if response.Code != test.status {
				t.Errorf("status = %d, want %d", response.Code, test.status)
			}
			assertCalls(t, b)
			assertOnlyRenamed(t, b, "receipt.pdf")
		})
	}
}

// Rename TC7, TC8: a real connection, so that an injected header would be noticed.
func TestRenameUnusualNames(t *testing.T) {
	t.Parallel()
	for _, name := range []string{
		"kvittering-æøå.pdf", "領収書.pdf", `a"b;c.pdf`, "a&b=c+d %20#.pdf", "../../x.pdf",
		"a\r\nX-Evil: 1.pdf", strings.Repeat("æ", 255),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := newBackend(row7(), row8())
			assertJSON(t, send(b, renameRequest("/file?id=7", name)), 200, renamedBody)
			assertOnlyRenamed(t, b, name)

			response, err := sendToServer(t, b, http.MethodGet, "/file?id=7", "", nil)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			body, err := io.ReadAll(response.Body)
			if err != nil || response.StatusCode != 200 || string(body) != testContent {
				t.Errorf("got %d %q, error %v, want 200 %q",
					response.StatusCode, body, err, testContent)
			}
			if _, ok := response.Header["X-Evil"]; ok {
				t.Error("the name injected a header")
			}
			assertAttachment(t, response.Header, name)
		})
	}
}

// Rename TC11
func TestRenameOtherUsersFile(t *testing.T) {
	t.Parallel()
	const formType = "application/x-www-form-urlencoded"
	for _, test := range []struct{ name, query, form string }{
		{"plain", "", ""},
		{"owner in the query", "&owner_id=3", ""},
		{"owner in the form", "", "&owner_id=3"},
		{"owner in both", "&owner_id=3", "&owner_id=3"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			b := newBackend(row7(), row8())
			handler := newHandler(b)
			renameAs4 := func(id string) *httptest.ResponseRecorder {
				return serve(handler, as("4", patchRequest(
					"/file?id="+id+test.query, formType, "name=kettle.pdf"+test.form)))
			}
			assertJSON(t, renameAs4("99"), 404, notFoundBody)
			assertJSON(t, renameAs4("7"), 404, strings.Replace(notFoundBody, "99", "7", 1))
			assertCalls(t, b, "RenameFile 99 of 4", "RenameFile 7 of 4")
			assertOnlyRenamed(t, b, "receipt.pdf")
			assertJSON(t, call(b, http.MethodGet, "/file/data?id=7"), 200, row7JSON)
		})
	}
}

// Rename TC13
func TestRenameStoreFails(t *testing.T) {
	t.Parallel()
	b := newBackend(row7(), row8())
	b.errs["RenameFile"] = errStore
	assertInternalError(t, send(b, renameRequest("/file?id=7", "kettle.pdf")))
	assertCalls(t, b, "RenameFile 7 of 3")
	assertOnlyRenamed(t, b, "receipt.pdf")
	if left := b.deadlines[0]; left <= 0 || left > requestTimeout {
		t.Errorf("time left = %v, want between 0 and %v", left, requestTimeout)
	}
}

// Rename TC14
func TestRenameKeepsType(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"photo.jpg", "page.html"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := newBackend(row7(), row8())
			assertJSON(t, send(b, renameRequest("/file?id=7", name)), 200, renamedBody)
			assertJSON(t, call(b, http.MethodGet, "/file/data?id=7"), 200,
				strings.Replace(row7JSON, "receipt.pdf", name, 1))
			download := call(b, http.MethodGet, "/file?id=7")
			if got := download.Header().Get("Content-Type"); got != "application/octet-stream" {
				t.Errorf("Content-Type = %q, want application/octet-stream", got)
			}
			assertAttachment(t, download.Header(), name)
		})
	}
}

// Rename TC15. TestRouting covers that PUT /file is still refused.
func TestRenamePreflight(t *testing.T) {
	t.Parallel()
	const allowed = "https://receipt-tracker.lan"
	for _, test := range []struct {
		origin, allowOrigin string
		status              int
	}{
		{allowed, allowed, 200},
		{"https://evil.example", "", 400},
	} {
		request := httptest.NewRequest(http.MethodOptions, "/file?id=7", nil)
		request.Header.Set("Origin", test.origin)
		request.Header.Set("Access-Control-Request-Method", http.MethodPatch)
		b := newBackend(row7())
		response := serve(newHandler(b), request)
		if response.Code != test.status {
			t.Errorf("%s: status = %d, want %d", test.origin, response.Code, test.status)
		}
		if got := response.Header().Get("Access-Control-Allow-Origin"); got != test.allowOrigin {
			t.Errorf("%s: Allow-Origin = %q, want %q", test.origin, got, test.allowOrigin)
		}
		methods := response.Header().Get("Access-Control-Allow-Methods")
		if test.status == 200 && !slices.Contains(strings.Split(methods, ", "), http.MethodPatch) {
			t.Errorf("Allow-Methods = %q, want PATCH among them", methods)
		}
		assertCalls(t, b)
	}
}
