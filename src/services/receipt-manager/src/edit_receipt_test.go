package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"receipt-manager/src/db"
)

const (
	saved          = `{"success":true}`
	noSuchFile     = `{"error":"File not found."}`
	deleteOfFile9  = "DELETE /file-vault/file?id=9 Bearer tok-1"
	deletedByVault = `{"result":"success"}`
)

func updateRequest(path, form string) *http.Request {
	request := httptest.NewRequest(http.MethodPut, path, strings.NewReader(form))
	request.Header.Set("Content-Type", formType)
	return request
}

func removeRequest(receiptID, fileID string) *http.Request {
	return httptest.NewRequest(http.MethodDelete, "/receipt/"+receiptID+"/files/"+fileID, nil)
}

func storedFile(id int32) db.File {
	return db.File{ID: id, Name: "r.pdf", Type: "application/pdf", Size: 5}
}

// editableReceipts returns a store in which user 7 owns receipts 1 (files 9 and 10) and 3 (file
// 11), and user 8 owns receipt 2 (file 20). Receipt 1 has every value.
func editableReceipts() *fakeStore {
	first := ownedReceipt(1, "7", "Kettle")
	first.Shop = pointer("Shop")
	first.PurchaseDate = day(2026, time.January, 2)
	first.RightOfComplaintExpiration = day(2026, time.March, 4)
	first.WarrantyExpiration = day(2028, time.May, 6)
	first.CreatedAt = day(2025, time.July, 8)
	first.Files = []db.File{storedFile(9), storedFile(10)}
	second := ownedReceipt(2, "8", "Lamp")
	second.Files = []db.File{storedFile(20)}
	third := ownedReceipt(3, "7", "Chair")
	third.Files = []db.File{storedFile(11)}
	return &fakeStore{receipts: []db.Receipt{first, second, third}}
}

// currentForm returns the form that leaves receipt 1 of editableReceipts as it is.
func currentForm() url.Values {
	return url.Values{
		"name": {"Kettle"}, "boughtAt": {"Shop"}, "purchaseDate": {"2026-01-02"},
		"rightOfComplaintExpiration": {"2026-03-04"}, "warrantyExpiration": {"2028-05-06"},
	}
}

// assertReceipts compares everything stored, so a change to any other receipt is noticed too.
func assertReceipts(t *testing.T, store *fakeStore, want []db.Receipt) {
	t.Helper()
	if !reflect.DeepEqual(store.receipts, want) {
		got, _ := json.Marshal(store.receipts)
		wanted, _ := json.Marshal(want)
		t.Errorf("receipts = %s, want %s", got, wanted)
	}
	if len(store.inserted) != 0 {
		t.Errorf("inserted = %+v, want nothing", store.inserted)
	}
}

func assertUnchanged(t *testing.T, store *fakeStore) {
	t.Helper()
	assertReceipts(t, store, editableReceipts().receipts)
}

func assertReceived(t *testing.T, gateway *fakeGateway, want ...string) {
	t.Helper()
	if got := gateway.received(); !slices.Equal(got, want) {
		t.Errorf("file-vault requests = %q, want %q", got, want)
	}
}

// ED1
func TestUpdateReceipt(t *testing.T) {
	t.Parallel()
	store := editableReceipts()
	form := url.Values{
		"name": {"Teapot"}, "boughtAt": {"Market"}, "purchaseDate": {"2026-02-03"},
		"rightOfComplaintExpiration": {"2026-04-05"}, "warrantyExpiration": {"2029-06-07"},
	}
	response := send(store, updateRequest("/receipt/1", form.Encode()))
	assertJSON(t, response, http.StatusOK, saved)
	want := editableReceipts().receipts
	want[0].NewReceipt = db.NewReceipt{
		OwnerID: "7", Name: "Teapot", Shop: pointer("Market"),
		PurchaseDate:               day(2026, time.February, 3),
		RightOfComplaintExpiration: day(2026, time.April, 5),
		WarrantyExpiration:         day(2029, time.June, 7),
	}
	assertReceipts(t, store, want)
}

// ED2
func TestUpdateOnlyName(t *testing.T) {
	t.Parallel()
	store := editableReceipts()
	form := currentForm()
	form.Set("name", "Teapot")
	response := send(store, updateRequest("/receipt/1", form.Encode()))
	assertJSON(t, response, http.StatusOK, saved)
	want := editableReceipts().receipts
	want[0].Name = "Teapot"
	assertReceipts(t, store, want)
}

