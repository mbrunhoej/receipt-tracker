package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"receipt-manager/src/db"
)

// The cases are numbered per feature. Those of renaming are marked "Rename TC".

const renameOfFile9 = "PATCH /file-vault/file?id=9 Bearer tok-1"

func patchRequest(path, contentType, body string) *http.Request {
	request := httptest.NewRequest(http.MethodPatch, path, strings.NewReader(body))
	request.Header.Set("Content-Type", contentType)
	return request
}

func renameRequest(receiptID, fileID, name string) *http.Request {
	return patchRequest("/receipt/"+receiptID+"/files/"+fileID, formType,
		url.Values{"name": {name}}.Encode())
}

// fakeVault keeps the names of user 7's files, as file-vault does.
type fakeVault struct {
	*httptest.Server
	mu       sync.Mutex
	names    map[string]string // By file id.
	requests []string
}

func newVault(t *testing.T) *fakeVault {
	t.Helper()
	vault := &fakeVault{names: map[string]string{"9": "r.pdf", "10": "r.pdf", "11": "r.pdf"}}
	vault.Server = httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			vault.mu.Lock()
			defer vault.mu.Unlock()
			vault.requests = append(vault.requests,
				r.Method+" "+r.RequestURI+" "+r.Header.Get("Authorization"))
			id := r.URL.Query().Get("id")
			if err := r.ParseForm(); err != nil || len(r.PostForm["name"]) != 1 {
				w.WriteHeader(http.StatusUnprocessableEntity)
				return
			}
			if _, ok := vault.names[id]; !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			vault.names[id] = r.PostForm.Get("name")
			w.WriteHeader(http.StatusOK)
		}))
	t.Cleanup(vault.Close)
	return vault
}

// assertRenamed checks that file 9 has the name in file-vault, that no other name there changed,
// and which requests were made.
func (v *fakeVault) assertRenamed(t *testing.T, name string, requests ...string) {
	t.Helper()
	v.mu.Lock()
	defer v.mu.Unlock()
	want := map[string]string{"9": name, "10": "r.pdf", "11": "r.pdf"}
	if !reflect.DeepEqual(v.names, want) {
		t.Errorf("names in file-vault = %q, want %q", v.names, want)
	}
	if !slices.Equal(v.requests, requests) {
		t.Errorf("file-vault requests = %q, want %q", v.requests, requests)
	}
}

// renamedReceipts returns the receipts of editableReceipts after renaming file 9.
func renamedReceipts(name string) []db.Receipt {
	receipts := editableReceipts().receipts
	receipts[0].Files[0].Name = name
	return receipts
}

// Rename TC1, TC2
func TestRenameFile(t *testing.T) {
	t.Parallel()
	multipartType, multipartForm := multipartBody(t, [][2]string{{"name", "kettle.pdf"}})
	for name, request := range map[string]*http.Request{
		"urlencoded":        renameRequest("1", "9", "kettle.pdf"),
		"multipart":         patchRequest("/receipt/1/files/9", multipartType, multipartForm),
		"surrounding space": renameRequest("1", "9", "  kettle.pdf "),
		"root path": patchRequest("/api/receipt-manager/receipt/1/files/9", formType,
			"name=kettle.pdf"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			vault := newVault(t)
			store := editableReceipts()
			before := listed(t, send(store, get("/receipts")))
			assertJSON(t, attachThrough(store, vault.URL, request), http.StatusOK, saved)
			vault.assertRenamed(t, "kettle.pdf", renameOfFile9)
			assertReceipts(t, store, renamedReceipts("kettle.pdf"))

			// The file is listed once, and nothing but its name differs.
			before[0]["files"] = decode(t, `[
				{"id":9,"name":"kettle.pdf","type":"application/pdf","size":5},
				{"id":10,"name":"r.pdf","type":"application/pdf","size":5}]`)
			if after := listed(t, send(store, get("/receipts"))); !reflect.DeepEqual(after, before) {
				t.Errorf("receipts = %v, want %v", after, before)
			}
		})
	}
}

// Rename TC3: shows only that the handler renames by owner and file. That the SQL does is not
// covered, because the tests have no database.
func TestRenameSharedFile(t *testing.T) {
	t.Parallel()
	vault := newVault(t)
	store := editableReceipts()
	store.receipts[2].Files = []db.File{storedFile(9)}
	response := attachThrough(store, vault.URL, renameRequest("1", "9", "kettle.pdf"))
	assertJSON(t, response, http.StatusOK, saved)
	vault.assertRenamed(t, "kettle.pdf", renameOfFile9)
	want := renamedReceipts("kettle.pdf")
	want[2].Files = []db.File{want[0].Files[0]}
	assertReceipts(t, store, want)
}

