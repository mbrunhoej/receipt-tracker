package service

import (
	"context"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestServeReportsFailure(t *testing.T) {
	t.Parallel()
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	if err := Serve(t.Context(), &http.Server{Addr: taken.Addr().String()}); err == nil {
		t.Error("no error for an address that is in use")
	}
}

// An open request must be answered even though the service was asked to stop.
func TestServeFinishesOpenRequests(t *testing.T) {
	t.Parallel()
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := free.Addr().String()
	free.Close()

	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	server := &http.Server{Addr: address, Handler: http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/slow" {
				stop()
				time.Sleep(100 * time.Millisecond)
			}
			_, _ = io.WriteString(w, "done")
		})}
	served := make(chan error, 1)
	go func() { served <- Serve(ctx, server) }()

	for attempt := 0; ; attempt++ {
		response, err := http.Get("http://" + address + "/")
		if err == nil {
			response.Body.Close()
			break
		}
		if attempt == 100 {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	response, err := http.Get("http://" + address + "/slow")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if body, err := io.ReadAll(response.Body); string(body) != "done" || err != nil {
		t.Errorf("body = %q, %v", body, err)
	}
	if err := <-served; err != nil {
		t.Errorf("Serve returned %v, want nil", err)
	}
}
