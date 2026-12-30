package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"config-store/src/db"
)

const (
	complaintField = "rightOfComplaintMonths"
	warrantyField  = "warrantyMonths"
	complaintKey   = "right_of_complaint_months"
	warrantyKey    = "warranty_months"
	tokenKey       = "token_expire_seconds"
	quotaKey       = "storage_quota_mib"
	accountsKey    = "max_accounts"
)

// writeConfigFile returns the path of a new configuration file.
func writeConfigFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// tokenYAML is a valid line for the token lifetime.
const tokenYAML = tokenKey + ": 3600\n"

// quotaYAML is a valid line for the storage quota.
const quotaYAML = quotaKey + ": 500\n"

// accountsYAML is a valid line for the number of accounts.
const accountsYAML = accountsKey + ": 20\n"

// configYAML also holds valid values for the other settings, so that a file never fails for those.
func configYAML(complaint, warranty string) string {
	return tokenYAML + quotaYAML + accountsYAML + fmt.Sprintf("receipt_defaults:\n  %s: %s\n  %s: %s\n",
		complaintKey, complaint, warrantyKey, warranty)
}

// loadFile loads the configuration with a file that has the given content. Its path is cut from
// the error, because it contains the test's name, which must not count as naming a key.
func loadFile(t *testing.T, content string) (db.Settings, error) {
	t.Helper()
	clearEnvironment(t)
	path := writeConfigFile(t, content)
	t.Setenv("CONFIG_FILE_PATH", path)
	config, err := loadConfiguration()
	if err != nil {
		err = errors.New(strings.ReplaceAll(err.Error(), path, ""))
	}
	return config.system, err
}

func assertErrorNames(t *testing.T, err error, key string) {
	t.Helper()
	if err == nil {
		t.Fatal("the file was accepted")
	}
	if !strings.Contains(err.Error(), key) {
		t.Errorf("error = %q, want %q in it", err, key)
	}
}

// ST1
func TestShippedDefaults(t *testing.T) {
	clearEnvironment(t)
	t.Chdir("..") // make run-config-store starts the service there.
	config, err := loadConfiguration()
	if err != nil {
		t.Fatal(err)
	}
	if want := system(12, 24, 3600); !maps.Equal(config.system, want) {
		t.Errorf("system settings = %v, want %v", config.system, want)
	}
}

// ST2
func TestDefaultsFromFile(t *testing.T) {
	for _, want := range [][2]int{{7, 31}, {0, 1200}, {1200, 0}} {
		t.Run(fmt.Sprint(want), func(t *testing.T) {
			got, err := loadFile(t, configYAML(strconv.Itoa(want[0]), strconv.Itoa(want[1])))
			if err != nil {
				t.Fatal(err)
			}
			if want := system(want[0], want[1], 3600); !maps.Equal(got, want) {
				t.Errorf("system settings = %v, want %v", got, want)
			}
		})
	}
}

// ST3
func TestUnreadableConfigFile(t *testing.T) {
	directory := t.TempDir()
	for name, path := range map[string]string{
		"does not exist": filepath.Join(directory, "missing.yaml"),
		"directory":      directory,
		"invalid YAML":   writeConfigFile(t, tokenYAML+quotaYAML+accountsYAML+"receipt_defaults: ["),
		"empty":          writeConfigFile(t, ""),
	} {
		t.Run(name, func(t *testing.T) {
			clearEnvironment(t)
			t.Setenv("CONFIG_FILE_PATH", path)
			_, err := loadConfiguration()
			if err == nil {
				t.Fatal("the file was accepted")
			}
			if !strings.Contains(err.Error(), path) {
				t.Errorf("error = %q, want %q in it", err, path)
			}
		})
	}
}

// ST3
func TestInvalidConfigFile(t *testing.T) {
	type invalidFile struct {
		name, content, key string
	}
	tests := []invalidFile{
		{"no receipt_defaults", tokenYAML + quotaYAML + accountsYAML, "receipt_defaults"},
		{
			"no right of complaint", tokenYAML + quotaYAML + accountsYAML + "receipt_defaults:\n  warranty_months: 24\n",
			complaintKey,
		},
		{
			"no warranty", tokenYAML + quotaYAML + accountsYAML + "receipt_defaults:\n  right_of_complaint_months: 12\n",
			warrantyKey,
		},
		{"unknown key", configYAML("12", "24") + "  warranty_moths: 24\n", "warranty_moths"},
		{"unknown top-level key", configYAML("12", "24") + "reminders: 1\n", "reminders"},
	}
	// The blank value is a key without one, which YAML reads as null.
	for _, value := range []string{"", "-1", "1201", "12.5", "abc"} {
		tests = append(tests,
			invalidFile{"right of complaint=" + value, configYAML(value, "24"), complaintKey},
			invalidFile{"warranty=" + value, configYAML("12", value), warrantyKey})
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := loadFile(t, test.content)
			assertErrorNames(t, err, test.key)
		})
	}
}

