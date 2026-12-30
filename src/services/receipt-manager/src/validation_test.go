package main

import (
	"testing"
	"time"

	"receipt-manager/src/db"
)

// dateFields returns each date of a receipt by the name of its form field.
func dateFields(receipt db.NewReceipt) map[string]*time.Time {
	return map[string]*time.Time{
		"purchaseDate":               receipt.PurchaseDate,
		"rightOfComplaintExpiration": receipt.RightOfComplaintExpiration,
		"warrantyExpiration":         receipt.WarrantyExpiration,
	}
}

// TC22
func TestCreateReceiptDates(t *testing.T) {
	t.Parallel()
	tests := []struct {
		value string
		valid bool
	}{
		{"abc", false},
		{"2026-02-30", false},
		{"2026-02-29", false},
		{"2026-13-01", false},
		{"01/02/2026", false},
		{"0000-01-01", false},
		{"20260301", false},
		{"2026-03-01T23:30:00-05:00", false},
		{"2028-02-29", true},
		{"0001-01-01", true},
	}
	for field := range dateFields(db.NewReceipt{}) {
		for _, test := range tests {
			t.Run(field+"="+test.value, func(t *testing.T) {
				t.Parallel()
				store := &fakeStore{}
				response := send(store, receiptForm(field, test.value))
				if !test.valid {
					assertError(t, response, 400)
					assertStoreUnused(t, store)
					return
				}
				date := dateFields(storedReceipt(t, store, response))[field]
				if date == nil || date.Format(time.RFC3339) != test.value+"T00:00:00Z" {
					t.Errorf("stored %v, want midnight UTC on %s", date, test.value)
				}
			})
		}
	}
}

// TC23: replaces the local time zone, so it must not run in parallel.
func TestDatesIgnoreLocalTimeZone(t *testing.T) {
	previous := time.Local
	t.Cleanup(func() { time.Local = previous })
	for _, zone := range []string{"America/New_York", "Asia/Tokyo"} {
		t.Run(zone, func(t *testing.T) {
			location, err := time.LoadLocation(zone)
			if err != nil {
				t.Fatal(err)
			}
			time.Local = location
			for field := range dateFields(db.NewReceipt{}) {
				store := &fakeStore{}
				response := send(store, receiptForm(field, "2026-03-01"))
				date := dateFields(storedReceipt(t, store, response))[field]
				if date == nil || date.Format(time.RFC3339) != "2026-03-01T00:00:00Z" {
					t.Errorf("%s = %v, want 2026-03-01T00:00:00Z", field, date)
				}
			}
		})
	}
}
