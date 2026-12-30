package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"common/authentication"
	"file-vault/src/db"
)

const (
	fullBody = `{"result":"error","message":"Your storage is full."}`
	busyBody = `{"result":"error","message":"The server is busy. Try again in a moment."}`
	kib      = 1 << 10
)

// filesOf returns files of one owner with the given sizes.
func filesOf(ownerID int32, sizes ...int32) []db.File {
	var files []db.File
	for i, size := range sizes {
		id := ownerID*100 + int32(i)
		files = append(files, db.File{
			ID: id, OwnerID: ownerID, Name: "a.pdf", Size: size, UUID: fmt.Sprint("uuid-", id),
			Type: "application/pdf",
		})
	}
	return files
}

func pdfOf(size int) []byte {
	content := make([]byte, size)
	copy(content, pdfContent)
	return content
}

func uploadAs(t *testing.T, handler http.Handler, user string, content []byte) *httptest.ResponseRecorder {
	t.Helper()
	contentType, body := multipartBody(t, content)
	return serve(handler, as(user, postRequest(uploadPath("a.pdf"), contentType, body)))
}

func assertStatus(t *testing.T, response *httptest.ResponseRecorder, want int) {
	t.Helper()
	if response.Code != want {
		t.Errorf("status = %d, want %d: %s", response.Code, want, response.Body)
	}
}

// TC41
func TestSmallFilesCountAsMore(t *testing.T) {
	t.Parallel()
	b := newBackend(filesOf(3, make([]int32, 15)...)...)
	for i := range b.files {
		b.files[i].Size = 1
	}
	b.quota = 1 << 20
	assertStatus(t, upload(t, b, "a.pdf", []byte(pdfContent)), 200)
	calls, objects := len(b.calls), len(b.objects)
	assertJSON(t, upload(t, b, "a.pdf", []byte(pdfContent)), 413, fullBody)
	if len(b.files) != 16 || len(b.objects) != objects || len(b.calls) != calls {
		t.Errorf("rows = %d, objects = %d, calls = %q, want nothing more stored",
			len(b.files), len(b.objects), b.calls)
	}
}

// TC42
func TestQuotaIsExact(t *testing.T) {
	t.Parallel()
	b := newBackend(filesOf(3, 960*kib)...)
	b.quota = 1 << 20
	assertJSON(t, upload(t, b, "a.pdf", pdfOf(64*kib+1)), 413, fullBody)
	assertCalls(t, b)
	assertStatus(t, upload(t, b, "a.pdf", pdfOf(64*kib)), 200)
}

// TC43
func TestQuotaIsPerUser(t *testing.T) {
	t.Parallel()
	b := newBackend(filesOf(3, 1<<20)...)
	b.quota = 1 << 20
	handler := newHandler(b)
	assertJSON(t, uploadAs(t, handler, "3", []byte(pdfContent)), 413, fullBody)
	assertStatus(t, uploadAs(t, handler, "4", []byte(pdfContent)), 200)

	assertStatus(t, serve(handler, as("3", httptest.NewRequest("DELETE", "/file?id=300", nil))), 200)
	assertStatus(t, uploadAs(t, handler, "3", []byte(pdfContent)), 200)
	if want := []int32{3, 4, 3}; fmt.Sprint(b.usages) != fmt.Sprint(want) {
		t.Errorf("usage was read for %v, want %v", b.usages, want)
	}
}

// TC44
func TestNoQuota(t *testing.T) {
	t.Parallel()
	b := newBackend(row7())
	b.quota = 0
	assertJSON(t, upload(t, b, "a.pdf", []byte(pdfContent)), 413, fullBody)
	assertCalls(t, b)
	assertJSON(t, call(b, "GET", "/files/data/all"), 200, `[`+row7JSON+`]`)
	if response := call(b, "GET", "/file?id=7"); response.Code != 200 || response.Body.String() != testContent {
		t.Errorf("download = %d %q", response.Code, response.Body)
	}
}

