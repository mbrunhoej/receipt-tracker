package main

import (
	"fmt"
	"math"
	"net/url"
	"strconv"

	"common/httpapi"
	"config-store/src/db"
)

// setting describes one setting. Every setting is a whole number from 0 to max.
type setting struct {
	// key is its name in the database. Never change it, or the stored values are lost.
	key string
	// field is its name in forms and responses.
	field string
	max   int64
}

// maxMonths limits the default periods. The web UI has the same limit.
const maxMonths = 1200

var (
	// The periods from the purchase to each deadline. The web UI fills in the dates of a new receipt
	// with them. 0 means that the date is left blank.
	rightOfComplaintMonths = setting{"right_of_complaint_months", "rightOfComplaintMonths", maxMonths}
	warrantyMonths         = setting{"warranty_months", "warrantyMonths", maxMonths}
	// tokenExpireSeconds is how long a user stays signed in. 0 means forever.
	tokenExpireSeconds = setting{"token_expire_seconds", "tokenExpireSeconds", math.MaxUint32}
	// storageQuotaMib is how much each user can store in file-vault. 0 means nothing.
	storageQuotaMib = setting{"storage_quota_mib", "storageQuotaMib", math.MaxUint32}
	// maxAccounts is how many users can register. 0 closes registration.
	maxAccounts = setting{"max_accounts", "maxAccounts", math.MaxUint32}
)

// userSettings are the ones each user can change. All of them must be in systemSettings too, which
// holds the value of a user who has not saved one.
var userSettings = []setting{rightOfComplaintMonths, warrantyMonths}

// systemSettings apply to the whole installation. Anyone can read them, so none may be a secret.
var systemSettings = []setting{
	rightOfComplaintMonths, warrantyMonths, tokenExpireSeconds, storageQuotaMib,
	maxAccounts,
}

func (s setting) parse(value string) (int64, bool) {
	number, err := strconv.ParseInt(value, 10, 64)
	return number, err == nil && number >= 0 && number <= s.max
}

// parseForm reads the given settings from a form. All of them are required.
func parseForm(settings []setting, form url.Values) (db.Settings, []httpapi.InvalidField) {
	parsed := db.Settings{}
	var problems []httpapi.InvalidField
	for _, s := range settings {
		if !form.Has(s.field) {
			settingsRejected.WithLabelValues(s.key, "missing").Inc()
			problems = append(problems, httpapi.MissingField("body", s.field))
			continue
		}
		value := httpapi.LastValue(form, s.field)
		number, ok := s.parse(value)
		if !ok {
			settingsRejected.WithLabelValues(s.key, "out_of_range").Inc()
			problems = append(problems, httpapi.InvalidField{
				Type:  "int_range",
				Loc:   []string{"body", s.field},
				Msg:   fmt.Sprintf("Input should be a whole number from 0 to %d", s.max),
				Input: value,
			})
			continue
		}
		parsed[s.key] = strconv.FormatInt(number, 10)
	}
	return parsed, problems
}

// respond makes the response with the given settings. Each value comes from the first source that
// has it. It is an error if none has, or if the value is not valid.
func respond(settings []setting, sources ...db.Settings) (map[string]any, error) {
	response := map[string]any{"status": "success"}
	for _, s := range settings {
		value, found := "", false
		for _, source := range sources {
			if value, found = source[s.key]; found {
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("setting %s is not stored", s.key)
		}
		number, ok := s.parse(value)
		if !ok {
			return nil, fmt.Errorf("the stored value of setting %s is not valid: %q", s.key, value)
		}
		response[s.field] = number
	}
	return response, nil
}
