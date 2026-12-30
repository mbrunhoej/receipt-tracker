package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	_ "time/tzdata" // The time zone tests must not depend on the machine.

	"common/authentication"
	"receipt-manager/src/db"
)

const (
	formType       = "application/x-www-form-urlencoded"
	storeErrorText = "connection to postgres-internal refused"
	created        = `{"success":true,"id":42}` // The id fakeStore gives every new receipt.
	missingName    = `{"detail":[{"type":"missing","loc":["body","name"],"msg":"Field required","input":null}]}`
)

var errStore = errors.New(storeErrorText)

type attachment struct {
	ownerID   string
	receiptID int32
	file      db.File
}

// fakeStore replaces the database. Like it, it returns only the owner's receipts.
type fakeStore struct {
	mu        sync.Mutex
	receipts  []db.Receipt
	err       error
	inserted  []db.NewReceipt
	attached  []attachment // Only the successful ones.
	owners    []string     // One for every call.
	paging    [][2]*int64
	deadlines []time.Duration
}

func (s *fakeStore) record(ctx context.Context, ownerID string) {
	s.owners = append(s.owners, ownerID)
	s.deadlines = append(s.deadlines, timeLeft(ctx))
}

func (s *fakeStore) calls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.owners)
}

func (s *fakeStore) owned(ownerID string) []db.Receipt {
	var owned []db.Receipt
	for _, receipt := range s.receipts {
		if receipt.OwnerID == ownerID {
			owned = append(owned, receipt)
		}
	}
	return owned
}

func (s *fakeStore) CountReceipts(ctx context.Context, ownerID string) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.record(ctx, ownerID)
	return int64(len(s.owned(ownerID))), s.err
}

func (s *fakeStore) ListReceipts(
	ctx context.Context, ownerID string, start, amount *int64,
) ([]db.Receipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.record(ctx, ownerID)
	s.paging = append(s.paging, [2]*int64{start, amount})
	return s.owned(ownerID), s.err
}

func (s *fakeStore) InsertReceipt(ctx context.Context, receipt db.NewReceipt) (int32, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.record(ctx, receipt.OwnerID)
	s.inserted = append(s.inserted, receipt)
	return 42, s.err
}

// AttachFile keeps one link per file, as the database does.
func (s *fakeStore) AttachFile(
	ctx context.Context, ownerID string, receiptID int32, file db.File,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.record(ctx, ownerID)
	if s.err != nil {
		return s.err
	}
	for i := range s.receipts {
		receipt := &s.receipts[i]
		if receipt.ID != receiptID || receipt.OwnerID != ownerID {
			continue
		}
		s.attached = append(s.attached, attachment{ownerID, receiptID, file})
		if !slices.Contains(receipt.Files, file) {
			receipt.Files = append(receipt.Files, file)
		}
		return nil
	}
	return db.ErrReceiptNotFound
}

// find returns the owner's receipt, or nil.
func (s *fakeStore) find(ownerID string, id int32) *db.Receipt {
	for i := range s.receipts {
		if s.receipts[i].ID == id && s.receipts[i].OwnerID == ownerID {
			return &s.receipts[i]
		}
	}
	return nil
}

func (s *fakeStore) UpdateReceipt(ctx context.Context, id int32, receipt db.NewReceipt) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.record(ctx, receipt.OwnerID)
	if s.err != nil {
		return s.err
	}
	found := s.find(receipt.OwnerID, id)
	if found == nil {
		return db.ErrReceiptNotFound
	}
	found.NewReceipt = receipt
	return nil
}

func hasFile(receipt db.Receipt, fileID int32) bool {
	return slices.ContainsFunc(receipt.Files, func(file db.File) bool { return file.ID == fileID })
}

func (s *fakeStore) IsFileShared(
	ctx context.Context, ownerID string, receiptID, fileID int32,
) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.record(ctx, ownerID)
	if s.err != nil {
		return false, s.err
	}
	if found := s.find(ownerID, receiptID); found == nil || !hasFile(*found, fileID) {
		return false, db.ErrFileNotAttached
	}
	return slices.ContainsFunc(s.receipts, func(receipt db.Receipt) bool {
		return receipt.ID != receiptID && hasFile(receipt, fileID)
	}), nil
}