// TC45
func TestUnreadableQuota(t *testing.T) {
	t.Parallel()
	for _, method := range []string{"StorageQuota", "GetUsage"} {
		b := newBackend()
		b.errs[method] = errStore
		assertInternalError(t, upload(t, b, "a.pdf", []byte(pdfContent)))
		assertCalls(t, b)
	}
}

// TC45: through the real client, with a gateway that also introspects the token.
func TestQuotaFromConfigStore(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, body string
		status     int
		want       int
		wantBody   string
	}{
		{"1 MiB", `{"storageQuotaMib":1}`, 200, 200, `{"result":"success","id":42}`},
		{"0", `{"storageQuotaMib":0}`, 200, 413, fullBody},
		{"missing field", `{"status":"success"}`, 200, 500, internalBody},
		{"null", `{"storageQuotaMib":null}`, 200, 500, internalBody},
		{"status 500", `{"storageQuotaMib":1}`, 500, 500, internalBody},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/config-store/system" {
					w.WriteHeader(test.status)
					_, _ = io.WriteString(w, test.body)
					return
				}
				_, _ = io.WriteString(w, `{"active":true,"id":"3"}`)
			}))
			defer gateway.Close()
			b := newBackend()
			handler := newAPI(configuration{}, b, b,
				authentication.NewIntrospector(gateway.URL), systemQuota{gateway.URL})
			assertJSON(t, uploadAs(t, handler, "tok-1", []byte(pdfContent)), test.want, test.wantBody)
			if stored := len(b.objects) + len(b.files); (stored != 0) != (test.want == 200) {
				t.Errorf("rows and objects stored = %d", stored)
			}
		})
	}
	gatewayURL, _ := newGateway(t, 200, `{"storageQuotaMib":4294967295}`)
	if got, err := (systemQuota{gatewayURL}).StorageQuota(t.Context()); err != nil || got != 4294967295<<20 {
		t.Errorf("largest quota = %d, %v, want %d", got, err, int64(4294967295<<20))
	}
}

// heldBody is an upload whose first byte arrives only when release is closed.
type heldBody struct {
	content io.Reader
	release chan struct{}
	read    atomic.Bool
}

func (h *heldBody) Read(p []byte) (int, error) {
	h.read.Store(true)
	<-h.release
	return h.content.Read(p)
}

// pending is an upload that runs in the background of a synctest bubble.
type pending struct {
	*heldBody
	response chan *httptest.ResponseRecorder
	cancel   context.CancelFunc
}

// start sends an upload and returns when it can get no further.
func start(t *testing.T, handler http.Handler, user string, content []byte) pending {
	t.Helper()
	contentType, body := multipartBody(t, content)
	held := &heldBody{content: bytes.NewReader(body), release: make(chan struct{})}
	ctx, cancel := context.WithCancel(t.Context())
	request := httptest.NewRequestWithContext(ctx, http.MethodPost, uploadPath("a.pdf"), held)
	request.Header.Set("Content-Type", contentType)
	p := pending{held, make(chan *httptest.ResponseRecorder, 1), cancel}
	go func() { p.response <- serve(handler, as(user, request)) }()
	synctest.Wait()
	return p
}

func (p pending) finish(t *testing.T, want int) {
	t.Helper()
	close(p.release)
	assertStatus(t, <-p.response, want)
	p.cancel()
}

// fill starts as many uploads as may run at a time, each of another user.
func fill(t *testing.T, handler http.Handler) []pending {
	t.Helper()
	var running []pending
	for i := range maxUploads {
		p := start(t, handler, fmt.Sprint(10+i), []byte(pdfContent))
		if !p.read.Load() {
			t.Fatalf("upload %d has to wait", i+1)
		}
		running = append(running, p)
	}
	return running
}

// assertAtOnce checks that every place is free, or the upload would have to wait.
func assertAtOnce(t *testing.T, handler http.Handler, user string) {
	t.Helper()
	begin := time.Now()
	assertStatus(t, uploadAs(t, handler, user, []byte(pdfContent)), 200)
	if waited := time.Since(begin); waited != 0 {
		t.Errorf("the upload of user %s waited %v", user, waited)
	}
}