// dateTargets returns a pointer to each date of the receipt by the name of its form field.
func dateTargets(receipt *db.Receipt) map[string]**time.Time {
	return map[string]**time.Time{
		"purchaseDate":               &receipt.PurchaseDate,
		"rightOfComplaintExpiration": &receipt.RightOfComplaintExpiration,
		"warrantyExpiration":         &receipt.WarrantyExpiration,
	}
}

// ED3
func TestUpdateClearsFields(t *testing.T) {
	t.Parallel()
	for _, field := range []string{
		"purchaseDate", "rightOfComplaintExpiration", "warrantyExpiration", "boughtAt",
	} {
		for _, omitted := range []bool{false, true} {
			store := editableReceipts()
			form := currentForm()
			form.Set(field, "")
			if omitted {
				form.Del(field)
			}
			response := send(store, updateRequest("/receipt/1", form.Encode()))
			assertJSON(t, response, http.StatusOK, saved)
			want := editableReceipts().receipts
			if field == "boughtAt" {
				want[0].Shop = nil
			} else {
				*dateTargets(&want[0])[field] = nil
			}
			assertReceipts(t, store, want)
		}
	}
}

// ED4
func TestUpdateAddsDate(t *testing.T) {
	t.Parallel()
	for field := range dateFields(db.NewReceipt{}) {
		store := editableReceipts()
		form := url.Values{"name": {"Chair"}, field: {"2026-03-01"}}
		response := send(store, updateRequest("/receipt/3", form.Encode()))
		assertJSON(t, response, http.StatusOK, saved)
		want := editableReceipts().receipts
		*dateTargets(&want[2])[field] = day(2026, time.March, 1)
		assertReceipts(t, store, want)
	}
}

// ED5
func TestUpdateWithoutName(t *testing.T) {
	t.Parallel()
	for name, request := range map[string]*http.Request{
		"absent":       updateRequest("/receipt/1", "boughtAt=Market"),
		"empty":        updateRequest("/receipt/1", "name=&boughtAt=Market"),
		"query string": updateRequest("/receipt/1?name=Teapot", ""),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := editableReceipts()
			assertJSON(t, send(store, request), http.StatusUnprocessableEntity, missingName)
			assertStoreUnused(t, store)
			assertUnchanged(t, store)
		})
	}
}

// ED6
func TestUpdateName(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, value string
		valid       bool
	}{
		{"60 two-byte letters", strings.Repeat("é", 60), true},
		{"61 characters", strings.Repeat("a", 61), false},
		{"NUL", "a\x00b", false},
		{"invalid UTF-8", "a\xffb", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			store := editableReceipts()
			form := currentForm()
			form.Set("name", test.value)
			response := send(store, updateRequest("/receipt/1", form.Encode()))
			if !test.valid {
				assertError(t, response, http.StatusBadRequest)
				assertStoreUnused(t, store)
				assertUnchanged(t, store)
				return
			}
			assertJSON(t, response, http.StatusOK, saved)
			want := editableReceipts().receipts
			want[0].Name = test.value
			assertReceipts(t, store, want)
		})
	}
}

// ED7
func TestUpdateDates(t *testing.T) {
	t.Parallel()
	for field := range dateFields(db.NewReceipt{}) {
		for _, value := range []string{
			"2026-02-30", "abc", "2026-03-01T23:30:00-05:00", "2028-02-29",
		} {
			t.Run(field+"="+value, func(t *testing.T) {
				t.Parallel()
				store := editableReceipts()
				form := currentForm()
				form.Set(field, value)
				response := send(store, updateRequest("/receipt/1", form.Encode()))
				if value != "2028-02-29" {
					assertError(t, response, http.StatusBadRequest)
					assertStoreUnused(t, store)
					assertUnchanged(t, store)
					return
				}
				assertJSON(t, response, http.StatusOK, saved)
				want := editableReceipts().receipts
				*dateTargets(&want[0])[field] = day(2028, time.February, 29)
				assertReceipts(t, store, want)
			})
		}
	}
}

// ED8: replaces the local time zone, so it must not run in parallel.
func TestUpdateIgnoresLocalTimeZone(t *testing.T) {
	previous := time.Local
	t.Cleanup(func() { time.Local = previous })
	for _, zone := range []string{"America/New_York", "Asia/Tokyo"} {
		location, err := time.LoadLocation(zone)
		if err != nil {
			t.Fatal(err)
		}
		time.Local = location
		for field := range dateFields(db.NewReceipt{}) {
			store := editableReceipts()
			form := currentForm()
			form.Set(field, "2026-03-01")
			response := send(store, updateRequest("/receipt/1", form.Encode()))
			assertJSON(t, response, http.StatusOK, saved)
			date := dateFields(store.receipts[0].NewReceipt)[field]
			if date == nil || date.Format(time.RFC3339) != "2026-03-01T00:00:00Z" {
				t.Errorf("%s in %s = %v, want 2026-03-01T00:00:00Z", field, zone, date)
			}
		}
	}
}

