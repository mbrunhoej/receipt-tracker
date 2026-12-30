// Command gateway forwards /{service}/{path} to the address configured for that service.
package main

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"common/metrics"
	"common/service"
)

func main() {
	service.Main("gateway", run)
}

func run(ctx context.Context) error {
	config, err := loadConfiguration()
	if err != nil {
		return err
	}
	if err := metrics.Listen(ctx, config.metricsPort); err != nil {
		return err
	}

	// No ReadTimeout or WriteTimeout: they would cut off large uploads and downloads.
	server := &http.Server{
		Addr:              ":" + strconv.Itoa(config.port),
		Handler:           newAPI(config),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	return service.Serve(ctx, server, "port", config.port, "root_path", config.rootPath,
		"services", config.services)
}
