// Command authorization-server signs users in and tells other services whose a token is.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"common/metrics"
	"common/service"
)

func main() {
	service.Main("authorization-server", run)
}

func run(ctx context.Context) error {
	config, err := loadConfiguration()
	if err != nil {
		return err
	}
	if err := metrics.Listen(ctx, config.metricsPort); err != nil {
		return err
	}
	if config.hashingKey == defaultHashingKey {
		slog.Warn("HASHING_KEY is not set, so anyone can sign tokens. Set it outside development.")
	}
	tokens := newValkeyStore(config.cacheAddress, config.cachePort)
	defer tokens.Close()
	if err := registerCacheMetrics(tokens); err != nil {
		return err
	}

	server := &http.Server{
		Addr: ":" + strconv.Itoa(config.port),
		Handler: newAPI(config,
			userClient{gatewayURL: config.gatewayURL, serviceKey: config.serviceKey},
			settingsClient{gatewayURL: config.gatewayURL}, tokens),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	return service.Serve(ctx, server, "port", config.port, "root_path", config.rootPath)
}
