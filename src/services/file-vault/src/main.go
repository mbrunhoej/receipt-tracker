// Command file-vault stores, returns and deletes files.
package main

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"common/authentication"
	"common/metrics"
	"common/service"
	"file-vault/src/db"
)

func main() {
	service.Main("file-vault", run)
}

func run(ctx context.Context) error {
	config, err := loadConfiguration()
	if err != nil {
		return err
	}
	if err := metrics.Listen(ctx, config.metricsPort); err != nil {
		return err
	}
	storage, err := newObjectStorage(config.storage)
	if err != nil {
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
		Addr: ":" + strconv.Itoa(config.port),
		Handler: newAPI(config, store, storage,
			authentication.NewIntrospector(config.gatewayURL), systemQuota{config.gatewayURL}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       time.Minute,
		WriteTimeout:      3 * time.Minute,
		IdleTimeout:       2 * time.Minute,
	}
	return service.Serve(ctx, server, "port", config.port, "root_path", config.rootPath)
}
