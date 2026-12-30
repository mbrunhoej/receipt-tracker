package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"common/authentication"
	"file-vault/src/db"
)

const (
	testUUID       = "0b8f9a52-6f1c-4c55-9d2e-3a7b1c4d5e6f"
	testContent    = "hello"
	pdfContent     = "%PDF-1.7\n"
	storeErrorText = "connection to internal-host refused"
	internalBody   = `{"result":"error","message":"Internal server error."}`
	notFoundBody   = `{"result":"error","message":"File with id 99 not found."}`
	row7JSON       = `{"id":7,"owner_id":3,"name":"receipt.pdf","size":5,"uuid":"` + testUUID +
		`","type":"application/pdf","created_at":"2026-01-02T03:04:05.123456Z"}`
)

var (
	errStore = errors.New(storeErrorText)
	uuid4    = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
)

// fakeBackend replaces both the database and the object storage, so that calls records the
// order across them.
type fakeBackend struct {
	mu        sync.Mutex
	calls     []string
	deadlines []time.Duration
	files     []db.File
	objects   map[string][]byte
	nextID    int32
	errs      map[string]error // By method name.
	// download, if set, replaces the content and announced size of every object.
	download func() (io.ReadCloser, int64)
	quota    int64
	usages   []int32 // The owners whose usage was read. Not in calls, which are about files.
}

func newBackend(files ...db.File) *fakeBackend {
	b := &fakeBackend{
		files: files, objects: map[string][]byte{}, nextID: 42, errs: map[string]error{},
		quota: 500 << 20,
	}
	for _, file := range files {
		b.objects[file.UUID] = []byte(testContent)
	}
	return b
}

// begin records a call and returns the error the test wants from it. The caller holds the lock.
func (b *fakeBackend) begin(ctx context.Context, method string, argument any) error {
	b.calls = append(b.calls, fmt.Sprintf("%s %v", method, argument))
	remaining := time.Duration(-1)
	if deadline, ok := ctx.Deadline(); ok {
		remaining = time.Until(deadline)
	}
	b.deadlines = append(b.deadlines, remaining)
	return b.errs[method]
}

func (b *fakeBackend) GetFile(ctx context.Context, ownerID, id int32) (db.File, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.begin(ctx, "GetFile", fmt.Sprintf("%d of %d", id, ownerID)); err != nil {
		return db.File{}, err
	}
	for _, file := range b.files {
		if file.ID == id && file.OwnerID == ownerID {
			return file, nil
		}
	}
	return db.File{}, db.ErrFileNotFound
}

func (b *fakeBackend) GetFiles(ctx context.Context, ownerID int32) ([]db.File, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.begin(ctx, "GetFiles", fmt.Sprintf("of %d", ownerID)); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(b.files),
		func(file db.File) bool { return file.OwnerID != ownerID }), nil
}

// StorageQuota replaces config-store.
func (b *fakeBackend) StorageQuota(context.Context) (int64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.quota, b.errs["StorageQuota"]
}

func (b *fakeBackend) GetUsage(_ context.Context, ownerID int32) (int64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.usages = append(b.usages, ownerID)
	var used int64
	for _, file := range b.files {
		if file.OwnerID == ownerID {
			used += db.CountedSize(int64(file.Size))
		}
	}
	return used, b.errs["GetUsage"]
}

func (b *fakeBackend) InsertFile(ctx context.Context, file db.File) (int32, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.begin(ctx, "InsertFile", file.UUID); err != nil {
		return 0, err
	}
	file.ID = b.nextID
	b.nextID++
	b.files = append(b.files, file)
	return file.ID, nil
}

func (b *fakeBackend) RenameFile(ctx context.Context, ownerID, id int32, name string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.begin(ctx, "RenameFile", fmt.Sprintf("%d of %d", id, ownerID)); err != nil {
		return err
	}
	for i := range b.files {
		if b.files[i].ID == id && b.files[i].OwnerID == ownerID {
			b.files[i].Name = name
			return nil
		}
	}
	return db.ErrFileNotFound
}