// RenameFile renames the file on all of the owner's receipts, as the database does.
func (s *fakeStore) RenameFile(
	ctx context.Context, ownerID string, fileID int32, name string,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.record(ctx, ownerID)
	if s.err != nil {
		return s.err
	}
	for _, receipt := range s.owned(ownerID) {
		for i := range receipt.Files {
			if receipt.Files[i].ID == fileID {
				receipt.Files[i].Name = name
			}
		}
	}
	return nil
}

func (s *fakeStore) DetachFile(
	ctx context.Context, ownerID string, receiptID, fileID int32,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.record(ctx, ownerID)
	if s.err != nil {
		return s.err
	}
	if found := s.find(ownerID, receiptID); found != nil {
		found.Files = slices.DeleteFunc(found.Files, func(file db.File) bool {
			return file.ID == fileID
		})
	}
	return nil
}

// acceptAll replaces the token check and says every token belongs to user 7.
type acceptAll struct{}

func (acceptAll) ValidateToken(context.Context, string) (string, error) {
	return "7", nil
}

// everyFile replaces file-vault and says that every file exists and belongs to the user.
type everyFile struct{}

func (everyFile) findFile(_ context.Context, _ string, id int32) (db.File, error) {
	return db.File{ID: id, Name: "r.pdf", Type: "application/pdf", Size: 5}, nil
}

func (everyFile) renameFile(context.Context, string, int32, string) error {
	return nil
}

func (everyFile) deleteFile(context.Context, string, int32) error {
	return nil
}

func newTestAPI(store receiptStore, tokens authentication.TokenValidator) http.Handler {
	return newTestAPIWithFiles(store, tokens, everyFile{})
}

func newTestAPIWithFiles(
	store receiptStore, tokens authentication.TokenValidator, files userFiles,
) http.Handler {
	config := configuration{rootPath: "/api/receipt-manager", version: "1.2.3"}
	return newAPI(config, store, tokens, files)
}

func sendWith(
	store receiptStore, tokens authentication.TokenValidator, request *http.Request,
) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	newTestAPI(store, tokens).ServeHTTP(recorder, request)
	return recorder
}

// send sends the request as user 7.
func send(store receiptStore, request *http.Request) *httptest.ResponseRecorder {
	return sendWith(store, acceptAll{}, authorized(request))
}

func authorized(request *http.Request) *http.Request {
	return withAuthorization(request, "Bearer tok-1")
}

func get(path string) *http.Request {
	return httptest.NewRequest(http.MethodGet, path, nil)
}

func postRequest(path, contentType, body string) *http.Request {
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	request.Header.Set("Content-Type", contentType)
	return request
}

func postForm(body string) *http.Request {
	return postRequest("/receipt", formType, body)
}

// receiptForm returns a form with a valid name and the given fields.
func receiptForm(fields ...string) *http.Request {
	form := url.Values{"name": {"Kettle"}}
	for i := 0; i < len(fields); i += 2 {
		form.Set(fields[i], fields[i+1])
	}
	return postForm(form.Encode())
}

