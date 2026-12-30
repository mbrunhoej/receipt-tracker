package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"config-store/src/db"
)

// The cases are numbered per feature. Those of the metrics are marked "Metrics TC".

const testRootPath = "/api/config-store"

// Metrics TC1
func TestMetricsAreNotPublic(t *testing.T) {
	assertNoMetricsRoute(t, newTestAPI(newStore(), acceptAll{}), testRootPath)
}

// Metrics TC6, TC7
func TestRouteLabels(t *testing.T) {
	assertRouted(t, newTestAPI(newStore(), acceptAll{}), testRootPath, []routed{
		{"GET", "/", 200, "/"},
		{"POST", "/", 405, "/"},
		{"GET", "/system", 200, "/system"},
		{"HEAD", "/system", 200, "/system"},
		{"BREW", "/system", 405, "/system"},
		{"GET", "/settings", 200, "/settings"},
		{"PUT", "/settings", 422, "/settings"},
		{"BREW", "/settings", 405, "/settings"},
		{"GET", "/settings/", 404, "unmatched"},
		{"BREW", "/nowhere", 404, "unmatched"},
	})
}

// Metrics TC5
func TestSeriesAreBounded(t *testing.T) {
	assertBounded(t, newTestAPI(newStore(), tokenIsUser{}),
		func(i int) *http.Request {
			return withAuthorization(get(fmt.Sprintf("/settings?q=%d", i)), fmt.Sprintf("Bearer %d", i))
		},
		func(i int) *http.Request {
			return authorized(putSettingsForm(settingsForm(fmt.Sprintf("%d", 1200+i), fmt.Sprintf("%d", i))))
		},
		func(i int) *http.Request { return get(fmt.Sprintf("/path%d//x", i)) },
		func(i int) *http.Request { return httptest.NewRequest(fmt.Sprintf("BREW%d", i), "/system", nil) })
}

// Metrics TC18
func TestConcurrentHandlers(t *testing.T) {
	assertConcurrent(t, func() http.Handler { return newTestAPI(newStore(), acceptAll{}) })
}

// Metrics TC4
func TestMetricsHoldNoData(t *testing.T) {
	store := newStore()
	for range 2 {
		for _, request := range []*http.Request{
			putSettingsForm(settingsForm("6", "60")), putSettingsForm(settingsForm("marker-value", "6")),
			get("/settings?q=marker-query"), get("/marker-path"), get("/system?q=marker-query"),
		} {
			sendWith(store, tokenIsUser{}, withAuthorization(request, "Bearer marker-token"))
		}
		store.err = errors.New("marker-error") // For the second round.
	}
	assertHidden(t, "marker")
}

// Metrics TC13
func TestSaveResults(t *testing.T) {
	const missingComplaint = `reason="missing",setting="right_of_complaint_months"`
	for _, test := range []struct {
		name, form string
		err        error
		status     int
		result     string
		rejected   map[string]float64
	}{
		{"success", settingsForm("6", "60"), nil, 200, "success", nil},
		{"unreadable", "a=%zz", nil, 400, "unreadable", nil},
		{"invalid", warrantyField + "=1201", nil, 422, "invalid",
			map[string]float64{missingComplaint: 1, `reason="out_of_range",setting="warranty_months"`: 1}},
		{"store failure", settingsForm("6", "60"), errStore, 500, "error", nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := newStore()
			store.err = test.err
			before := scrape(t)
			if response := send(store, putSettingsForm(test.form)); response.Code != test.status {
				t.Errorf("status = %d, want %d", response.Code, test.status)
			}
			before.assertCounted(t, "settings_saves_total", map[string]float64{`result="` + test.result + `"`: 1})
			before.assertCounted(t, "settings_rejected_fields_total", test.rejected)
		})
	}
}

// Metrics TC13
func TestReadResultsAndSources(t *testing.T) {
	const complaint, warranty = `setting="right_of_complaint_months",`, `setting="warranty_months",`
	partly := newStore()
	partly.users = map[string]db.Settings{"7": {warrantyKey: "60"}}
	noSystem := savedSettings()
	noSystem.systemErr = errStore
	broken := savedSettings()
	broken.err = errStore
	unusable := savedSettings()
	unusable.users["7"][warrantyKey] = "x"
	for _, test := range []struct {
		name, path string
		store      *fakeStore
		read       string
		sources    map[string]float64
	}{
		{"system", "/system", newStore(), `result="success",scope="system"`, nil},
		{"system fails", "/system", broken, `result="error",scope="system"`, nil},
		{"defaults", "/settings", newStore(), `result="success",scope="user"`,
			map[string]float64{complaint + `source="default"`: 1, warranty + `source="default"`: 1}},
		{"own", "/settings", savedSettings(), `result="success",scope="user"`,
			map[string]float64{complaint + `source="user"`: 1, warranty + `source="user"`: 1}},
		{"one of each", "/settings", partly, `result="success",scope="user"`,
			map[string]float64{complaint + `source="default"`: 1, warranty + `source="user"`: 1}},
		{"user fails", "/settings", broken, `result="error",scope="user"`, nil},
		{"defaults fail", "/settings", noSystem, `result="error",scope="user"`, nil},
		{"unusable value", "/settings", unusable, `result="error",scope="user"`, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			before := scrape(t)
			send(test.store, get(test.path))
			before.assertCounted(t, "settings_reads_total", map[string]float64{test.read: 1})
			before.assertCounted(t, "settings_user_values_served_total", test.sources)
		})
	}
}

func TestSystemSettingValues(t *testing.T) {
	showSystemSettings(system(7, 31, 4294967295))
	got := scrape(t)
	for setting, want := range map[string]float64{
		complaintKey: 7, warrantyKey: 31, tokenKey: 4294967295, quotaKey: 500,
		accountsKey: 20,
	} {
		if value := got.series[`settings_system_value{setting="`+setting+`"}`]; value != want {
			t.Errorf("%s = %v, want %v", setting, value, want)
		}
	}
}
