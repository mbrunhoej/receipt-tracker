package main

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"receipt-manager/src/db"
)

const (
	attached  = `{"success":true}`
	file9JSON = `{"id":9,"owner_id":7,"name":"r.pdf","size":5,"uuid":"some-uuid",
		"type":"application/pdf","created_at":"2026-01-02T03:04:05Z"}`
)

func attachRequest(receiptID, form string) *http.Request {
	return postRequest("/receipt/"+receiptID+"/files", formType, form)
}

// newReceipts returns a store in which user 7 owns receipt 1 and user 8 owns receipt 2.
func newReceipts() *fakeStore {
	return &fakeStore{receipts: []db.Receipt{
		ownedReceipt(1, "7", "Kettle"), ownedReceipt(2, "8", "Lamp"),
	}}
}

// attachThrough sends the request as user 7, with the real client for file-vault.
func attachThrough(
	store *fakeStore, gatewayURL string, request *http.Request,
) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	newTestAPIWithFiles(store, acceptAll{}, newFileVault(gatewayURL)).
		ServeHTTP(recorder, authorized(request))
	return recorder
}

func assertNothingAttached(t *testing.T, store *fakeStore) {
	t.Helper()
	if len(store.attached) != 0 {
		t.Errorf("attached = %+v, want nothing", store.attached)
	}
}

// UP16
func TestAttachFile(t *testing.T) {
	t.Parallel()
	multipartType, multipartForm := multipartBody(t, [][2]string{{"file_id", "9"}})
	for name, request := range map[string]*http.Request{
		"urlencoded": attachRequest("1", "file_id=9"),
		"multipart":  postRequest("/receipt/1/files", multipartType, multipartForm),
		"root path": postRequest("/api/receipt-manager/receipt/1/files", formType,
			"file_id=9"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			gateway := newGateway(t, http.StatusOK, file9JSON)
			store := newReceipts()
			assertJSON(t, attachThrough(store, gateway.URL, request), http.StatusOK, attached)
			wantRequests := []string{"GET /file-vault/file/data?id=9 Bearer tok-1"}
			if got := gateway.received(); !reflect.DeepEqual(got, wantRequests) {
				t.Errorf("file-vault requests = %q, want %q", got, wantRequests)
			}
			want := []attachment{{"7", 1, db.File{
				ID: 9, Name: "r.pdf", Type: "application/pdf", Size: 5,
			}}}
			if !reflect.DeepEqual(store.attached, want) {
				t.Errorf("attached = %+v, want %+v", store.attached, want)
			}
		})
	}
}

// UP17: shows only that the handler accepts a repeat. That the SQL does is checked by hand.
func TestAttachRepeatedly(t *testing.T) {
	t.Parallel()
	store := newReceipts()
	for _, step := range []struct {
		fileID string
		want   []any
	}{
		{"9", []any{9.0}},
		{"9", []any{9.0}},
		{"10", []any{9.0, 10.0}},
	} {
		response := send(store, attachRequest("1", "file_id="+step.fileID))
		assertJSON(t, response, http.StatusOK, attached)
		receipts := listed(t, send(store, get("/receipts")))
		if len(receipts) != 1 {
			t.Fatalf("receipts = %v, want 1", receipts)
		}
		var ids []any
		files, _ := receipts[0]["files"].([]any)
		for _, file := range files {
			ids = append(ids, file.(map[string]any)["id"])
		}
		if !reflect.DeepEqual(ids, step.want) {
			t.Errorf("after attaching %s: files = %v, want %v", step.fileID, ids, step.want)
		}
	}
}

// UP18
func TestAttachToUnavailableReceipt(t *testing.T) {
	t.Parallel()
	store := newReceipts()
	missing := send(store, attachRequest("99", "file_id=9"))
	assertError(t, missing, http.StatusNotFound)
	for name, request := range map[string]*http.Request{
		"other user's": attachRequest("2", "file_id=9"),
		"owner in the request": postRequest("/receipt/2/files?owner_id=8", formType,
			"file_id=9&owner_id=8"),
	} {
		response := send(store, request)
		if response.Code != http.StatusNotFound || response.Body.String() != missing.Body.String() {
			t.Errorf("%s: got %d %s, want the answer for a missing receipt: 404 %s",
				name, response.Code, response.Body, missing.Body)
		}
	}
	assertNothingAttached(t, store)
}