func multipartBody(t *testing.T, fields [][2]string) (contentType, body string) {
	t.Helper()
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	for _, field := range fields {
		if err := writer.WriteField(field[0], field[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return writer.FormDataContentType(), buffer.String()
}

func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var logs bytes.Buffer
	previous := slog.Default()
	options := &slog.HandlerOptions{Level: slog.LevelDebug}
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, options)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &logs
}

func decode(t *testing.T, body string) any {
	t.Helper()
	var value any
	if err := json.Unmarshal([]byte(body), &value); err != nil {
		t.Fatalf("body is not JSON: %v: %q", err, body)
	}
	return value
}

func assertJSON(t *testing.T, response *httptest.ResponseRecorder, status int, want string) {
	t.Helper()
	if response.Code != status {
		t.Errorf("status = %d, want %d", response.Code, status)
	}
	if got := response.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
	if got := decode(t, response.Body.String()); !reflect.DeepEqual(got, decode(t, want)) {
		t.Errorf("body = %s, want %s", response.Body, want)
	}
}

// assertError checks for a JSON body with a non-empty error.
func assertError(t *testing.T, response *httptest.ResponseRecorder, status int) {
	t.Helper()
	if response.Code != status {
		t.Errorf("status = %d, want %d", response.Code, status)
	}
	body, _ := decode(t, response.Body.String()).(map[string]any)
	if message, _ := body["error"].(string); message == "" {
		t.Errorf("body has no error message: %s", response.Body)
	}
}

func assertStoreUnused(t *testing.T, store *fakeStore) {
	t.Helper()
	if calls := store.calls(); calls != 0 {
		t.Errorf("store calls = %d, want 0", calls)
	}
}

// storedReceipt checks for success and exactly one insert, and returns what was inserted.
func storedReceipt(
	t *testing.T, store *fakeStore, response *httptest.ResponseRecorder,
) db.NewReceipt {
	t.Helper()
	assertJSON(t, response, http.StatusOK, created)
	if len(store.inserted) != 1 {
		t.Fatalf("inserts = %d, want 1", len(store.inserted))
	}
	return store.inserted[0]
}

func pointer[T any](value T) *T {
	return &value
}

func day(year int, month time.Month, day int) *time.Time {
	return pointer(time.Date(year, month, day, 0, 0, 0, 0, time.UTC))
}

func ownedReceipt(id int32, ownerID, name string) db.Receipt {
	return db.Receipt{ID: id, NewReceipt: db.NewReceipt{OwnerID: ownerID, Name: name}}
}

// listed returns the receipts in a successful list response.
func listed(t *testing.T, response *httptest.ResponseRecorder) []map[string]any {
	t.Helper()
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body %s", response.Code, response.Body)
	}
	var body struct {
		Receipts []map[string]any `json:"receipts"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body.Receipts
}

// TC9, TC14: one handler serves both users, so a fixed or remembered owner is noticed.
func TestOnlyOwnReceipts(t *testing.T) {
	t.Parallel()
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("Authorization") {
		case "Bearer tok-7":
			_, _ = io.WriteString(w, `{"active":true,"id":"7"}`)
		case "Bearer tok-8":
			_, _ = io.WriteString(w, `{"active":true,"id":"8"}`)
		default:
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	t.Cleanup(gateway.Close)
	store := &fakeStore{receipts: []db.Receipt{
		ownedReceipt(1, "7", "a"), ownedReceipt(2, "8", "b"),
		ownedReceipt(3, "7", "c"), ownedReceipt(4, "7", "d"),
	}}
	handler := newTestAPI(store, authentication.NewIntrospector(gateway.URL))
	sendAs := func(user string, request *http.Request) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, withAuthorization(request, "Bearer tok-"+user))
		return recorder
	}

	for _, test := range []struct {
		user  string
		ids   []any
		count string
	}{
		{"7", []any{1.0, 3.0, 4.0}, `{"status":"success","count":3}`},
		{"8", []any{2.0}, `{"status":"success","count":1}`},
	} {
		var ids []any
		for _, receipt := range listed(t, sendAs(test.user, get("/receipts"))) {
			ids = append(ids, receipt["id"])
			if receipt["owner_id"] != test.user {
				t.Errorf("user %s got a receipt of %v", test.user, receipt["owner_id"])
			}
		}
		if !reflect.DeepEqual(ids, test.ids) {
			t.Errorf("ids for user %s = %v, want %v", test.user, ids, test.ids)
		}
		assertJSON(t, sendAs(test.user, get("/receipt/count")), http.StatusOK, test.count)
	}
	if want := []string{"7", "7", "8", "8"}; !reflect.DeepEqual(store.owners, want) {
		t.Errorf("owners = %q, want %q", store.owners, want)
	}

	var stored []string
	for _, user := range []string{"7", "8"} {
		assertJSON(t, sendAs(user, postForm("name=Kettle")), http.StatusOK, created)
	}
	for _, receipt := range store.inserted {
		stored = append(stored, receipt.OwnerID)
	}
	if want := []string{"7", "8"}; !reflect.DeepEqual(stored, want) {
		t.Errorf("stored owners = %q, want %q", stored, want)
	}
}

// TC10
func TestOwnerInRequestIsIgnored(t *testing.T) {
	t.Parallel()
	for name, request := range map[string]*http.Request{
		"form and query": postRequest("/receipt?owner_id=8", formType, "name=Kettle&owner_id=8"),
		"list query":     get("/receipts?owner_id=8"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := &fakeStore{}
			if response := send(store, request); response.Code != http.StatusOK {
				t.Errorf("status = %d, want 200", response.Code)
			}
			if !reflect.DeepEqual(store.owners, []string{"7"}) {
				t.Errorf("owners = %q, want only 7", store.owners)
			}
		})
	}
}

// TC11, TC12
func TestListResponse(t *testing.T) {
	t.Parallel()
	newYork, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	full := db.Receipt{
		ID:         12,
		Identifier: pointer("abc"),
		CreatedAt:  pointer(time.Date(2026, time.March, 1, 5, 20, 30, 123456000, newYork)),
		UpdatedAt:  day(2026, time.March, 2),
		NewReceipt: db.NewReceipt{
			OwnerID: "7", Name: "Kettle", Shop: pointer("Shop"),
			PurchaseDate:               pointer(time.Date(2026, time.February, 28, 19, 0, 0, 0, newYork)),
			RightOfComplaintExpiration: day(2026, time.March, 4),
			WarrantyExpiration:         day(1, time.January, 1),
		},
	}
	// The ids are not sorted, to show that the store's order is kept.
	store := &fakeStore{receipts: []db.Receipt{full, ownedReceipt(5, "7", "Lamp")}}
	assertJSON(t, send(store, get("/receipts")), http.StatusOK, `{"status":"success","receipts":[
		{
			"id":12, "owner_id":"7", "name":"Kettle", "shop":"Shop", "identifier":"abc",
			"purchaseDate":"2026-03-01T00:00:00+00:00",
			"rightOfComplaintExpiration":"2026-03-04T00:00:00+00:00",
			"warrantyExpiration":"0001-01-01T00:00:00+00:00",
			"created_at":"2026-03-01T10:20:30.123456+00:00",
			"updated_at":"2026-03-02T00:00:00+00:00", "files":[]
		},
		{
			"id":5, "owner_id":"7", "name":"Lamp", "shop":null, "identifier":null,
			"purchaseDate":null, "rightOfComplaintExpiration":null, "warrantyExpiration":null,
			"created_at":null, "updated_at":null, "files":[]
		}
	]}`)
}

// UP15
func TestListFiles(t *testing.T) {
	t.Parallel()
	withFiles := ownedReceipt(1, "7", "Kettle")
	// The ids are not sorted, to show that the store's order is kept.
	withFiles.Files = []db.File{
		{ID: 10, Name: "photo.jpg", Type: "image/jpeg", Size: 6},
		{ID: 9, Name: "r.pdf", Type: "application/pdf", Size: 5},
	}
	store := &fakeStore{receipts: []db.Receipt{withFiles, ownedReceipt(2, "7", "Lamp")}}
	receipts := listed(t, send(store, get("/receipts")))
	if len(receipts) != 2 {
		t.Fatalf("receipts = %v, want 2", receipts)
	}
	for i, want := range []string{
		`[{"id":10,"name":"photo.jpg","type":"image/jpeg","size":6},
			{"id":9,"name":"r.pdf","type":"application/pdf","size":5}]`,
		`[]`,
	} {
		if got := receipts[i]["files"]; !reflect.DeepEqual(got, decode(t, want)) {
			t.Errorf("files of receipt %d = %v, want %s", i+1, got, want)
		}
	}
}

// TC13
func TestNoReceipts(t *testing.T) {
	t.Parallel()
	list := `{"status":"success","receipts":[]}`
	assertJSON(t, send(&fakeStore{}, get("/receipts")), http.StatusOK, list)
	count := `{"status":"success","count":0}`
	assertJSON(t, send(&fakeStore{}, get("/receipt/count")), http.StatusOK, count)
}

func TestPaging(t *testing.T) {
	t.Parallel()
	tests := []struct {
		query         string
		start, amount *int64
	}{
		// TC15
		{"", nil, nil},
		{"?start=10&amount=20", pointer(int64(10)), pointer(int64(20))},
		{"?start=0&amount=0", pointer(int64(0)), pointer(int64(0))},
		{"?start=3", pointer(int64(3)), nil},
		{"?amount=4", nil, pointer(int64(4))},
		// TC42
		{"?start=1&start=10&amount=abc&amount=5", pointer(int64(10)), pointer(int64(5))},
	}
	for _, test := range tests {
		t.Run(test.query, func(t *testing.T) {
			t.Parallel()
			store := &fakeStore{}
			listed(t, send(store, get("/receipts"+test.query)))
			want := [][2]*int64{{test.start, test.amount}}
			if !reflect.DeepEqual(store.paging, want) {
				got, _ := json.Marshal(store.paging)
				wanted, _ := json.Marshal(want)
				t.Errorf("paging = %s, want %s", got, wanted)
			}
		})
	}
}

func TestPagingInvalid(t *testing.T) {
	t.Parallel()
	type problem struct {
		Type string   `json:"type"`
		Loc  []string `json:"loc"`
	}
	parsing := func(name string) problem { return problem{"int_parsing", []string{"query", name}} }
	negative := func(name string) problem {
		return problem{"greater_than_equal", []string{"query", name}}
	}
	tests := []struct {
		query string
		want  []problem
	}{
		// TC16
		{"start=abc", []problem{parsing("start")}},
		{"amount=1.5", []problem{parsing("amount")}},
		{"start=", []problem{parsing("start")}},
		{"start=abc&amount=1.5", []problem{parsing("start"), parsing("amount")}},
		// TC17
		{"start=-1", []problem{negative("start")}},
		{"amount=-1", []problem{negative("amount")}},
	}
	for _, test := range tests {
		t.Run(test.query, func(t *testing.T) {
			t.Parallel()
			store := &fakeStore{}
			response := send(store, get("/receipts?"+test.query))
			if response.Code != http.StatusUnprocessableEntity {
				t.Errorf("status = %d, want 422", response.Code)
			}
			var body struct {
				Detail []problem `json:"detail"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(body.Detail, test.want) {
				t.Errorf("detail = %v, want %v", body.Detail, test.want)
			}
			assertStoreUnused(t, store)
		})
	}
}