func (b *fakeBackend) DeleteFile(ctx context.Context, ownerID, id int32) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.begin(ctx, "DeleteFile", fmt.Sprintf("%d of %d", id, ownerID)); err != nil {
		return err
	}
	b.files = slices.DeleteFunc(b.files,
		func(file db.File) bool { return file.ID == id && file.OwnerID == ownerID })
	return nil
}

func (b *fakeBackend) Upload(ctx context.Context, name string, content []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.begin(ctx, "Upload", name); err != nil {
		return err
	}
	b.objects[name] = bytes.Clone(content)
	return nil
}

func (b *fakeBackend) Download(ctx context.Context, name string) (io.ReadCloser, int64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.begin(ctx, "Download", name); err != nil {
		return nil, 0, err
	}
	if b.download != nil {
		content, size := b.download()
		return content, size, nil
	}
	content, ok := b.objects[name]
	if !ok {
		return nil, 0, errStore
	}
	return io.NopCloser(bytes.NewReader(content)), int64(len(content)), nil
}

// Delete accepts a missing object, as S3 does.
func (b *fakeBackend) Delete(ctx context.Context, name string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.begin(ctx, "Delete", name); err != nil {
		return err
	}
	delete(b.objects, name)
	return nil
}

func row7() db.File {
	createdAt := time.Date(2026, 1, 2, 3, 4, 5, 123456000, time.UTC)
	return db.File{
		ID: 7, OwnerID: 3, Name: "receipt.pdf", Size: 5, UUID: testUUID,
		Type: "application/pdf", CreatedAt: &createdAt,
	}
}

func row8() db.File {
	return db.File{ID: 8, OwnerID: 4, Name: "b.png", Size: 9, UUID: "other-uuid", Type: "image/png"}
}

// tokenIsUser replaces the token check. The token of user 3 is "3".
type tokenIsUser struct{}

func (tokenIsUser) ValidateToken(_ context.Context, token string) (string, error) {
	return token, nil
}

func as(user string, request *http.Request) *http.Request {
	request.Header.Set("Authorization", "Bearer "+user)
	return request
}

func newHandler(b *fakeBackend) http.Handler {
	return newHandlerWith(b, tokenIsUser{})
}

func newHandlerWith(b *fakeBackend, tokens authentication.TokenValidator) http.Handler {
	return newAPI(configuration{rootPath: "/api/file-vault", version: "1.2.3"}, b, b, tokens, b)
}

func newServer(t *testing.T, b *fakeBackend) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(newHandler(b))
	t.Cleanup(server.Close)
	return server
}

