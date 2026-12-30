package main

import (
	"fmt"
	"net/http"
	"testing"

	"receipt-manager/src/db"
)

// TC54, TC55, TC56. How the database counts is not tested here, because that needs Postgres.
func TestTooManyReceiptsOrFiles(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		request *http.Request
		err     error
		status  int
		want    string
	}{
		{"receipts", receiptForm(), db.ErrTooManyReceipts, 409, "You cannot have more receipts."},
		{"files", attachRequest("1", "file_id=9"), db.ErrTooManyFiles, 409,
			"The receipt cannot have more files."},
		{"no such receipt", attachRequest("1", "file_id=9"), db.ErrReceiptNotFound, 404,
			"Receipt not found."},
		{"wrapped", receiptForm(), fmt.Errorf("inserting: %w", db.ErrTooManyReceipts), 409,
			"You cannot have more receipts."},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			store := newReceipts()
			store.err = test.err
			assertJSON(t, send(store, test.request), test.status, `{"error":"`+test.want+`"}`)
			if calls := store.calls(); calls != 1 {
				t.Errorf("store calls = %d, want 1", calls)
			}
		})
	}
}