// TC1
func TestTokenExpireFromFile(t *testing.T) {
	valid := configYAML("12", "24")
	for _, want := range []int64{0, 60, 4294967295} {
		t.Run(fmt.Sprint(want), func(t *testing.T) {
			line := fmt.Sprintf("%s: %d\n", tokenKey, want)
			got, err := loadFile(t, strings.Replace(valid, tokenYAML, line, 1))
			if err != nil {
				t.Fatal(err)
			}
			if want := system(12, 24, want); !maps.Equal(got, want) {
				t.Errorf("system settings = %v, want %v", got, want)
			}
		})
	}
	invalid := map[string]string{
		"missing":        strings.Replace(valid, tokenYAML, "", 1),
		"nested":         strings.Replace(valid, tokenYAML, "", 1) + "  " + tokenYAML,
		"nested as well": valid + "  " + tokenYAML,
	}
	for _, value := range []string{"", "-1", "4294967296", "1.5", "abc", "1h"} {
		invalid["value "+value] = strings.Replace(valid, tokenYAML, tokenKey+": "+value+"\n", 1)
	}
	for name, content := range invalid {
		t.Run(name, func(t *testing.T) {
			_, err := loadFile(t, content)
			assertErrorNames(t, err, tokenKey)
		})
	}
}

// TC40
func TestStorageQuotaFromFile(t *testing.T) {
	valid := configYAML("12", "24")
	for _, want := range []string{"0", "1", "4294967295"} {
		t.Run(want, func(t *testing.T) {
			got, err := loadFile(t, strings.Replace(valid, quotaYAML, quotaKey+": "+want+"\n", 1))
			if err != nil {
				t.Fatal(err)
			}
			if got[quotaKey] != want {
				t.Errorf("quota = %q, want %q", got[quotaKey], want)
			}
		})
	}
	invalid := map[string]string{"missing": strings.Replace(valid, quotaYAML, "", 1)}
	for _, value := range []string{"", "-1", "1.5", "abc", "4294967296"} {
		invalid["value "+value] = strings.Replace(valid, quotaYAML, quotaKey+": "+value+"\n", 1)
	}
	for name, content := range invalid {
		t.Run(name, func(t *testing.T) {
			_, err := loadFile(t, content)
			assertErrorNames(t, err, quotaKey)
		})
	}
}

// TC80
func TestAccountLimitFromFile(t *testing.T) {
	valid := configYAML("12", "24")
	for _, want := range []string{"0", "1", "4294967295"} {
		t.Run(want, func(t *testing.T) {
			got, err := loadFile(t, strings.Replace(valid, accountsYAML, accountsKey+": "+want+"\n", 1))
			if err != nil {
				t.Fatal(err)
			}
			if got[accountsKey] != want {
				t.Errorf("accounts = %q, want %q", got[accountsKey], want)
			}
		})
	}
	invalid := map[string]string{"missing": strings.Replace(valid, accountsYAML, "", 1)}
	for _, value := range []string{"", "-1", "1.5", "abc", "4294967296"} {
		invalid["value "+value] = strings.Replace(valid, accountsYAML, accountsKey+": "+value+"\n", 1)
	}
	for name, content := range invalid {
		t.Run(name, func(t *testing.T) {
			_, err := loadFile(t, content)
			assertErrorNames(t, err, accountsKey)
		})
	}
}

// tokenIsUser replaces the token check and takes the token itself as the user's id.
type tokenIsUser struct{}

func (tokenIsUser) ValidateToken(_ context.Context, token string) (string, error) {
	return token, nil
}

// sendAs sends the request as the given user.
func sendAs(
	userID string, store settingsStore, request *http.Request,
) *httptest.ResponseRecorder {
	return sendWith(store, tokenIsUser{}, withAuthorization(request, "Bearer "+userID))
}

func putRequest(path, contentType, body string) *http.Request {
	return formRequest(http.MethodPut, path, contentType, body)
}

func putSettingsForm(body string) *http.Request {
	return putRequest("/settings", formType, body)
}

func settingsForm(complaint, warranty string) string {
	return url.Values{complaintField: {complaint}, warrantyField: {warranty}}.Encode()
}

func assertSettings(
	t *testing.T, response *httptest.ResponseRecorder, complaint, warranty int,
) {
	t.Helper()
	assertJSON(t, response, http.StatusOK, fmt.Sprintf(
		`{"status":"success","rightOfComplaintMonths":%d,"warrantyMonths":%d}`, complaint, warranty))
}

