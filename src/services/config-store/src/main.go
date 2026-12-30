// Command config-store keeps the settings of the installation and of each user.
package main

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"common/authentication"
	"common/metrics"
	"common/service"
	"config-store/src/db"
)

func main() {
	service.Main("config-store", run)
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
	// The file is where an operator changes these, so it replaces what an earlier start stored.
	if err := store.SaveSystemSettings(ctx, config.system); err != nil {
		return fmt.Errorf("storing the system settings: %w", err)
	}

	showSystemSettings(config.system)

	server := &http.Server{
		Addr:              ":" + strconv.Itoa(config.port),
		Handler:           newAPI(config, store, authentication.NewIntrospector(config.gatewayURL)),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	return service.Serve(ctx, server, "port", config.port, "root_path", config.rootPath)
}