// ED9
func TestUpdateToPastDeadlines(t *testing.T) {
	t.Parallel()
	store := editableReceipts()
	response := send(store, updateRequest("/receipt/1", "name=Kettle&boughtAt=Shop"+
		"&purchaseDate=2020-01-02&rightOfComplaintExpiration=2001-01-01"+
		"&warrantyExpiration=1999-12-31"))
	assertJSON(t, response, http.StatusOK, saved)
	want := editableReceipts().receipts
	want[0].PurchaseDate = day(2020, time.January, 2)
	want[0].RightOfComplaintExpiration = day(2001, time.January, 1)
	want[0].WarrantyExpiration = day(1999, time.December, 31)
	assertReceipts(t, store, want)
}

// ED10
func TestUpdateUnavailableReceipt(t *testing.T) {
	t.Parallel()
	store := editableReceipts()
	missing := send(store, updateRequest("/receipt/99", "name=Teapot"))
	assertJSON(t, missing, http.StatusNotFound, `{"error":"Receipt not found."}`)
	for name, request := range map[string]*http.Request{
		"other user's":         updateRequest("/receipt/2", "name=Teapot"),
		"owner in the request": updateRequest("/receipt/2?owner_id=8", "name=Teapot&owner_id=8"),
	} {
		response := send(store, request)
		if response.Code != missing.Code || response.Body.String() != missing.Body.String() {
			t.Errorf("%s: got %d %s, want the answer for a missing receipt: %d %s",
				name, response.Code, response.Body, missing.Code, missing.Body)
		}
	}
	assertUnchanged(t, store)
}

// ED11
func TestUpdateIgnoresOwnerInRequest(t *testing.T) {
	t.Parallel()
	store := editableReceipts()
	form := currentForm()
	form.Set("name", "Teapot")
	form.Set("owner_id", "8")
	response := send(store, updateRequest("/receipt/1?owner_id=8", form.Encode()))
	assertJSON(t, response, http.StatusOK, saved)
	want := editableReceipts().receipts
	want[0].Name = "Teapot"
	assertReceipts(t, store, want)
}

// ED12
func TestUpdateInvalidID(t *testing.T) {
	t.Parallel()
	for _, id := range []string{"abc", "1.5", "2147483648", "4294967297"} {
		store := editableReceipts()
		response := send(store, updateRequest("/receipt/"+id, "name=Teapot"))
		assertJSON(t, response, http.StatusNotFound, `{"error":"Receipt not found."}`)
		assertUnchanged(t, store)
	}
}

// ED13
func TestRemoveFile(t *testing.T) {
	t.Parallel()
	gateway := newGateway(t, http.StatusOK, deletedByVault)
	store := editableReceipts()
	response := attachThrough(store, gateway.URL, removeRequest("1", "9"))
	assertJSON(t, response, http.StatusOK, saved)
	assertReceived(t, gateway, deleteOfFile9)
	want := editableReceipts().receipts
	want[0].Files = []db.File{storedFile(10)}
	assertReceipts(t, store, want)
}

// ED14
func TestRemoveSharedFile(t *testing.T) {
	t.Parallel()
	gateway := newGateway(t, http.StatusOK, deletedByVault)
	store := editableReceipts()
	store.receipts[2].Files = []db.File{storedFile(9)}
	response := attachThrough(store, gateway.URL, removeRequest("1", "9"))
	assertJSON(t, response, http.StatusOK, saved)
	assertReceived(t, gateway)
	want := editableReceipts().receipts
	want[0].Files = []db.File{storedFile(10)}
	want[2].Files = []db.File{storedFile(9)}
	assertReceipts(t, store, want)
}