// savedSettings returns a store in which user 7 has saved 6 and 60.
func savedSettings() *fakeStore {
	store := newStore()
	store.users = map[string]db.Settings{"7": months(6, 60)}
	return store
}

// ST4
func TestSettingsNotSaved(t *testing.T) {
	t.Parallel()
	store := &fakeStore{system: system(7, 31, 3600)}
	assertSettings(t, sendAs("7", store, get("/settings")), 7, 31)
	if len(store.users) != 0 {
		t.Errorf("settings were stored: %v", store.users)
	}
}

// ST5
func TestSavedSettings(t *testing.T) {
	t.Parallel()
	store := newStore()
	store.users = map[string]db.Settings{"7": months(0, 36)}
	assertSettings(t, sendAs("7", store, get("/settings")), 0, 36)
}

// ST6
func TestSaveSettings(t *testing.T) {
	t.Parallel()
	multipartType, multipartForm := multipartBody(t,
		[][2]string{{complaintField, "6"}, {warrantyField, "60"}})
	for name, first := range map[string]*http.Request{
		"urlencoded": putSettingsForm(settingsForm("6", "60")),
		"multipart":  putRequest("/settings", multipartType, multipartForm),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := newStore()
			assertSettings(t, sendAs("7", store, first), 6, 60)
			assertSettings(t, sendAs("7", store, get("/settings")), 6, 60)
			second := putSettingsForm(settingsForm("0", "1200"))
			assertSettings(t, sendAs("7", store, second), 0, 1200)
			assertSettings(t, sendAs("7", store, get("/settings")), 0, 1200)
		})
	}
}

// assertStillSaved checks that nothing reached the store and that user 7 still has 6 and 60.
func assertStillSaved(t *testing.T, store *fakeStore) {
	t.Helper()
	assertStoreUnused(t, store)
	assertSettings(t, sendAs("7", store, get("/settings")), 6, 60)
}