// Rename TC4
func TestRenameFileToCurrentName(t *testing.T) {
	t.Parallel()
	vault := newVault(t)
	store := editableReceipts()
	for range 2 {
		response := attachThrough(store, vault.URL, renameRequest("1", "9", "r.pdf"))
		assertJSON(t, response, http.StatusOK, saved)
	}
	vault.assertRenamed(t, "r.pdf", renameOfFile9, renameOfFile9)
	assertUnchanged(t, store)
}

// Rename TC5, TC6, TC8
func TestRenameFileInvalidName(t *testing.T) {
	t.Parallel()
	const path = "/receipt/1/files/9"
	for _, test := range []struct {
		name    string
		request *http.Request
		status  int
	}{
		{"missing", patchRequest(path, formType, ""), 422},
		{"no body", httptest.NewRequest(http.MethodPatch, path, nil), 422},
		{"only in the query", patchRequest(path+"?name=kettle.pdf", formType, ""), 422},
		{"empty", renameRequest("1", "9", ""), 422},
		{"spaces", renameRequest("1", "9", "   "), 422},
		{"NUL", renameRequest("1", "9", "a\x00b.pdf"), 400},
		{"invalid UTF-8", renameRequest("1", "9", "a\xffb.pdf"), 400},
		{"256 characters", renameRequest("1", "9", strings.Repeat("æ", 256)), 400},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			vault := newVault(t)
			store := editableReceipts()
			response := attachThrough(store, vault.URL, test.request)
			if test.status == http.StatusUnprocessableEntity {
				assertJSON(t, response, test.status, missingName)
			} else {
				assertError(t, response, test.status)
			}
			vault.assertRenamed(t, "r.pdf")
			assertStoreUnused(t, store)
			assertUnchanged(t, store)
		})
	}
}

// Rename TC7, TC8
func TestRenameFileUnusualNames(t *testing.T) {
	t.Parallel()
	for _, name := range []string{
		"kvittering-æøå.pdf", "領収書.pdf", `a"b;c.pdf`, "a&b=c+d %20#.pdf", "../../x.pdf",
		"a\r\nX-Evil: 1.pdf", strings.Repeat("æ", 255),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			vault := newVault(t)
			store := editableReceipts()
			response := attachThrough(store, vault.URL, renameRequest("1", "9", name))
			assertJSON(t, response, http.StatusOK, saved)
			vault.assertRenamed(t, name, renameOfFile9)
			assertReceipts(t, store, renamedReceipts(name))
			files, _ := listed(t, send(store, get("/receipts")))[0]["files"].([]any)
			if got := files[0].(map[string]any)["name"]; got != name {
				t.Errorf("listed name = %q, want %q", got, name)
			}
		})
	}
}

// Rename TC8: a file with the longest name can still be attached.
func TestAttachLongestName(t *testing.T) {
	t.Parallel()
	file := storedFile(9)
	file.Name = strings.Repeat("æ", 255)
	body, err := json.Marshal(map[string]any{
		"id": file.ID, "name": file.Name, "type": file.Type, "size": file.Size,
	})
	if err != nil {
		t.Fatal(err)
	}
	gateway := newGateway(t, http.StatusOK, string(body))
	store := newReceipts()
	response := attachThrough(store, gateway.URL, attachRequest("1", "file_id=9"))
	assertJSON(t, response, http.StatusOK, attached)
	if want := []attachment{{"7", 1, file}}; !reflect.DeepEqual(store.attached, want) {
		t.Errorf("attached = %+v, want %+v", store.attached, want)
	}
}

// Rename TC9
func TestRenameFileInvalidID(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ name, receiptID, fileID, want string }{
		{"no file id", "1", "", `{"detail":"Not Found"}`},
		{"file id is text", "1", "abc", noSuchFile},
		{"file id is 2^31", "1", "2147483648", noSuchFile},
		{"file id would wrap to 7", "1", "4294967303", noSuchFile},
		{"file id would wrap to 9", "1", "4294967305", noSuchFile},
		{"receipt id is text", "abc", "9", noSuchFile},
		{"receipt id is 2^31", "2147483648", "9", noSuchFile},
		{"receipt id would wrap to 1", "4294967297", "9", noSuchFile},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			vault := newVault(t)
			store := editableReceipts()
			request := renameRequest(test.receiptID, test.fileID, "kettle.pdf")
			assertJSON(t, attachThrough(store, vault.URL, request), http.StatusNotFound, test.want)
			vault.assertRenamed(t, "r.pdf")
			assertStoreUnused(t, store)
		})
	}
}