// ED14, ED16, ED17
func TestRemoveUnavailableFile(t *testing.T) {
	t.Parallel()
	missing := send(editableReceipts(), removeRequest("99", "9"))
	assertJSON(t, missing, http.StatusNotFound, noSuchFile)
	for name, request := range map[string]*http.Request{
		"on another own receipt":     removeRequest("1", "11"),
		"other user's receipt":       removeRequest("2", "20"),
		"other user's file":          removeRequest("1", "20"),
		"receipt id is text":         removeRequest("abc", "9"),
		"receipt id is 2^31":         removeRequest("2147483648", "9"),
		"receipt id would wrap to 1": removeRequest("4294967297", "9"),
		"receipt id would wrap to 9": removeRequest("4294967305", "9"),
		"file id is text":            removeRequest("1", "abc"),
		"file id is 2^31":            removeRequest("1", "2147483648"),
		"file id would wrap to 9":    removeRequest("1", "4294967305"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			gateway := newGateway(t, http.StatusOK, deletedByVault)
			store := editableReceipts()
			response := attachThrough(store, gateway.URL, request)
			if response.Code != missing.Code || response.Body.String() != missing.Body.String() {
				t.Errorf("got %d %s, want the answer for a missing receipt: %d %s",
					response.Code, response.Body, missing.Code, missing.Body)
			}
			assertReceived(t, gateway)
			assertUnchanged(t, store)
		})
	}
}

// ED15
func TestRemoveFileVaultAnswers(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name         string
		status       int
		wantedStatus int
		want         string
	}{
		{"401", 401, http.StatusUnauthorized, unauthenticated},
		{"404", 404, http.StatusInternalServerError, internalFailure},
		{"500", 500, http.StatusInternalServerError, internalFailure},
		{"502", 502, http.StatusInternalServerError, internalFailure},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			gateway := newGateway(t, test.status, "upstream text")
			store := editableReceipts()
			// The exact body also proves that nothing from file-vault leaks.
			response := attachThrough(store, gateway.URL, removeRequest("1", "9"))
			assertJSON(t, response, test.wantedStatus, test.want)
			assertUnchanged(t, store)

			gateway.answer(http.StatusOK, deletedByVault)
			response = attachThrough(store, gateway.URL, removeRequest("1", "9"))
			assertJSON(t, response, http.StatusOK, saved)
			assertReceived(t, gateway, deleteOfFile9, deleteOfFile9)
			if hasFile(store.receipts[0], 9) {
				t.Error("the file is still attached after the retry")
			}
		})
	}
}

// ED15
func TestRemoveFileVaultUnreachable(t *testing.T) {
	t.Parallel()
	store := editableReceipts()
	response := attachThrough(store, unreachableURL, removeRequest("1", "9"))
	assertJSON(t, response, http.StatusInternalServerError, internalFailure)
	assertUnchanged(t, store)
}

// ED15: synctest's fake clock makes the real timeout pass at once.
func TestRemoveFileVaultHangs(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		transport := &hangingTransport{}
		files := newFileVault("http://gateway.invalid")
		files.client.Transport = transport
		store := editableReceipts()
		recorder := httptest.NewRecorder()
		started := time.Now()
		newTestAPIWithFiles(store, acceptAll{}, files).
			ServeHTTP(recorder, authorized(removeRequest("1", "9")))
		if waited := time.Since(started); waited >= requestTimeout {
			t.Errorf("the client waited %v, want less than %v", waited, requestTimeout)
		}
		assertJSON(t, recorder, http.StatusInternalServerError, internalFailure)
		assertUnchanged(t, store)
	})
}

// detachFails is a store in which only removing the link fails.
type detachFails struct {
	*fakeStore
}

func (detachFails) DetachFile(context.Context, string, int32, int32) error {
	return errStore
}

// ED15
func TestRemoveFileDetachFails(t *testing.T) {
	t.Parallel()
	gateway := newGateway(t, http.StatusOK, deletedByVault)
	store := editableReceipts()
	recorder := httptest.NewRecorder()
	newTestAPIWithFiles(detachFails{store}, acceptAll{}, newFileVault(gateway.URL)).
		ServeHTTP(recorder, authorized(removeRequest("1", "9")))
	assertJSON(t, recorder, http.StatusInternalServerError, internalFailure)
	assertUnchanged(t, store)

	response := attachThrough(store, gateway.URL, removeRequest("1", "9"))
	assertJSON(t, response, http.StatusOK, saved)
	assertReceived(t, gateway, deleteOfFile9, deleteOfFile9)
	want := editableReceipts().receipts
	want[0].Files = []db.File{storedFile(10)}
	assertReceipts(t, store, want)
}