func TestCreateReceipt(t *testing.T) {
	t.Parallel()
	fields := [][2]string{
		{"name", "Kettle"}, {"boughtAt", "Shop"}, {"purchaseDate", "2026-01-02"},
		{"rightOfComplaintExpiration", "2026-03-04"}, {"warrantyExpiration", "2028-05-06"},
	}
	form := url.Values{}
	for _, field := range fields {
		form.Set(field[0], field[1])
	}
	multipartType, multipartForm := multipartBody(t, fields)
	full := db.NewReceipt{
		OwnerID: "7", Name: "Kettle", Shop: pointer("Shop"),
		PurchaseDate:               day(2026, time.January, 2),
		RightOfComplaintExpiration: day(2026, time.March, 4),
		WarrantyExpiration:         day(2028, time.May, 6),
	}
	nameOnly := db.NewReceipt{OwnerID: "7", Name: "Kettle"}
	tests := []struct {
		name    string
		request *http.Request
		want    db.NewReceipt
	}{
		// TC18, UP14
		{"urlencoded", postForm(form.Encode()), full},
		// TC19
		{"multipart", postRequest("/receipt", multipartType, multipartForm), full},
		// TC20
		{
			"blank optional fields",
			receiptForm("boughtAt", "", "purchaseDate", "", "rightOfComplaintExpiration", "",
				"warrantyExpiration", ""),
			nameOnly,
		},
		{"absent optional fields", receiptForm(), nameOnly},
		// TC24
		{
			"past deadlines, warranty before purchase",
			receiptForm("purchaseDate", "2020-01-02", "rightOfComplaintExpiration", "2001-01-01",
				"warrantyExpiration", "1999-12-31"),
			db.NewReceipt{
				OwnerID: "7", Name: "Kettle",
				PurchaseDate:               day(2020, time.January, 2),
				RightOfComplaintExpiration: day(2001, time.January, 1),
				WarrantyExpiration:         day(1999, time.December, 31),
			},
		},
		// TC42
		{
			"repeated fields",
			postForm("name=First&name=Kettle&boughtAt=Other&boughtAt=Shop" +
				"&purchaseDate=abc&purchaseDate=2026-01-02"),
			db.NewReceipt{
				OwnerID: "7", Name: "Kettle", Shop: pointer("Shop"),
				PurchaseDate: day(2026, time.January, 2),
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			store := &fakeStore{}
			got := storedReceipt(t, store, send(store, test.request))
			if !reflect.DeepEqual(got, test.want) {
				gotJSON, _ := json.Marshal(got)
				wantJSON, _ := json.Marshal(test.want)
				t.Errorf("stored %s, want %s", gotJSON, wantJSON)
			}
		})
	}
}