// sendToServer sends a request as user 3 over a real connection.
func sendToServer(
	t *testing.T, b *fakeBackend, method, path, contentType string, body []byte,
) (*http.Response, error) {
	t.Helper()
	request, err := http.NewRequest(method, newServer(t, b).URL+path, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	return http.DefaultClient.Do(as("3", request))
}

// send sends the request as user 3.
func send(b *fakeBackend, request *http.Request) *httptest.ResponseRecorder {
	return serve(newHandler(b), as("3", request))
}

func serve(handler http.Handler, request *http.Request) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func call(b *fakeBackend, method, path string) *httptest.ResponseRecorder {
	return send(b, httptest.NewRequest(method, path, nil))
}

// multipartBody holds the given fields and, unless content is nil, a file_obj part.
func multipartBody(t *testing.T, content []byte, fields ...[2]string) (contentType string, body []byte) {
	t.Helper()
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	for _, field := range fields {
		if err := writer.WriteField(field[0], field[1]); err != nil {
			t.Fatal(err)
		}
	}
	if content != nil {
		part, err := writer.CreateFormFile("file_obj", "other.txt")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return writer.FormDataContentType(), buffer.Bytes()
}

func postRequest(path, contentType string, body []byte) *http.Request {
	request := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	return request
}

func uploadPath(name string) string {
	return "/file?" + url.Values{"name": {name}}.Encode()
}

func upload(t *testing.T, b *fakeBackend, name string, content []byte) *httptest.ResponseRecorder {
	t.Helper()
	contentType, body := multipartBody(t, content)
	return send(b, postRequest(uploadPath(name), contentType, body))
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

// assertInternalError also covers TC25: the body is exact, so the cause cannot leak into it.
func assertInternalError(t *testing.T, response *httptest.ResponseRecorder) {
	t.Helper()
	assertJSON(t, response, http.StatusInternalServerError, internalBody)
	for name, values := range response.Header() {
		if strings.Contains(strings.Join(values, " "), storeErrorText) {
			t.Errorf("header %s leaks the cause: %q", name, values)
		}
	}
}

func assertCalls(t *testing.T, b *fakeBackend, want ...string) {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	if !slices.Equal(b.calls, want) {
		t.Errorf("calls = %q, want %q", b.calls, want)
	}
}

func missing(location, name string) string {
	return fmt.Sprintf(`{"type":"missing","loc":[%q,%q],"msg":"Field required","input":null}`,
		location, name)
}

func invalidInteger(t *testing.T, kind, name, input string) string {
	t.Helper()
	msg := map[string]string{
		"int_parsing":        "Input should be a valid integer, unable to parse string as an integer",
		"less_than_equal":    "Input should be less than or equal to 2147483647",
		"greater_than_equal": "Input should be greater than or equal to -2147483648",
	}[kind]
	body, err := json.Marshal(map[string]any{
		"type": kind, "loc": []string{"query", name}, "msg": msg, "input": input,
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func detail(fields ...string) string {
	return `{"detail":[` + strings.Join(fields, ",") + `]}`
}

// TC1
func TestUpload(t *testing.T) {
	t.Parallel()
	content := []byte("%PDF-\x00\xff\r\n\r\n--x\r\nend\n")
	b := newBackend()

	assertJSON(t, upload(t, b, "receipt.pdf", content), 200, `{"result":"success","id":42}`)
	if len(b.files) != 1 || len(b.objects) != 1 {
		t.Fatalf("stored %d rows and %d objects, want one of each", len(b.files), len(b.objects))
	}
	row := b.files[0]
	want := db.File{
		ID: 42, OwnerID: 3, Name: "receipt.pdf", Size: int32(len(content)), UUID: row.UUID,
		Type: "application/pdf",
	}
	if row != want {
		t.Errorf("row = %+v, want %+v", row, want)
	}
	if !uuid4.MatchString(row.UUID) {
		t.Errorf("uuid = %q, want a lowercase version 4 UUID", row.UUID)
	}
	if got, ok := b.objects[row.UUID]; !ok || !bytes.Equal(got, content) {
		t.Errorf("object %s = %q (exists: %t), want %q", row.UUID, got, ok, content)
	}
	assertCalls(t, b, "Upload "+row.UUID, "InsertFile "+row.UUID)

	assertJSON(t, upload(t, b, "receipt.pdf", content), 200, `{"result":"success","id":43}`)
	if second := b.files[1].UUID; second == row.UUID || !uuid4.MatchString(second) {
		t.Errorf("second uuid = %q, want a new version 4 UUID", second)
	}
}

func TestUploadInvalidInput(t *testing.T) {
	t.Parallel()
	fieldsType, fieldsBody := multipartBody(t, []byte("x"),
		[2]string{"name", "receipt.pdf"}, [2]string{"owner_id", "3"})

	for _, test := range []struct {
		name, path, contentType string
		body                    []byte
		want                    string
	}{
		// TC3
		{"nothing", "/file", "", nil,
			detail(missing("query", "name"), missing("body", "file_obj"))},
		{"values as form fields", "/file", fieldsType, fieldsBody,
			detail(missing("query", "name"))},
		{"raw body", uploadPath("receipt.pdf"), "application/pdf", []byte("%PDF"),
			detail(missing("body", "file_obj"))},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			b := newBackend()
			assertJSON(t, send(b, postRequest(test.path, test.contentType, test.body)), 422, test.want)
			assertCalls(t, b)
		})
	}
}

// TC5
func TestUploadEmpty(t *testing.T) {
	t.Parallel()
	t.Run("file", func(t *testing.T) {
		t.Parallel()
		b := newBackend()
		assertJSON(t, upload(t, b, "receipt.pdf", []byte{}), 415, unsupportedBody)
		assertCalls(t, b)
	})
	t.Run("name", func(t *testing.T) {
		t.Parallel()
		b := newBackend()
		assertJSON(t, upload(t, b, "", []byte(pdfContent)), 200, `{"result":"success","id":42}`)
		if len(b.files) != 1 || b.files[0].Name != "" || b.files[0].Type != "application/pdf" {
			t.Errorf("rows = %+v, want one without a name, of type application/pdf", b.files)
		}
	})
}

// TC31
func TestUploadWithoutFileName(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, disposition, content string
		stored                     bool
	}{
		{"empty name, no content", `form-data; name="file_obj"; filename=""`, "", false},
		{"no name, no content", `form-data; name="file_obj"`, "", false},
		{"empty name, content", `form-data; name="file_obj"; filename=""`, pdfContent, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			body := "--b\r\nContent-Disposition: " + test.disposition + "\r\n\r\n" +
				test.content + "\r\n--b--\r\n"
			b := newBackend()
			response := send(b, postRequest(uploadPath("receipt.pdf"),
				"multipart/form-data; boundary=b", []byte(body)))
			if !test.stored {
				assertJSON(t, response, 422, detail(missing("body", "file_obj")))
				assertCalls(t, b)
				return
			}
			assertJSON(t, response, 200, `{"result":"success","id":42}`)
			if len(b.files) != 1 || int(b.files[0].Size) != len(test.content) ||
				string(b.objects[b.files[0].UUID]) != test.content {
				t.Errorf("rows = %+v, objects = %q, want %q stored", b.files, b.objects, test.content)
			}
		})
	}
}

// TC6
func TestUploadMalformedBody(t *testing.T) {
	t.Parallel()
	contentType, body := multipartBody(t, bytes.Repeat([]byte("x"), 1000))
	path := uploadPath("receipt.pdf")

	b := newBackend()
	if got := send(b, postRequest(path, "multipart/form-data", body)).Code; got != 400 {
		t.Errorf("without a boundary: status = %d, want 400", got)
	}
	assertCalls(t, b)

	b = newBackend()
	got := send(b, postRequest(path, contentType, body[:len(body)-500])).Code
	if got < 400 || got > 499 {
		t.Errorf("truncated: status = %d, want 4xx", got)
	}
	assertCalls(t, b)
}

// TC7
func TestUploadLargeFile(t *testing.T) {
	t.Parallel()
	content := make([]byte, 10<<20)
	for i := range content {
		content[i] = byte(i * 31 >> 3)
	}
	copy(content, pdfContent)
	b := newBackend()
	contentType, body := multipartBody(t, content)
	response, err := sendToServer(t, b, http.MethodPost, uploadPath("scan.png"), contentType, body)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		t.Fatalf("status = %d, want 200", response.StatusCode)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.files) != 1 || b.files[0].Size != 10<<20 || !bytes.Equal(b.objects[b.files[0].UUID], content) {
		t.Error("the stored file differs from the one sent")
	}
	// The server allows a minute for reading the request, so the limit must be above that.
	for i, remaining := range b.deadlines {
		if remaining <= time.Minute {
			t.Errorf("%s has %s left, want over a minute", b.calls[i], remaining)
		}
	}
}

// TC8, TC25
func TestUploadStorageFails(t *testing.T) {
	t.Parallel()
	b := newBackend()
	b.errs["Upload"] = errStore
	assertInternalError(t, upload(t, b, "receipt.pdf", []byte(pdfContent)))
	if len(b.calls) != 1 || len(b.files) != 0 {
		t.Errorf("calls = %q, rows = %+v, want only the upload and no row", b.calls, b.files)
	}
}

// TC9, TC25
func TestUploadInsertFails(t *testing.T) {
	t.Parallel()
	b := newBackend()
	b.errs["InsertFile"] = errStore
	assertInternalError(t, upload(t, b, "receipt.pdf", []byte(pdfContent)))
	if len(b.calls) != 2 || len(b.objects) != 1 {
		t.Errorf("calls = %q with %d objects, want the object to be kept", b.calls, len(b.objects))
	}
}

// TC27
func TestUploadSizeLimit(t *testing.T) {
	t.Parallel()
	b := newBackend()
	assertJSON(t, upload(t, b, "big.pdf", make([]byte, 50<<20)), 413,
		`{"result":"error","message":"File is too large."}`)
	assertCalls(t, b)

	b = newBackend()
	size := 50<<20 - 1024 // Leaves room for the multipart headers.
	content := make([]byte, size)
	copy(content, pdfContent)
	assertJSON(t, upload(t, b, "big.pdf", content), 200, `{"result":"success","id":42}`)
	if len(b.files) != 1 || int(b.files[0].Size) != size || len(b.objects[b.files[0].UUID]) != size {
		t.Error("the file just under the limit was not stored whole")
	}
}

// TC28
func TestUploadUnstorableName(t *testing.T) {
	t.Parallel()
	b := newBackend()
	if got := upload(t, b, "a\x00b.pdf", []byte("x")).Code; got != 400 {
		t.Errorf("NUL byte: status = %d, want 400", got)
	}
	assertCalls(t, b)

	assertJSON(t, upload(t, b, "a\xffb.pdf", []byte(pdfContent)), 200, `{"result":"success","id":42}`)
	if len(b.files) != 1 || b.files[0].Name != "a\uFFFDb.pdf" {
		t.Errorf("rows = %+v, want one named a\uFFFDb.pdf", b.files)
	}
}

// TC10
func TestDownload(t *testing.T) {
	t.Parallel()
	b := newBackend(row7())
	response := call(b, http.MethodGet, "/file?id=7")
	if response.Code != 200 || response.Body.String() != testContent {
		t.Errorf("got %d %q, want 200 %q", response.Code, response.Body, testContent)
	}
	if got := response.Header().Values("Content-Type"); !slices.Equal(got, []string{"application/octet-stream"}) {
		t.Errorf("Content-Type = %q, want application/octet-stream", got)
	}
	assertAttachment(t, response.Header(), "receipt.pdf")
	assertCalls(t, b, "GetFile 7 of 3", "Download "+testUUID)
}

func assertAttachment(t *testing.T, header http.Header, name string) {
	t.Helper()
	value := header.Get("Content-Disposition")
	disposition, parameters, err := mime.ParseMediaType(value)
	if err != nil {
		t.Fatalf("Content-Disposition %q: %v", value, err)
	}
	if disposition != "attachment" || parameters["filename"] != name {
		t.Errorf("Content-Disposition = %q, want an attachment named %q", value, name)
	}
}

// TC11, TC16
func TestGetUnknownFile(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"/file", "/file/data"} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			b := newBackend(row7())
			assertJSON(t, call(b, http.MethodGet, path+"?id=99"), 404, notFoundBody)
			assertCalls(t, b, "GetFile 99 of 3")
		})
	}
}

