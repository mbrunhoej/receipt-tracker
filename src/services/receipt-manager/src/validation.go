package main

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"common/httpapi"
	"receipt-manager/src/db"
)

// parseReceipt reads a receipt from form fields. Everything but the name may be blank.
func parseReceipt(form url.Values) (db.NewReceipt, error) {
	receipt := db.NewReceipt{Name: httpapi.LastValue(form, "name")}
	if err := validateText("name", receipt.Name, db.MaxNameLength); err != nil {
		return db.NewReceipt{}, err
	}
	// The form calls it boughtAt, the database and the responses call it shop.
	if shop := httpapi.LastValue(form, "boughtAt"); shop != "" {
		if err := validateText("boughtAt", shop, db.MaxShopLength); err != nil {
			return db.NewReceipt{}, err
		}
		receipt.Shop = &shop
	}
	for _, field := range []struct {
		name   string
		target **time.Time
	}{
		{"rightOfComplaintExpiration", &receipt.RightOfComplaintExpiration},
		{"warrantyExpiration", &receipt.WarrantyExpiration},
		{"purchaseDate", &receipt.PurchaseDate},
	} {
		value := httpapi.LastValue(form, field.name)
		if value == "" {
			continue
		}
		date, ok := parseDate(value)
		if !ok {
			return db.NewReceipt{}, fmt.Errorf("%s must be a date such as 2025-01-31.", field.name)
		}
		*field.target = &date
	}
	return receipt, nil
}

func validateText(field, value string, maxLength int) error {
	// Postgres can store neither of these.
	if !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
		return fmt.Errorf("%s contains characters that cannot be stored.", field)
	}
	// Postgres cuts off trailing spaces that do not fit, instead of rejecting them.
	if utf8.RuneCountInString(strings.TrimRight(value, " ")) > maxLength {
		return fmt.Errorf("%s must not be longer than %d characters.", field, maxLength)
	}
	return nil
}

// parseDate reads a date as midnight UTC.
func parseDate(value string) (time.Time, bool) {
	date, err := time.Parse(time.DateOnly, value)
	// Go accepts the year 0, which clients could not read back.
	return date, err == nil && date.Year() >= 1
}

// formatDate writes a time the way Python's isoformat does, which is what clients have always
// been sent.
func formatDate(t *time.Time) *string {
	if t == nil {
		return nil
	}
	layout := "2006-01-02T15:04:05-07:00"
	if t.Nanosecond() != 0 {
		layout = "2006-01-02T15:04:05.000000-07:00"
	}
	formatted := t.UTC().Format(layout)
	return &formatted
}

// parsePaging reads the start and amount query parameters. An absent one is nil.
func parsePaging(query url.Values) (start, amount *int64, problems []httpapi.InvalidField) {
	parse := func(name string) *int64 {
		if !query.Has(name) {
			return nil
		}
		value := httpapi.LastValue(query, name)
		problem := httpapi.InvalidField{Loc: []string{"query", name}, Input: value}
		number, err := strconv.ParseInt(value, 10, 64)
		switch {
		case err != nil:
			problem.Type = "int_parsing"
			problem.Msg = "Input should be a valid integer, unable to parse string as an integer"
		case number < 0:
			problem.Type = "greater_than_equal"
			problem.Msg = "Input should be greater than or equal to 0"
		default:
			return &number
		}
		problems = append(problems, problem)
		return nil
	}
	start, amount = parse("start"), parse("amount")
	return start, amount, problems
}

// parseFileID reads the file_id form field, which file-vault stores in a Postgres INTEGER.
func parseFileID(form url.Values) (int32, *httpapi.InvalidField) {
	if !form.Has("file_id") {
		field := httpapi.MissingField("body", "file_id")
		return 0, &field
	}
	value := httpapi.LastValue(form, "file_id")
	id, err := strconv.ParseInt(value, 10, 32)
	if err != nil {
		return 0, &httpapi.InvalidField{
			Type:  "int_parsing",
			Loc:   []string{"body", "file_id"},
			Msg:   "Input should be a valid 32-bit integer",
			Input: value,
		}
	}
	return int32(id), nil
}