// ST14: the web UI fills in the default deadlines, not this service.
func TestReceiptDatesAreNotFilledIn(t *testing.T) {
	t.Parallel()
	store := &fakeStore{}
	response := send(store, receiptForm("purchaseDate", "2026-03-15"))
	want := db.NewReceipt{OwnerID: "7", Name: "Kettle", PurchaseDate: day(2026, 3, 15)}
	if got := storedReceipt(t, store, response); !reflect.DeepEqual(got, want) {
		t.Errorf("stored %+v, want %+v", got, want)
	}
}

// TC21
func TestCreateReceiptWithoutName(t *testing.T) {
	t.Parallel()
	for name, request := range map[string]*http.Request{
		"absent":       postForm("boughtAt=Shop"),
		"empty":        postForm("name="),
		"query string": postRequest("/receipt?name=Kettle", formType, ""),
		"JSON body":    postRequest("/receipt", "application/json", `{"name":"Kettle"}`),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := &fakeStore{}
			assertJSON(t, send(store, request), http.StatusUnprocessableEntity, missingName)
			assertStoreUnused(t, store)
		})
	}
}

// TC25, TC26
func TestCreateReceiptText(t *testing.T) {
	t.Parallel()
	const special = `Kjøleskap & <b> "50%"`
	tests := []struct {
		name, field, value string
		valid              bool
	}{
		{"name of 60", "name", strings.Repeat("a", 60), true},
		{"name of 61", "name", strings.Repeat("a", 61), false},
		{"name of 60 two-byte letters", "name", strings.Repeat("é", 60), true},
		{"name of 60 and spaces", "name", strings.Repeat("a", 60) + "   ", true},
		{"shop of 100", "boughtAt", strings.Repeat("a", 100), true},
		{"shop of 101", "boughtAt", strings.Repeat("a", 101), false},
		{"special name", "name", special, true},
		{"special shop", "boughtAt", special, true},
		{"spaces as name", "name", "   ", true},
		{"spaces as shop", "boughtAt", "   ", true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			store := &fakeStore{}
			response := send(store, receiptForm(test.field, test.value))
			if !test.valid {
				assertError(t, response, http.StatusBadRequest)
				assertStoreUnused(t, store)
				return
			}
			receipt := storedReceipt(t, store, response)
			got := &receipt.Name
			if test.field == "boughtAt" {
				got = receipt.Shop
			}
			if got == nil || *got != test.value {
				t.Errorf("stored %+v, want %s %q", receipt, test.field, test.value)
			}
		})
	}
}