// Rename TC11, TC12
func TestRenameUnavailableFile(t *testing.T) {
	t.Parallel()
	for name, request := range map[string]*http.Request{
		"unknown receipt":        renameRequest("99", "9", "kettle.pdf"),
		"unknown file":           renameRequest("1", "99", "kettle.pdf"),
		"other user's receipt":   renameRequest("2", "20", "kettle.pdf"),
		"other user's file":      renameRequest("1", "20", "kettle.pdf"),
		"on another own receipt": renameRequest("1", "11", "kettle.pdf"),
		"owner in the request": patchRequest("/receipt/2/files/20?owner_id=8", formType,
			"name=kettle.pdf&owner_id=8"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			vault := newVault(t)
			store := editableReceipts()
			assertJSON(t, attachThrough(store, vault.URL, request), http.StatusNotFound, noSuchFile)
			vault.assertRenamed(t, "r.pdf")
			assertUnchanged(t, store)
			if !slices.Equal(store.owners, []string{"7"}) {
				t.Errorf("owners = %q, want only 7", store.owners)
			}
		})
	}
}

// Rename TC13
func TestRenameFileVaultAnswers(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		status       int
		wantedStatus int
		want         string
	}{
		{401, http.StatusUnauthorized, unauthenticated},
		{404, http.StatusNotFound, noSuchFile},
		{400, http.StatusInternalServerError, internalFailure},
		{422, http.StatusInternalServerError, internalFailure},
		{500, http.StatusInternalServerError, internalFailure},
		{502, http.StatusInternalServerError, internalFailure},
	} {
		t.Run(strconv.Itoa(test.status), func(t *testing.T) {
			t.Parallel()
			gateway := newGateway(t, test.status, "upstream text")
			store := editableReceipts()
			// The exact body also proves that nothing from file-vault leaks.
			response := attachThrough(store, gateway.URL, renameRequest("1", "9", "kettle.pdf"))
			assertJSON(t, response, test.wantedStatus, test.want)
			assertReceived(t, gateway, renameOfFile9)
			assertUnchanged(t, store)
		})
	}
}

// Rename TC13
func TestRenameFileVaultUnreachable(t *testing.T) {
	t.Parallel()
	store := editableReceipts()
	response := attachThrough(store, unreachableURL, renameRequest("1", "9", "kettle.pdf"))
	assertJSON(t, response, http.StatusInternalServerError, internalFailure)
	assertUnchanged(t, store)
}

// Rename TC13: synctest's fake clock makes the real timeout pass at once.
func TestRenameFileVaultHangs(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		files := newFileVault("http://gateway.invalid")
		files.client.Transport = &hangingTransport{}
		store := editableReceipts()
		recorder := httptest.NewRecorder()
		started := time.Now()
		newTestAPIWithFiles(store, acceptAll{}, files).
			ServeHTTP(recorder, authorized(renameRequest("1", "9", "kettle.pdf")))
		if waited := time.Since(started); waited >= requestTimeout {
			t.Errorf("the client waited %v, want less than %v", waited, requestTimeout)
		}
		assertJSON(t, recorder, http.StatusInternalServerError, internalFailure)
		assertUnchanged(t, store)
	})
}

// renameFails is a store in which only renaming fails.
type renameFails struct {
	*fakeStore
}

func (renameFails) RenameFile(context.Context, string, int32, string) error {
	return errStore
}

// Rename TC13
func TestRenameFileStoreFailsThenRetry(t *testing.T) {
	t.Parallel()
	vault := newVault(t)
	store := editableReceipts()
	recorder := httptest.NewRecorder()
	newTestAPIWithFiles(renameFails{store}, acceptAll{}, newFileVault(vault.URL)).
		ServeHTTP(recorder, authorized(renameRequest("1", "9", "kettle.pdf")))
	assertJSON(t, recorder, http.StatusInternalServerError, internalFailure)
	vault.assertRenamed(t, "kettle.pdf", renameOfFile9)
	assertUnchanged(t, store)

	response := attachThrough(store, vault.URL, renameRequest("1", "9", "kettle.pdf"))
	assertJSON(t, response, http.StatusOK, saved)
	vault.assertRenamed(t, "kettle.pdf", renameOfFile9, renameOfFile9)
	assertReceipts(t, store, renamedReceipts("kettle.pdf"))
}

// Rename TC13: TestStoreCallsHaveDeadline covers only the first store call of a renaming.
func TestRenameFileCallsHaveDeadline(t *testing.T) {
	t.Parallel()
	store := editableReceipts()
	assertJSON(t, send(store, renameRequest("1", "9", "kettle.pdf")), http.StatusOK, saved)
	if len(store.deadlines) != 2 {
		t.Fatalf("store calls = %d, want 2", len(store.deadlines))
	}
	for _, left := range store.deadlines {
		if left <= 0 || left > requestTimeout {
			t.Errorf("time left = %v, want between 0 and %v", left, requestTimeout)
		}
	}
	if !slices.Equal(store.owners, []string{"7", "7"}) {
		t.Errorf("owners = %q, want only 7", store.owners)
	}
}

// Rename TC14
func TestRenameFileKeepsType(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"photo.jpg", "page.html"} {
		store := editableReceipts()
		assertJSON(t, send(store, renameRequest("1", "9", name)), http.StatusOK, saved)
		// The type is still application/pdf.
		assertReceipts(t, store, renamedReceipts(name))
	}
}
