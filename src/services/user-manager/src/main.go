// Command user-manager creates user accounts and looks them up.
package main

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"common/metrics"
	"common/service"
	"user-manager/src/db"
)

func main() {
	service.Main("user-manager", run)
}

func run(ctx context.Context) error {
	config, err := loadConfiguration()
	if err != nil {
		return err
	}
	if err := metrics.Listen(ctx, config.metricsPort); err != nil {
		return err
	}
	store, err := db.Open(ctx, config.database)
	if err != nil {
		return err
	}
	defer store.Close()
	if err := registerStoreMetrics(store); err != nil {
		return err
	}

	server := &http.Server{
		Addr:              ":" + strconv.Itoa(config.port),
		Handler:           newAPI(config, store, systemAccountLimit{config.gatewayURL}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	return service.Serve(ctx, server, "port", config.port, "root_path", config.rootPath)
}