func TestCreateReceiptUnreadableBody(t *testing.T) {
	t.Parallel()
	large := strings.Repeat("a", 64<<10+1)
	largeType, largeForm := multipartBody(t, [][2]string{{"name", "Kettle"}, {"boughtAt", large}})
	smallType, smallForm := multipartBody(t, [][2]string{{"name", "Kettle"}, {"boughtAt", "Shop"}})
	truncated := smallForm[:strings.Index(smallForm, "Shop")+2]
	tests := []struct {
		name    string
		request *http.Request
		status  int
	}{
		// TC27
		{"NUL in name", postForm("name=a%00b"), http.StatusBadRequest},
		{"NUL in shop", postForm("name=Kettle&boughtAt=a%00b"), http.StatusBadRequest},
		{"invalid UTF-8 in name", postForm("name=a%FFb"), http.StatusBadRequest},
		{"invalid UTF-8 in shop", postForm("name=Kettle&boughtAt=a%FFb"), http.StatusBadRequest},
		// TC29
		{"bad percent-encoding", postForm("name=Kettle&boughtAt=a%zz"), http.StatusBadRequest},
		{
			"truncated multipart", postRequest("/receipt", smallType, truncated),
			http.StatusBadRequest,
		},
		{"large urlencoded", receiptForm("boughtAt", large), http.StatusRequestEntityTooLarge},
		{
			"large multipart", postRequest("/receipt", largeType, largeForm),
			http.StatusRequestEntityTooLarge,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			store := &fakeStore{}
			assertError(t, send(store, test.request), test.status)
			assertStoreUnused(t, store)
		})
	}
}

