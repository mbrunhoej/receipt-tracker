package main

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

// TC22
func TestGetUserStopsWithItsContext(t *testing.T) {
	release := make(chan struct{})
	gateway := newGateway(t, func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	// Runs before the server closes, which waits for its handlers.
	t.Cleanup(func() { close(release) })

	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	finished := make(chan error, 1)
	go func() {
		_, err := userClient{gatewayURL: gateway.url}.GetUser(ctx, "alice")
		finished <- err
	}()
	select {
	case err := <-finished:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("error = %v, want %v", err, context.DeadlineExceeded)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the lookup outlived its context")
	}
}