// TC12, TC25
func TestDownloadOpenFails(t *testing.T) {
	t.Parallel()
	b := newBackend(row7())
	b.errs["Download"] = errStore
	response := call(b, http.MethodGet, "/file?id=7")
	assertInternalError(t, response)
	if got := response.Header().Get("Content-Disposition"); got != "" {
		t.Errorf("Content-Disposition = %q on an error", got)
	}
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errStore }

// TC12
func TestDownloadBreaksOff(t *testing.T) {
	t.Parallel()
	large := strings.Repeat("x", 1<<20)
	for _, test := range []struct {
		name    string
		content io.Reader
		size    int64
	}{
		{"error at once", failingReader{}, 5},
		{"error after a few bytes", io.MultiReader(strings.NewReader("hel"), failingReader{}), 5},
		{"error after many bytes", io.MultiReader(strings.NewReader(large), failingReader{}), 2 << 20},
		{"ends early", strings.NewReader("hel"), 5},
		{"empty", strings.NewReader(""), 5},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			b := newBackend(row7())
			b.download = func() (io.ReadCloser, int64) { return io.NopCloser(test.content), test.size }
			response, err := sendToServer(t, b, http.MethodGet, "/file?id=7", "", nil)
			if err != nil {
				return // Also a visible failure.
			}
			defer response.Body.Close()
			body, err := io.ReadAll(response.Body)
			if err == nil && response.StatusCode < 500 {
				t.Errorf("client got %d and a complete-looking body of %d bytes, want an error",
					response.StatusCode, len(body))
			}
			if bytes.Contains(body, []byte(storeErrorText)) {
				t.Error("the body leaks the cause")
			}
		})
	}
}