// TC46
func TestConcurrentUploadsCannotExceedTheQuota(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		b := newBackend()
		b.quota = 64 * kib
		handler := newHandler(b)
		first, second := start(t, handler, "3", []byte(pdfContent)), start(t, handler, "3", []byte(pdfContent))
		close(first.release)
		close(second.release)
		codes := map[int]int{}
		for _, p := range []pending{first, second} {
			codes[(<-p.response).Code]++
			p.cancel()
		}
		if want := map[int]int{200: 1, 413: 1}; !maps.Equal(codes, want) || len(b.files) != 1 {
			t.Errorf("answers = %v with %d files, want %v with 1", codes, len(b.files), want)
		}
	})
}

// TC47
func TestOneUploadPerUserAtATime(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		handler := newHandler(newBackend())
		first, second := start(t, handler, "3", []byte(pdfContent)), start(t, handler, "3", []byte(pdfContent))
		if !first.read.Load() || second.read.Load() {
			t.Errorf("bodies read: %t and %t, want only the first", first.read.Load(), second.read.Load())
		}
		assertAtOnce(t, handler, "4")
		first.finish(t, 200)
		synctest.Wait()
		if !second.read.Load() {
			t.Error("the second upload still waits")
		}
		second.finish(t, 200)
	})
}

// TC48
func TestFifthUploadWaits(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		b := newBackend()
		handler := newHandler(b)
		running := fill(t, handler)
		begin := time.Now()
		fifth := start(t, handler, "3", []byte(pdfContent))
		response := <-fifth.response
		assertJSON(t, response, 503, busyBody)
		if got := response.Header().Get("Retry-After"); got != "20" {
			t.Errorf("Retry-After = %q, want 20", got)
		}
		if waited := time.Since(begin); waited != 20*time.Second {
			t.Errorf("waited %v, want 20s", waited)
		}
		if fifth.read.Load() {
			t.Error("the body was read")
		}
		fifth.cancel()
		assertCalls(t, b)

		fifth = start(t, handler, "3", []byte(pdfContent))
		time.Sleep(19 * time.Second)
		running[0].finish(t, 200)
		fifth.finish(t, 200)
		for _, p := range running[1:] {
			p.finish(t, 200)
		}
	})
}

// rejectBad rejects the token "bad" and takes any other as the user's id.
type rejectBad struct{}

func (rejectBad) ValidateToken(_ context.Context, token string) (string, error) {
	if token == "bad" {
		return "", authentication.ErrUnauthenticated
	}
	return token, nil
}

// TC49
func TestRejectedTokenDoesNotWait(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		handler := newHandlerWith(newBackend(), rejectBad{})
		running := fill(t, handler)
		begin := time.Now()
		assertJSON(t, uploadAs(t, handler, "bad", []byte(pdfContent)), 401, unauthenticated)
		if waited := time.Since(begin); waited != 0 {
			t.Errorf("waited %v", waited)
		}
		for _, p := range running {
			p.finish(t, 200)
		}
	})
}

// TC50
func TestFailedUploadsGiveTheirPlaceBack(t *testing.T) {
	t.Parallel()
	contentType, body := multipartBody(t, []byte(pdfContent))
	largeType, large := multipartBody(t, make([]byte, 50<<20))
	textType, text := multipartBody(t, []byte("text"))
	overType, over := multipartBody(t, pdfOf(1<<20+1))
	for _, test := range []struct {
		name, contentType string
		body              []byte
		fails             string
		status            int
	}{
		{"too large", largeType, large, "", 413},
		{"over quota", overType, over, "", 413},
		{"unsupported type", textType, text, "", 415},
		{"cut off", contentType, body[:len(body)-20], "", 400},
		{"no file", "", nil, "", 422},
		{"storage failure", contentType, body, "Upload", 500},
		{"metadata failure", contentType, body, "InsertFile", 500},
		{"quota failure", contentType, body, "StorageQuota", 500},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				b := newBackend()
				b.quota = 1 << 20
				handler := newHandler(b)
				if test.fails != "" {
					b.errs[test.fails] = errStore
				}
				// As many as there are places, so that one that is not given back is noticed.
				for i := range maxUploads {
					request := postRequest(uploadPath("a.pdf"), test.contentType, test.body)
					assertStatus(t, serve(handler, as(fmt.Sprint(3+i), request)), test.status)
				}
				clear(b.errs)
				assertAtOnce(t, handler, "3")
				assertAtOnce(t, handler, "99")
			})
		})
	}
}