// ST7
func TestSaveSettingsInvalid(t *testing.T) {
	t.Parallel()
	type invalidRequest struct {
		name    string
		request *http.Request
		fields  []string
	}
	both := []string{complaintField, warrantyField}
	tests := []invalidRequest{
		{"no " + complaintField, putSettingsForm(warrantyField + "=24"), both[:1]},
		{"no " + warrantyField, putSettingsForm(complaintField + "=12"), both[1:]},
		{"both bad", putSettingsForm(settingsForm("abc", "-1")), both},
		{"empty body", putSettingsForm(""), both},
		{"query only", putRequest("/settings?"+settingsForm("1", "2"), formType, ""), both},
	}
	for _, value := range []string{"", "abc", "1.5", "-1", "1201", "99999999999999999999"} {
		tests = append(tests,
			invalidRequest{complaintField + "=" + value, putSettingsForm(settingsForm(value, "24")), both[:1]},
			invalidRequest{warrantyField + "=" + value, putSettingsForm(settingsForm("12", value)), both[1:]})
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			store := savedSettings()
			response := sendAs("7", store, test.request)
			if response.Code != http.StatusUnprocessableEntity {
				t.Errorf("status = %d, want 422", response.Code)
			}
			var body struct {
				Detail []struct {
					Loc []string `json:"loc"`
				} `json:"detail"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatalf("%v: %s", err, response.Body)
			}
			var got, want [][]string
			for _, detail := range body.Detail {
				got = append(got, detail.Loc)
			}
			for _, field := range test.fields {
				want = append(want, []string{"body", field})
			}
			slices.SortFunc(got, slices.Compare[[]string])
			if !reflect.DeepEqual(got, want) {
				t.Errorf("detail names %q, want %q", got, want)
			}
			assertStillSaved(t, store)
		})
	}
}

// ST8
func TestSaveSettingsUnreadableBody(t *testing.T) {
	t.Parallel()
	large := settingsForm("1", "2") + "&other=" + strings.Repeat("a", 64<<10)
	for _, test := range []struct {
		name, body string
		status     int
	}{
		{"bad percent-encoding", settingsForm("1", "2") + "&other=%zz", http.StatusBadRequest},
		{"large", large, http.StatusRequestEntityTooLarge},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			store := savedSettings()
			assertError(t, sendAs("7", store, putSettingsForm(test.body)), test.status)
			assertStillSaved(t, store)
		})
	}
}

// ST9
func TestOnlyOwnSettings(t *testing.T) {
	t.Parallel()
	store := savedSettings()
	assertSettings(t, sendAs("8", store, get("/settings")), 12, 24)
	put := putRequest("/settings?owner_id=7", formType, settingsForm("1", "2")+"&owner_id=7")
	assertSettings(t, sendAs("8", store, put), 1, 2)
	assertSettings(t, sendAs("8", store, get("/settings")), 1, 2)
	assertSettings(t, sendAs("7", store, get("/settings")), 6, 60)
}

// ST10: protectedRequests covers the other requests, and ST11.
func TestInvalidSettingsWithRejectedToken(t *testing.T) {
	t.Parallel()
	gateway := newGateway(t, http.StatusUnauthorized, "")
	store := newStore()
	response := sendThrough(store, gateway.URL, authorized(putSettingsForm(settingsForm("abc", ""))))
	assertJSON(t, response, http.StatusUnauthorized, unauthenticated)
	assertStoreUnused(t, store)
}

// ST12
func TestSettingsMethods(t *testing.T) {
	t.Parallel()
	for _, method := range []string{http.MethodPost, http.MethodDelete} {
		t.Run(method, func(t *testing.T) {
			t.Parallel()
			store := newStore()
			response := send(store, httptest.NewRequest(method, "/settings", nil))
			assertJSON(t, response, http.StatusMethodNotAllowed, `{"detail":"Method Not Allowed"}`)
			if got := response.Header().Get("Allow"); got != "GET, HEAD, PUT" {
				t.Errorf("Allow = %q, want GET, HEAD, PUT", got)
			}
			assertStoreUnused(t, store)
		})
	}
	t.Run(http.MethodHead, func(t *testing.T) {
		t.Parallel()
		response := send(newStore(), httptest.NewRequest(http.MethodHead, "/settings", nil))
		if response.Code != http.StatusOK {
			t.Errorf("status = %d, want 200", response.Code)
		}
	})
}

// TC7
func TestEachSettingFallsBackOnItsOwn(t *testing.T) {
	t.Parallel()
	store := newStore()
	store.users = map[string]db.Settings{"7": {warrantyKey: "60"}, "8": {complaintKey: "0"}}
	assertSettings(t, sendAs("7", store, get("/settings")), 12, 60)
	assertSettings(t, sendAs("8", store, get("/settings")), 0, 24)
}

// TC8: one handler serves every request, so a remembered value is noticed.
func TestSystemAndUserSettingsAreIndependent(t *testing.T) {
	t.Parallel()
	store := newStore()
	handler := newTestAPI(store, tokenIsUser{})
	as := func(userID string, request *http.Request) *httptest.ResponseRecorder {
		return serve(handler, withAuthorization(request, "Bearer "+userID))
	}
	assertSettings(t, as("7", putSettingsForm(settingsForm("6", "60"))), 6, 60)
	assertSystem(t, as("7", get("/system")), 12, 24, 3600)
	assertSettings(t, as("8", get("/settings")), 12, 24)

	store.setSystem(system(1, 2, 60))
	assertSettings(t, as("7", get("/settings")), 6, 60)
	assertSettings(t, as("8", get("/settings")), 1, 2)
}

// TC8b
func TestInvalidStoredUserSetting(t *testing.T) {
	t.Parallel()
	for _, key := range []string{complaintKey, warrantyKey} {
		for _, value := range []string{"", "abc", "-1", "1201"} {
			t.Run(key+"="+value, func(t *testing.T) {
				t.Parallel()
				store := savedSettings()
				store.users["7"][key] = value
				response := sendAs("7", store, get("/settings"))
				assertJSON(t, response, http.StatusInternalServerError, internalFailure)
			})
		}
	}
}

// TC8b
func TestBrokenSystemSettingAndUserSettings(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		key   string
		saved db.Settings // The user's own value for the broken setting, if it has one.
		want  [2]int
	}{
		{complaintKey, db.Settings{complaintKey: "6"}, [2]int{6, 24}},
		{warrantyKey, db.Settings{warrantyKey: "60"}, [2]int{12, 60}},
		{tokenKey, nil, [2]int{12, 24}},
	} {
		missing, invalid := newStore(), newStore()
		delete(missing.system, test.key)
		invalid.system[test.key] = "abc"
		for name, store := range map[string]*fakeStore{"missing": missing, "invalid": invalid} {
			t.Run(test.key+" "+name, func(t *testing.T) {
				t.Parallel()
				store.users = map[string]db.Settings{"7": test.saved}
				assertSettings(t, sendAs("7", store, get("/settings")), test.want[0], test.want[1])
				if test.key == tokenKey {
					return
				}
				response := sendAs("8", store, get("/settings")) // Has saved nothing.
				assertJSON(t, response, http.StatusInternalServerError, internalFailure)
			})
		}
	}
}