// TC13
func TestDownloadUnusualNames(t *testing.T) {
	t.Parallel()
	for _, name := range []string{
		"my receipt.pdf", "a;b.pdf", `a"b.pdf`, "kvittering-æøå.pdf", "領収書.pdf",
		"a\r\nX-Evil: 1.pdf",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			file := row7()
			file.Name = name
			response, err := sendToServer(t, newBackend(file), http.MethodGet, "/file?id=7", "", nil)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			body, err := io.ReadAll(response.Body)
			if err != nil {
				t.Fatal(err)
			}
			if response.StatusCode != 200 || string(body) != testContent {
				t.Errorf("got %d %q, want 200 %q", response.StatusCode, body, testContent)
			}
			if _, ok := response.Header["X-Evil"]; ok {
				t.Error("the name injected a header")
			}
			assertAttachment(t, response.Header, name)
		})
	}
}

// TC29
func TestHeadFile(t *testing.T) {
	t.Parallel()
	response, err := sendToServer(t, newBackend(row7()), http.MethodHead, "/file?id=7", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil || len(body) != 0 {
		t.Errorf("body = %q, error = %v, want neither", body, err)
	}
	if response.StatusCode != 200 || response.ContentLength != int64(len(testContent)) {
		t.Errorf("got %d with Content-Length %d, want 200 with %d",
			response.StatusCode, response.ContentLength, len(testContent))
	}
	if got := response.Header.Get("Content-Type"); got != "application/octet-stream" {
		t.Errorf("Content-Type = %q, want application/octet-stream", got)
	}
	assertAttachment(t, response.Header, "receipt.pdf")
	// The recorder keeps a body the server would drop.
	if got := call(newBackend(row7()), http.MethodHead, "/file?id=7").Body.Len(); got != 0 {
		t.Errorf("the handler wrote %d bytes", got)
	}
}

// TC14
func TestGetFileData(t *testing.T) {
	t.Parallel()
	b := newBackend(row7())
	assertJSON(t, call(b, http.MethodGet, "/file/data?id=7"), 200, row7JSON)
	assertCalls(t, b, "GetFile 7 of 3")
}

// TC15
func TestCreatedAtFormat(t *testing.T) {
	t.Parallel()
	at := func(microseconds int, zone *time.Location) *time.Time {
		value := time.Date(2026, 1, 2, 3, 4, 5, microseconds*1000, zone)
		return &value
	}
	for _, test := range []struct {
		name      string
		createdAt *time.Time
		want      any
	}{
		{"trailing zeros", at(120000, time.UTC), "2026-01-02T03:04:05.120000Z"},
		{"whole second", at(0, time.UTC), "2026-01-02T03:04:05Z"},
		{"other zone", at(123456, time.FixedZone("", 2*60*60)), "2026-01-02T01:04:05.123456Z"},
		{"null", nil, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			file := row7()
			file.CreatedAt = test.createdAt
			response := call(newBackend(file), http.MethodGet, "/file/data?id=7")
			body, ok := decode(t, response.Body.String()).(map[string]any)
			if !ok {
				t.Fatalf("body = %s, want an object", response.Body)
			}
			if got, present := body["created_at"]; !present || got != test.want {
				t.Errorf("created_at = %v (present: %t), want %v", got, present, test.want)
			}
		})
	}
}