// TC50
func TestDisconnectedWhileWaiting(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		hold func(t *testing.T, handler http.Handler) []pending
	}{
		{"for the user's other upload", func(t *testing.T, handler http.Handler) []pending {
			return []pending{start(t, handler, "3", []byte(pdfContent))}
		}},
		{"for a place", fill},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				handler := newHandler(newBackend())
				running := test.hold(t, handler)
				begin := time.Now()
				for range maxUploads {
					waiting := start(t, handler, "3", []byte(pdfContent))
					waiting.cancel()
					<-waiting.response
					if waiting.read.Load() {
						t.Error("the body was read")
					}
				}
				if waited := time.Since(begin); waited != 0 {
					t.Errorf("the disconnected uploads waited %v", waited)
				}
				for _, p := range running {
					p.finish(t, 200)
				}
				// All places at once, which also shows that none was lost.
				for _, p := range fill(t, handler) {
					p.finish(t, 200)
				}
				assertAtOnce(t, handler, "3")
			})
		})
	}
}

func TestTurnsAreForgotten(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		all := newTurns()
		var active, most atomic.Int32
		for i := range 200 {
			go func() {
				ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
				defer cancel()
				if all.enter(ctx, int32(i%2)) != nil {
					return
				}
				defer all.leave(int32(i % 2))
				most.Store(max(most.Load(), active.Add(1)))
				time.Sleep(time.Second)
				active.Add(-1)
			}()
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if got := most.Load(); got != 2 {
			t.Errorf("turns at a time = %d, want one for each of the 2 users", got)
		}
		if len(all.users) != 0 {
			t.Errorf("%d users are still remembered", len(all.users))
		}
	})
}

// TC52
func TestUploadNameLength(t *testing.T) {
	t.Parallel()
	b := newBackend()
	assertStatus(t, upload(t, b, strings.Repeat("æ", 255), []byte(pdfContent)), 200)
	b = newBackend()
	assertJSON(t, upload(t, b, strings.Repeat("æ", 256), []byte(pdfContent)), 400,
		`{"result":"error","message":"File name must not be longer than 255 characters."}`)
	assertCalls(t, b)
}

// TC53
func TestDownloadIsKeptPrivate(t *testing.T) {
	t.Parallel()
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		response := call(newBackend(row7()), method, "/file?id=7")
		assertStatus(t, response, 200)
		header := response.Result().Header
		for name, want := range map[string]string{
			"Cache-Control": "no-store", "X-Content-Type-Options": "nosniff",
		} {
			if got := header.Get(name); got != want {
				t.Errorf("%s: %s = %q, want %q", method, name, got, want)
			}
		}
		assertAttachment(t, header, "receipt.pdf")
	}
}

// It counts metrics, so it must not run in parallel.
func TestRefusedUploadsAreCounted(t *testing.T) {
	b := newBackend()
	b.quota = 0
	before := scrape(t)
	assertStatus(t, upload(t, b, "a.pdf", []byte(pdfContent)), 413)
	before.assertCounted(t, "files_uploads_total", one("result", "over_quota"))

	synctest.Test(t, func(t *testing.T) {
		handler := newHandler(newBackend())
		running := fill(t, handler)
		before := scrape(t)
		fifth := start(t, handler, "3", []byte(pdfContent))
		before.assertCounted(t, "files_uploads_in_progress", nil)
		assertStatus(t, <-fifth.response, 503)
		fifth.cancel()
		before.assertCounted(t, "files_uploads_total", one("result", "busy"))
		for _, p := range running {
			p.finish(t, 200)
		}
	})
}