// TC30
func TestGetReceipt(t *testing.T) {
	t.Parallel()
	for _, id := range []string{"1", "999999", "abc"} {
		t.Run(id, func(t *testing.T) {
			t.Parallel()
			store := &fakeStore{receipts: []db.Receipt{ownedReceipt(1, "7", "Kettle")}}
			want := `{"error":"Not implemented."}`
			assertJSON(t, send(store, get("/receipt/"+id)), http.StatusNotImplemented, want)
			assertStoreUnused(t, store)
		})
	}
}

// storeRequests returns a valid request for every route that uses the store.
func storeRequests() map[string]*http.Request {
	requests := protectedRequests()
	delete(requests, "get")
	return requests
}

// TC32, UP14, UP25: assertJSON compares the whole body, so neither the store's error nor an id can
// be in it.
func TestStoreErrors(t *testing.T) {
	t.Parallel()
	for name, request := range storeRequests() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			response := send(&fakeStore{err: errStore}, request)
			assertJSON(t, response, http.StatusInternalServerError, internalFailure)
		})
	}
}

// TC33
func TestStoreCallsHaveDeadline(t *testing.T) {
	t.Parallel()
	for name, request := range storeRequests() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := &fakeStore{}
			send(store, request)
			if len(store.deadlines) != 1 {
				t.Fatalf("store calls = %d, want 1", len(store.deadlines))
			}
			if left := store.deadlines[0]; left <= 0 || left > requestTimeout {
				t.Errorf("time left = %v, want between 0 and %v", left, requestTimeout)
			}
		})
	}
}

// TC35
func TestRoot(t *testing.T) {
	t.Parallel()
	gateway := newGateway(t, http.StatusUnauthorized, "")
	store := &fakeStore{err: errStore}
	want := `{"version":"1.2.3","root_path":"/api/receipt-manager"}`
	response := sendWith(store, authentication.NewIntrospector(gateway.URL), get("/"))
	assertJSON(t, response, http.StatusOK, want)
	assertStoreUnused(t, store)
	if got := gateway.received(); len(got) != 0 {
		t.Errorf("introspection was called: %q", got)
	}
}

// TC36
func TestRootPath(t *testing.T) {
	t.Parallel()
	for _, prefix := range []string{"", "/api/receipt-manager"} {
		t.Run(prefix, func(t *testing.T) {
			t.Parallel()
			store := &fakeStore{receipts: []db.Receipt{ownedReceipt(1, "7", "Kettle")}}
			receipts := listed(t, send(store, get(prefix+"/receipts")))
			if len(receipts) != 1 || receipts[0]["name"] != "Kettle" {
				t.Errorf("receipts = %v, want one named Kettle", receipts)
			}
			want := `{"status":"success","count":1}`
			assertJSON(t, send(store, get(prefix+"/receipt/count")), http.StatusOK, want)
			response := send(store, postRequest(prefix+"/receipt", formType, "name=Lamp"))
			if got := storedReceipt(t, store, response); got.Name != "Lamp" {
				t.Errorf("stored name = %q, want Lamp", got.Name)
			}
		})
	}
}