// TC17
func TestGetAllFileData(t *testing.T) {
	t.Parallel()
	b := newBackend(row7(), row8())
	assertJSON(t, call(b, http.MethodGet, "/files/data/all"), 200, `[`+row7JSON+`]`)
	assertCalls(t, b, "GetFiles of 3")

	assertJSON(t, call(newBackend(), http.MethodGet, "/files/data/all"), 200, `[]`)
}

// TC18, TC26, rename TC9
func TestInvalidID(t *testing.T) {
	t.Parallel()
	for _, endpoint := range [][2]string{
		{"GET", "/file"}, {"GET", "/file/data"}, {"DELETE", "/file"}, {"PATCH", "/file"},
	} {
		for _, test := range [][2]string{
			{"", missing("query", "id")},
			{"?id=abc", invalidInteger(t, "int_parsing", "id", "abc")},
			{"?id=1.5", invalidInteger(t, "int_parsing", "id", "1.5")},
			{"?id=", invalidInteger(t, "int_parsing", "id", "")},
			{"?id=2147483648", invalidInteger(t, "less_than_equal", "id", "2147483648")},
			{"?id=4294967303", invalidInteger(t, "less_than_equal", "id", "4294967303")},
			{"?id=-2147483649", invalidInteger(t, "greater_than_equal", "id", "-2147483649")},
		} {
			t.Run(endpoint[0]+endpoint[1]+test[0], func(t *testing.T) {
				t.Parallel()
				b := newBackend(row7())
				assertJSON(t, call(b, endpoint[0], endpoint[1]+test[0]), 422, detail(test[1]))
				assertCalls(t, b)
			})
		}
	}
}

