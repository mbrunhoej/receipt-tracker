package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"file-vault/src/db"
)

// disconnecting is a backend whose client disconnects while the named method runs. Like the real
// ones, both methods fail if their own context is cancelled by that.
type disconnecting struct {
	*fakeBackend
	during     string
	disconnect context.CancelFunc
	deadlines  map[string]time.Time
}

func (d *disconnecting) run(ctx context.Context, method string) error {
	d.deadlines[method], _ = ctx.Deadline()
	if method == d.during {
		d.disconnect()
	}
	return ctx.Err()
}

func (d *disconnecting) Upload(ctx context.Context, name string, content []byte) error {
	if err := d.run(ctx, "Upload"); err != nil {
		return err
	}
	return d.fakeBackend.Upload(ctx, name, content)
}

func (d *disconnecting) InsertFile(ctx context.Context, file db.File) (int32, error) {
	if err := d.run(ctx, "InsertFile"); err != nil {
		return 0, err
	}
	return d.fakeBackend.InsertFile(ctx, file)
}

// TC58, TC59, TC60: an object without its row would not count towards the quota.
func TestDisconnectWhileStoring(t *testing.T) {
	t.Parallel()
	for _, during := range []string{"Upload", "InsertFile"} {
		t.Run(during, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				b := newBackend()
				b.quota = 128 * kib // Room for two files.
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				d := &disconnecting{b, during, cancel, map[string]time.Time{}}
				handler := newAPI(configuration{}, d, d, tokenIsUser{}, b)

				// The time spent waiting for its turn must count towards the deadline.
				first := start(t, handler, "3", []byte("text"))
				begin := time.Now()
				contentType, body := multipartBody(t, []byte(pdfContent))
				request := postRequest(uploadPath("a.pdf"), contentType, body).WithContext(ctx)
				done := make(chan *httptest.ResponseRecorder, 1)
				go func() { done <- serve(handler, as("3", request)) }()
				time.Sleep(10 * time.Second)
				first.finish(t, http.StatusUnsupportedMediaType)
				assertStatus(t, <-done, http.StatusOK)

				if ctx.Err() == nil {
					t.Fatal("the client did not disconnect")
				}
				if len(b.files) != 1 || len(b.objects) != 1 {
					t.Fatalf("stored %d rows and %d objects, want one of each", len(b.files), len(b.objects))
				}
				if _, ok := b.objects[b.files[0].UUID]; !ok {
					t.Error("the row does not belong to the object")
				}
				for _, method := range []string{"Upload", "InsertFile"} {
					if got, want := d.deadlines[method], begin.Add(requestTimeout); !got.Equal(want) {
						t.Errorf("deadline of %s = %v, want %v", method, got, want)
					}
				}

				// The turn is free again, and the file takes its part of the quota.
				assertAtOnce(t, handler, "3")
				assertJSON(t, uploadAs(t, handler, "3", []byte(pdfContent)),
					http.StatusRequestEntityTooLarge, fullBody)
			})
		})
	}
}