// TC37
func TestUnknownRoutes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		method, path string
		status       int
		detail       string
		allow        string
	}{
		{http.MethodGet, "/nope", http.StatusNotFound, "Not Found", ""},
		{http.MethodGet, "/receipts/", http.StatusNotFound, "Not Found", ""},
		// TC15: config-store has these now.
		{http.MethodGet, "/settings", http.StatusNotFound, "Not Found", ""},
		{http.MethodPut, "/settings", http.StatusNotFound, "Not Found", ""},
		{http.MethodPost, "/receipts", http.StatusMethodNotAllowed, "Method Not Allowed", "GET, HEAD"},
		{http.MethodGet, "/receipt", http.StatusMethodNotAllowed, "Method Not Allowed", "POST"},
		{
			http.MethodGet, "/receipt/1/files", http.StatusMethodNotAllowed, "Method Not Allowed",
			"POST",
		},
		{
			http.MethodDelete, "/receipt/1", http.StatusMethodNotAllowed, "Method Not Allowed",
			"GET, HEAD, PUT",
		},
		{
			// Rename TC15
			http.MethodPut, "/receipt/1/files/9", http.StatusMethodNotAllowed, "Method Not Allowed",
			"DELETE, PATCH",
		},
		{
			http.MethodPost, "/receipt/count", http.StatusMethodNotAllowed, "Method Not Allowed",
			"GET, HEAD",
		},
	}
	for _, test := range tests {
		t.Run(test.method+" "+test.path, func(t *testing.T) {
			t.Parallel()
			store := &fakeStore{}
			response := send(store, httptest.NewRequest(test.method, test.path, nil))
			assertJSON(t, response, test.status, `{"detail":"`+test.detail+`"}`)
			if got := response.Header().Get("Allow"); got != test.allow {
				t.Errorf("Allow = %q, want %q", got, test.allow)
			}
			assertStoreUnused(t, store)
		})
	}
}

// TC38
func TestPreflight(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, origin             string
		status                   int
		allowOrigin, credentials string
	}{
		{"allowed", "https://receipt-tracker.lan", 200, "https://receipt-tracker.lan", "true"},
		{"disallowed", "https://evil.example", 400, "", ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			request := httptest.NewRequest(http.MethodOptions, "/receipt", nil)
			request.Header.Set("Origin", test.origin)
			request.Header.Set("Access-Control-Request-Method", http.MethodPost)
			request.Header.Set("Access-Control-Request-Headers", "authorization")
			gateway := newGateway(t, http.StatusUnauthorized, "")
			response := sendWith(&fakeStore{}, authentication.NewIntrospector(gateway.URL), request)
			if response.Code != test.status {
				t.Errorf("status = %d, want %d", response.Code, test.status)
			}
			header := response.Header()
			if got := header.Get("Access-Control-Allow-Origin"); got != test.allowOrigin {
				t.Errorf("Access-Control-Allow-Origin = %q, want %q", got, test.allowOrigin)
			}
			if got := header.Get("Access-Control-Allow-Credentials"); got != test.credentials {
				t.Errorf("Access-Control-Allow-Credentials = %q, want %q", got, test.credentials)
			}
			if test.status != http.StatusOK {
				return
			}
			methods := header.Get("Access-Control-Allow-Methods")
			if !strings.Contains(methods, http.MethodPost) {
				t.Errorf("Access-Control-Allow-Methods = %q, want POST in it", methods)
			}
			headers := header.Get("Access-Control-Allow-Headers")
			if !strings.Contains(strings.ToLower(headers), "authorization") {
				t.Errorf("Access-Control-Allow-Headers = %q, want authorization in it", headers)
			}
		})
	}
}

// TC38
func TestSimpleRequestOrigin(t *testing.T) {
	t.Parallel()
	const allowed = "https://receipt-tracker.lan"
	tests := []struct {
		name, origin             string
		request                  *http.Request
		status                   int
		allowOrigin, credentials string
	}{
		{"allowed", allowed, authorized(get("/receipts")), http.StatusOK, allowed, "true"},
		{"allowed on a 401", allowed, get("/receipts"), http.StatusUnauthorized, allowed, "true"},
		{"other", "https://evil.example", authorized(get("/receipts")), http.StatusOK, "", ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			test.request.Header.Set("Origin", test.origin)
			response := sendWith(&fakeStore{}, acceptAll{}, test.request)
			if response.Code != test.status {
				t.Errorf("status = %d, want %d", response.Code, test.status)
			}
			if got := response.Header().Get("Access-Control-Allow-Origin"); got != test.allowOrigin {
				t.Errorf("Access-Control-Allow-Origin = %q, want %q", got, test.allowOrigin)
			}
			got := response.Header().Get("Access-Control-Allow-Credentials")
			if got != test.credentials {
				t.Errorf("Access-Control-Allow-Credentials = %q, want %q", got, test.credentials)
			}
		})
	}
}