// TC26
func TestLargestID(t *testing.T) {
	t.Parallel()
	file := row7()
	file.ID = 2147483647
	b := newBackend(file)
	want := strings.Replace(row7JSON, `"id":7`, `"id":`+strconv.Itoa(2147483647), 1)
	assertJSON(t, call(b, http.MethodGet, "/file/data?id=2147483647"), 200, want)
	assertCalls(t, b, "GetFile 2147483647 of 3")
}

// TC19, TC25
func TestReadStoreFails(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"/file?id=7", "/file/data?id=7", "/files/data/all"} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			b := newBackend(row7())
			b.errs["GetFile"], b.errs["GetFiles"] = errStore, errStore
			assertInternalError(t, call(b, http.MethodGet, path))
			if len(b.calls) != 1 {
				t.Errorf("calls = %q, want only the lookup", b.calls)
			}
		})
	}
}

const deletedBody = `{"result":"success","message":"File deleted successfully"}`

// TC20
func TestDelete(t *testing.T) {
	t.Parallel()
	b := newBackend(row7())
	assertJSON(t, call(b, http.MethodDelete, "/file?id=7"), 200, deletedBody)
	assertCalls(t, b, "GetFile 7 of 3", "Delete "+testUUID, "DeleteFile 7 of 3")
	if len(b.files) != 0 || len(b.objects) != 0 {
		t.Errorf("%d rows and %d objects are left", len(b.files), len(b.objects))
	}
}

// TC21 (a)
func TestDeleteUnknownFile(t *testing.T) {
	t.Parallel()
	b := newBackend(row7())
	assertJSON(t, call(b, http.MethodDelete, "/file?id=99"), 200, notFoundBody)
	assertCalls(t, b, "GetFile 99 of 3")
}

// TC21 (b), TC25
func TestDeleteStorageFails(t *testing.T) {
	t.Parallel()
	b := newBackend(row7())
	b.errs["Delete"] = errStore
	assertInternalError(t, call(b, http.MethodDelete, "/file?id=7"))
	assertCalls(t, b, "GetFile 7 of 3", "Delete "+testUUID)
	if len(b.files) != 1 {
		t.Error("the row was deleted")
	}
}

// TC21 (c) and (d), TC25
func TestDeleteRowFailsThenRetry(t *testing.T) {
	t.Parallel()
	b := newBackend(row7())
	b.errs["DeleteFile"] = errStore
	assertInternalError(t, call(b, http.MethodDelete, "/file?id=7"))
	if len(b.files) != 1 || len(b.objects) != 0 {
		t.Fatalf("%d rows and %d objects are left, want only the row", len(b.files), len(b.objects))
	}

	delete(b.errs, "DeleteFile")
	assertJSON(t, call(b, http.MethodDelete, "/file?id=7"), 200, deletedBody)
	if len(b.files) != 0 {
		t.Error("the retry left the row")
	}
}