// UP20
func TestAttachInvalidFileID(t *testing.T) {
	t.Parallel()
	for name, request := range map[string]*http.Request{
		"absent":       attachRequest("1", ""),
		"empty":        attachRequest("1", "file_id="),
		"text":         attachRequest("1", "file_id=abc"),
		"fraction":     attachRequest("1", "file_id=1.5"),
		"2^31":         attachRequest("1", "file_id=2147483648"),
		"wraps to 9":   attachRequest("1", "file_id=4294967305"),
		"below range":  attachRequest("1", "file_id=-2147483649"),
		"query string": postRequest("/receipt/1/files?file_id=9", formType, ""),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			gateway := newGateway(t, http.StatusOK, file9JSON)
			store := newReceipts()
			response := attachThrough(store, gateway.URL, request)
			if response.Code != http.StatusUnprocessableEntity {
				t.Errorf("status = %d, want 422", response.Code)
			}
			if got := gateway.received(); len(got) != 0 {
				t.Errorf("file-vault was called: %q", got)
			}
			assertStoreUnused(t, store)
		})
	}
}

// UP20
func TestAttachLargestFileID(t *testing.T) {
	t.Parallel()
	gateway := newGateway(t, http.StatusOK,
		`{"id":2147483647,"name":"r.pdf","type":"application/pdf","size":5}`)
	store := newReceipts()
	response := attachThrough(store, gateway.URL, attachRequest("1", "file_id=2147483647"))
	assertJSON(t, response, http.StatusOK, attached)
	want := []string{"GET /file-vault/file/data?id=2147483647 Bearer tok-1"}
	if got := gateway.received(); !reflect.DeepEqual(got, want) {
		t.Errorf("file-vault requests = %q, want %q", got, want)
	}
	if len(store.attached) != 1 || store.attached[0].file.ID != 2147483647 {
		t.Errorf("attached = %+v, want file 2147483647", store.attached)
	}
}

// UP21
func TestAttachInvalidReceiptID(t *testing.T) {
	t.Parallel()
	for _, id := range []string{"abc", "1.5", "2147483648", "4294967297"} {
		t.Run(id, func(t *testing.T) {
			t.Parallel()
			store := newReceipts()
			assertError(t, send(store, attachRequest(id, "file_id=9")), http.StatusNotFound)
			assertNothingAttached(t, store)
		})
	}
}

// UP19, UP22, UP23
func TestAttachFileVaultAnswers(t *testing.T) {
	t.Parallel()
	const upstream = "upstream text"
	for _, test := range []struct {
		status       int
		body         string
		wantedStatus int
		want         string
	}{
		{404, `{"result":"error","message":"` + upstream + `"}`, 404, `{"error":"File not found."}`},
		{401, `{"result":"error","message":"` + upstream + `"}`, 401, unauthenticated},
		{500, upstream, 500, internalFailure},
		{502, upstream, 500, internalFailure},
		{422, `{"detail":"` + upstream + `"}`, 500, internalFailure},
		{200, upstream, 500, internalFailure},
	} {
		t.Run(strconv.Itoa(test.status), func(t *testing.T) {
			t.Parallel()
			gateway := newGateway(t, test.status, test.body)
			store := newReceipts()
			response := attachThrough(store, gateway.URL, attachRequest("1", "file_id=9"))
			// The exact body also proves that nothing from file-vault leaks.
			assertJSON(t, response, test.wantedStatus, test.want)
			assertNothingAttached(t, store)
		})
	}
}

// UP23
func TestAttachConnectionDropped(t *testing.T) {
	t.Parallel()
	gateway := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic(http.ErrAbortHandler) // Closes the connection without an answer.
	}))
	t.Cleanup(gateway.Close)
	for name, url := range map[string]string{"dropped": gateway.URL, "refused": unreachableURL} {
		t.Run(name, func(t *testing.T) {
			store := newReceipts()
			assertJSON(t, attachThrough(store, url, attachRequest("1", "file_id=9")),
				http.StatusInternalServerError, internalFailure)
			assertNothingAttached(t, store)
		})
	}
}

// UP24: synctest's fake clock makes the real timeout pass at once.
func TestAttachFileVaultHangs(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		transport := &hangingTransport{}
		files := newFileVault("http://gateway.invalid")
		files.client.Transport = transport
		store := newReceipts()
		recorder := httptest.NewRecorder()
		started := time.Now()
		newTestAPIWithFiles(store, acceptAll{}, files).
			ServeHTTP(recorder, authorized(attachRequest("1", "file_id=9")))
		if waited := time.Since(started); waited > requestTimeout {
			t.Errorf("the client waited %v, want at most %v", waited, requestTimeout)
		}
		assertJSON(t, recorder, http.StatusInternalServerError, internalFailure)
		if transport.left <= 0 || transport.left > requestTimeout {
			t.Errorf("time left = %v, want between 0 and %v", transport.left, requestTimeout)
		}
		assertNothingAttached(t, store)
	})
}