// ED18: TestStoreCallsHaveDeadline covers only the first store call of a removal.
func TestRemoveFileCallsHaveDeadline(t *testing.T) {
	t.Parallel()
	store := editableReceipts()
	assertJSON(t, send(store, removeRequest("1", "9")), http.StatusOK, saved)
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

// ED18
func TestEditRejectedTokenBeforeValidation(t *testing.T) {
	t.Parallel()
	for name, request := range map[string]*http.Request{
		"invalid date":       updateRequest("/receipt/1", "name=Kettle&purchaseDate=abc"),
		"missing name":       updateRequest("/receipt/1", "boughtAt=Shop"),
		"invalid receipt id": updateRequest("/receipt/abc", "name=Kettle"),
		"invalid file id":    removeRequest("1", "abc"),
		// Rename TC10
		"blank file name":           renameRequest("1", "9", " "),
		"invalid file id to rename": renameRequest("1", "abc", "kettle.pdf"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			gateway := newGateway(t, http.StatusUnauthorized, "")
			store := editableReceipts()
			response := sendThrough(store, gateway.URL, authorized(request))
			assertJSON(t, response, http.StatusUnauthorized, unauthenticated)
			assertStoreUnused(t, store)
		})
	}
}

// ED18: replaces the default logger, so it must not run in parallel.
func TestEditLogsHaveNoToken(t *testing.T) {
	logs := captureLogs(t)
	const token = "very-secret-token"
	failing := newGateway(t, http.StatusInternalServerError, "")
	for _, scenario := range []struct {
		store   receiptStore
		files   userFiles
		request *http.Request
	}{
		{editableReceipts(), everyFile{}, updateRequest("/receipt/1", "name=Teapot")},
		{&fakeStore{err: errStore}, everyFile{}, updateRequest("/receipt/1", "name=Teapot")},
		{editableReceipts(), everyFile{}, removeRequest("1", "9")},
		{&fakeStore{err: errStore}, everyFile{}, removeRequest("1", "9")},
		{detachFails{editableReceipts()}, everyFile{}, removeRequest("1", "9")},
		{editableReceipts(), newFileVault(failing.URL), removeRequest("1", "9")},
		{editableReceipts(), newFileVault(unreachableURL), removeRequest("1", "9")},
		// Rename TC10
		{editableReceipts(), everyFile{}, renameRequest("1", "9", "kettle.pdf")},
		{renameFails{editableReceipts()}, everyFile{}, renameRequest("1", "9", "kettle.pdf")},
		{editableReceipts(), newFileVault(failing.URL), renameRequest("1", "9", "kettle.pdf")},
		{editableReceipts(), newFileVault(unreachableURL), renameRequest("1", "9", "kettle.pdf")},
	} {
		newTestAPIWithFiles(scenario.store, acceptAll{}, scenario.files).ServeHTTP(
			httptest.NewRecorder(), withAuthorization(scenario.request, "Bearer "+token))
	}
	for _, message := range []string{
		"Receipt updated", "Updating a receipt failed", "File removed",
		"Looking up an attached file failed", "Detaching a file failed", "Deleting a file failed",
		"File renamed", "Renaming a file failed", "Renaming an attached file failed",
	} {
		if !strings.Contains(logs.String(), message) {
			t.Errorf("%q was not logged", message)
		}
	}
	if strings.Contains(logs.String(), token) {
		t.Error("the logs contain the token")
	}
}

// ED19, rename TC15
func TestEditPreflight(t *testing.T) {
	t.Parallel()
	const allowed = "https://receipt-tracker.lan"
	paths := map[string]string{
		http.MethodPut: "/receipt/1", http.MethodDelete: "/receipt/1/files/9",
		http.MethodPatch: "/receipt/1/files/9",
	}
	for method, path := range paths {
		for _, origin := range []string{allowed, "https://evil.example"} {
			request := httptest.NewRequest(http.MethodOptions, path, nil)
			request.Header.Set("Origin", origin)
			request.Header.Set("Access-Control-Request-Method", method)
			request.Header.Set("Access-Control-Request-Headers", "authorization")
			response := sendWith(&fakeStore{}, acceptAll{}, request)
			allowOrigin := response.Header().Get("Access-Control-Allow-Origin")
			if origin != allowed {
				if response.Code != http.StatusBadRequest || allowOrigin != "" {
					t.Errorf("%s from another origin: %d, Access-Control-Allow-Origin = %q",
						method, response.Code, allowOrigin)
				}
				continue
			}
			if response.Code != http.StatusOK || allowOrigin != allowed {
				t.Errorf("%s: %d, Access-Control-Allow-Origin = %q", method, response.Code, allowOrigin)
			}
			methods := response.Header().Get("Access-Control-Allow-Methods")
			if !slices.Contains(strings.Split(methods, ", "), method) {
				t.Errorf("Access-Control-Allow-Methods = %q, want %s in it", methods, method)
			}
		}
	}
}