// TC22
func TestRouting(t *testing.T) {
	t.Parallel()
	const root = `{"version":"1.2.3","root_path":"/api/file-vault"}`
	for _, test := range []struct {
		method, path string
		status       int
		want         string
	}{
		{"GET", "/", 200, root},
		{"GET", "/api/file-vault/", 200, root},
		{"GET", "/api/file-vault/file/data?id=7", 200, row7JSON},
		{"GET", "/file/", 404, `{"detail":"Not Found"}`},
		{"GET", "/api/file-vault/file/", 404, `{"detail":"Not Found"}`},
		{"PUT", "/file", 405, `{"detail":"Method Not Allowed"}`},
		{"PUT", "/api/file-vault/file", 405, `{"detail":"Method Not Allowed"}`},
	} {
		t.Run(test.method+test.path, func(t *testing.T) {
			t.Parallel()
			b := newBackend(row7())
			if test.want != row7JSON {
				// None of the others may need the database or the storage.
				for _, method := range []string{"GetFile", "GetFiles", "Upload", "Download"} {
					b.errs[method] = errStore
				}
			}
			response := call(b, test.method, test.path)
			assertJSON(t, response, test.status, test.want)
			if got := response.Header().Get("Location"); got != "" {
				t.Errorf("redirected to %q", got)
			}
			if test.want != row7JSON {
				assertCalls(t, b)
			}
		})
	}
}

// TC23
func TestCORSSimpleRequest(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		path, origin string
		status       int
		allowed      bool
	}{
		{"/file/data?id=7", "https://receipt-tracker.lan", 200, true},
		{"/file/data?id=99", "https://receipt-tracker.lan", 404, true},
		{"/unknown", "https://receipt-tracker.lan", 404, true},
		{"/file/data?id=7", "https://evil.example", 200, false},
	} {
		t.Run(test.origin+test.path, func(t *testing.T) {
			t.Parallel()
			request := httptest.NewRequest(http.MethodGet, test.path, nil)
			request.Header.Set("Origin", test.origin)
			response := send(newBackend(row7()), request)
			if response.Code != test.status {
				t.Errorf("status = %d, want %d", response.Code, test.status)
			}
			origin, credentials := "", ""
			if test.allowed {
				origin, credentials = test.origin, "true"
			}
			if got := response.Header().Get("Access-Control-Allow-Origin"); got != origin {
				t.Errorf("Allow-Origin = %q, want %q", got, origin)
			}
			if got := response.Header().Get("Access-Control-Allow-Credentials"); got != credentials {
				t.Errorf("Allow-Credentials = %q, want %q", got, credentials)
			}
		})
	}
}

// TC23
func TestCORSPreflight(t *testing.T) {
	t.Parallel()
	preflight := func(b *fakeBackend, origin string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodOptions, "/file?id=7", nil)
		request.Header.Set("Origin", origin)
		request.Header.Set("Access-Control-Request-Method", "DELETE")
		request.Header.Set("Access-Control-Request-Headers", "authorization, x-test")
		return send(b, request)
	}

	b := newBackend(row7())
	response := preflight(b, "https://receipt-tracker.lan")
	header := response.Header()
	if response.Code != 200 {
		t.Errorf("status = %d, want 200", response.Code)
	}
	if got := header.Get("Access-Control-Allow-Origin"); got != "https://receipt-tracker.lan" {
		t.Errorf("Allow-Origin = %q", got)
	}
	if got := header.Get("Access-Control-Allow-Credentials"); got != "true" {
		t.Errorf("Allow-Credentials = %q, want true", got)
	}
	if got := header.Get("Access-Control-Allow-Methods"); !slices.Contains(strings.Split(got, ", "), "DELETE") {
		t.Errorf("Allow-Methods = %q, want DELETE among them", got)
	}
	if got := header.Get("Access-Control-Allow-Headers"); got != "authorization, x-test" {
		t.Errorf("Allow-Headers = %q, want the requested ones", got)
	}
	assertCalls(t, b)

	response = preflight(b, "https://evil.example")
	if response.Code != 400 {
		t.Errorf("other origin: status = %d, want 400", response.Code)
	}
	if got := response.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("other origin: Allow-Origin = %q, want none", got)
	}
	assertCalls(t, b)
}
