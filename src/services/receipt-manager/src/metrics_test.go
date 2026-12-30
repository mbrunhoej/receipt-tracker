package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"receipt-manager/src/db"
)

// The cases are numbered per feature. Those of the metrics are marked "Metrics TC".

const testRootPath = "/api/receipt-manager"

// Metrics TC1
func TestMetricsAreNotPublic(t *testing.T) {
	assertNoMetricsRoute(t, newTestAPI(editableReceipts(), acceptAll{}), testRootPath)
}

// Metrics TC6, TC7
func TestRouteLabels(t *testing.T) {
	const file = "/receipt/{id}/files/{file_id}"
	assertRouted(t, newTestAPI(editableReceipts(), acceptAll{}), testRootPath, []routed{
		{"GET", "/", 200, "/"},
		{"POST", "/", 405, "/"},
		{"GET", "/receipt/count", 200, "/receipt/count"},
		{"PUT", "/receipt/count", 405, "/receipt/count"},
		{"GET", "/receipts", 200, "/receipts"},
		{"HEAD", "/receipts", 200, "/receipts"},
		{"BREW", "/receipts", 405, "/receipts"},
		{"POST", "/receipt", 422, "/receipt"},
		{"BREW", "/receipt", 405, "/receipt"},
		{"GET", "/receipt/1", 501, "/receipt/{id}"},
		{"PUT", "/receipt/1", 422, "/receipt/{id}"},
		{"BREW", "/receipt/1", 405, "/receipt/{id}"},
		{"POST", "/receipt/1/files", 422, "/receipt/{id}/files"},
		{"BREW", "/receipt/1/files", 405, "/receipt/{id}/files"},
		{"PATCH", "/receipt/1/files/9", 422, file},
		{"DELETE", "/receipt/1/files/99", 404, file},
		{"BREW", "/receipt/1/files/9", 405, file},
		{"GET", "/receipt/1/", 404, "unmatched"},
		{"BREW", "/nowhere", 404, "unmatched"},
	})
}

// Metrics TC5
func TestSeriesAreBounded(t *testing.T) {
	request := func(method, format string) func(i int) *http.Request {
		return func(i int) *http.Request {
			return authorized(httptest.NewRequest(method, fmt.Sprintf(format, i), nil))
		}
	}
	assertBounded(t, newTestAPI(editableReceipts(), acceptAll{}),
		request("GET", "/receipt/%d"), request("PUT", "/receipt/%d"), request("GET", "/receipts?start=%d"),
		request("DELETE", "/receipt/1/files/%d"), request("PATCH", "/receipt/%d/files/9"),
		request("GET", "/path%d//x"), request("GET", "/receipt/id%d"),
		func(i int) *http.Request { return httptest.NewRequest(fmt.Sprintf("BREW%d", i), "/receipt/1", nil) },
		func(i int) *http.Request {
			return authorized(receiptForm("name", fmt.Sprintf("Kettle %d", i), "boughtAt", fmt.Sprint(i)))
		})
}

// Metrics TC18
func TestConcurrentHandlers(t *testing.T) {
	assertConcurrent(t, func() http.Handler { return newTestAPI(editableReceipts(), acceptAll{}) })
}

// Metrics TC4
func TestMetricsHoldNoData(t *testing.T) {
	store := editableReceipts()
	store.receipts[0].Name, store.receipts[0].Shop = "marker-name", pointer("marker-shop")
	for range 2 {
		for _, request := range []*http.Request{
			receiptForm("name", "marker-name", "boughtAt", "marker-shop"),
			receiptForm("name", "marker-name", "purchaseDate", "marker-date"),
			updateRequest("/receipt/1", "name=marker-name"),
			updateRequest("/receipt/marker", "name=marker-name"),
			renameRequest("1", "9", "marker-file.pdf"), removeRequest("1", "9"),
			get("/receipts?q=marker-query"), get("/marker-path"),
		} {
			sendWith(store, acceptAll{}, withAuthorization(request, "Bearer marker-token"))
		}
		store.err = errors.New("marker-error") // For the second round.
	}
	assertHidden(t, "marker")
}

