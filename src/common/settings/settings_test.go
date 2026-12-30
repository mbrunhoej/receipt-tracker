package settings

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSystem(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name   string
		status int
		body   string
		want   uint32
		ok     bool
	}{
		{"value", 200, `{"status":"success","other":1,"quota":500}`, 500, true},
		{"zero", 200, `{"quota":0}`, 0, true},
		{"largest", 200, `{"quota":4294967295}`, 4294967295, true},
		// TC45
		{"missing field", 200, `{"status":"success","other":1}`, 0, false},
		{"null", 200, `{"quota":null}`, 0, false},
		{"null body", 200, `null`, 0, false},
		{"string", 200, `{"quota":"500"}`, 0, false},
		{"negative", 200, `{"quota":-1}`, 0, false},
		{"fraction", 200, `{"quota":1.5}`, 0, false},
		{"too large", 200, `{"quota":4294967296}`, 0, false},
		{"not JSON", 200, `quota`, 0, false},
		{"empty", 200, ``, 0, false},
		{"status 500", 500, `{"quota":500}`, 0, false},
		{"status 404", 404, `{"quota":500}`, 0, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var request string
			gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				request = r.Method + " " + r.RequestURI
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			}))
			defer gateway.Close()
			got, err := System(t.Context(), gateway.URL+"/", "quota")
			if got != test.want || (err == nil) != test.ok {
				t.Errorf("got %d, %v, want %d, success: %t", got, err, test.want, test.ok)
			}
			if request != "GET /config-store/system" {
				t.Errorf("request = %q", request)
			}
		})
	}
}

func TestSystemUnreachable(t *testing.T) {
	t.Parallel()
	// Nothing listens on port 1.
	if got, err := System(t.Context(), "http://127.0.0.1:1", "quota"); err == nil {
		t.Errorf("got %d without an error", got)
	}
}

func TestSystemStopsWithItsContext(t *testing.T) {
	t.Parallel()
	gateway := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer gateway.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := System(ctx, gateway.URL, "quota"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error = %v, want %v", err, context.DeadlineExceeded)
	}
}
