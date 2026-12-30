// Package service starts and stops a service's process.
package service

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

// shutdownTimeout is how long open requests get to finish. Kubernetes and Docker kill a process
// 30 and 10 seconds after asking it to stop.
const shutdownTimeout = 8 * time.Second

// Main sets up logging and calls run with a context that ends when the process is asked to stop.
// It exits with status 1 if run fails.
func Main(name string, run func(ctx context.Context) error) {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, nil)))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx)
	stop()
	if err != nil {
		slog.Error(name+" stopped", "error", err)
		os.Exit(1)
	}
}

// Serve runs the server until it fails or the context ends, then lets open requests finish.
// The details are logged at startup.
func Serve(ctx context.Context, server *http.Server, details ...any) error {
	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	slog.Info("Listening", details...)

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	slog.Info("Shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