// Metrics TC13
func TestSaveResults(t *testing.T) {
	const full = "name=a&boughtAt=b&purchaseDate=2026-01-02&rightOfComplaintExpiration=2026-03-04&warrantyExpiration=2028-05-06"
	update := func(id, form string) *http.Request { return updateRequest("/receipt/"+id, form) }
	for _, test := range []struct {
		name     string
		request  *http.Request
		err      error
		status   int
		saved    string
		fields   []string
		rejected string
	}{
		{"create", postForm(full), nil, 200, "create",
			[]string{"shop", "purchase_date", "right_of_complaint", "warranty"}, ""},
		{"create with only a name", postForm("name=a"), nil, 200, "create", nil, ""},
		{"update", update("1", "name=a&warrantyExpiration=2028-05-06"), nil, 200, "update", []string{"warranty"}, ""},
		{"unreadable", postForm("a=%zz"), nil, 400, "", nil, "unreadable"},
		{"missing name", postForm("boughtAt=b"), nil, 422, "", nil, "missing_name"},
		{"invalid value", postForm("name=a&purchaseDate=x"), nil, 400, "", nil, "invalid_value"},
		{"missing receipt", update("99", "name=a"), nil, 404, "", nil, "not_found"},
		{"another user's receipt", update("2", "name=a"), nil, 404, "", nil, "not_found"},
		{"impossible id", update("x", "name=a"), nil, 404, "", nil, "not_found"},
		// TC54
		{"too many receipts", postForm(full), db.ErrTooManyReceipts, 409, "", nil, "too_many"},
		{"create with a store failure", postForm(full), errStore, 500, "", nil, ""},
		{"update with a store failure", update("1", full), errStore, 500, "", nil, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := editableReceipts()
			store.err = test.err
			before := scrape(t)
			if response := send(store, test.request); response.Code != test.status {
				t.Errorf("status = %d, want %d", response.Code, test.status)
			}
			saved, fields, rejected := map[string]float64{}, map[string]float64{}, map[string]float64{}
			if test.saved != "" {
				saved[`operation="`+test.saved+`"`] = 1
			}
			for _, field := range test.fields {
				fields[`field="`+field+`",operation="`+test.saved+`"`] = 1
			}
			if test.rejected != "" {
				rejected[`reason="`+test.rejected+`"`] = 1
			}
			before.assertCounted(t, "receipts_saved_total", saved)
			before.assertCounted(t, "receipts_saved_fields_total", fields)
			before.assertCounted(t, "receipts_rejected_total", rejected)
		})
	}
}

// Metrics TC13
func TestFileOperationResults(t *testing.T) {
	healthy := func(store *fakeStore) receiptStore { return store }
	for _, test := range []struct {
		name, vault string // The answer of file-vault.
		vaultStatus int
		store       func(*fakeStore) receiptStore
		request     *http.Request
		status      int
		operation   string
		broken      string
	}{
		{"attach", file9JSON, 200, healthy, attachRequest("3", "file_id=9"), 200, "attach", ""},
		{"attach to another user's receipt", file9JSON, 200, healthy, attachRequest("2", "file_id=9"), 404, "", ""},
		{"rename", "", 200, healthy, renameRequest("1", "9", "a.pdf"), 200, "rename", ""},
		{"rename fails in file-vault", "", 500, healthy, renameRequest("1", "9", "a.pdf"), 500, "", ""},
		{"rename fails in the store", "", 200, func(s *fakeStore) receiptStore { return renameFails{s} },
			renameRequest("1", "9", "a.pdf"), 500, "", "rename"},
		{"delete", "", 200, healthy, removeRequest("1", "9"), 200, "delete", ""},
		{"delete fails in file-vault", "", 500, healthy, removeRequest("1", "9"), 500, "", ""},
		{"delete fails in the store", "", 200, func(s *fakeStore) receiptStore { return detachFails{s} },
			removeRequest("1", "9"), 500, "", "delete"},
		{"detach a shared file", "", 500, shared(healthy), removeRequest("1", "9"), 200, "detach", ""},
		{"detach fails in the store", "", 500,
			shared(func(s *fakeStore) receiptStore { return detachFails{s} }), removeRequest("1", "9"), 500, "", ""},
		{"another user's file", "", 200, healthy, removeRequest("2", "20"), 404, "", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			vault := newFileVault(newGateway(t, test.vaultStatus, test.vault).URL)
			handler := newTestAPIWithFiles(test.store(editableReceipts()), acceptAll{}, vault)
			before, recorder := scrape(t), httptest.NewRecorder()
			handler.ServeHTTP(recorder, authorized(test.request))
			if recorder.Code != test.status {
				t.Errorf("status = %d, want %d", recorder.Code, test.status)
			}
			operations, inconsistencies := map[string]float64{}, map[string]float64{}
			if test.operation != "" {
				operations[`operation="`+test.operation+`"`] = 1
			}
			if test.broken != "" {
				inconsistencies[`operation="`+test.broken+`"`] = 1
			}
			before.assertCounted(t, "receipts_file_operations_total", operations)
			before.assertCounted(t, "receipts_file_inconsistencies_total", inconsistencies)
		})
	}
}

// shared puts file 9 on receipt 3 too.
func shared(next func(*fakeStore) receiptStore) func(*fakeStore) receiptStore {
	return func(store *fakeStore) receiptStore {
		store.receipts[2].Files = append(store.receipts[2].Files, storedFile(9))
		return next(store)
	}
}

func TestListSizeIsCounted(t *testing.T) {
	store := &fakeStore{receipts: []db.Receipt{
		ownedReceipt(1, "7", "a"), ownedReceipt(2, "7", "b"), ownedReceipt(3, "8", "c"),
	}}
	before := scrape(t)
	send(store, get("/receipts"))
	before.assertCounted(t, "receipts_list_size_count", map[string]float64{"": 1})
	before.assertCounted(t, "receipts_list_size_sum", map[string]float64{"": 2})
	store.err = errStore
	send(store, get("/receipts"))
	before.assertCounted(t, "receipts_list_size_count", map[string]float64{"": 1})
}
