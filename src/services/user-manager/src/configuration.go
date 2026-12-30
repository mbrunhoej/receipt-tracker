package main

import (
	"common/environment"
	"common/postgres"
	"common/servicekey"
)

type configuration struct {
	rootPath string
	version  string
	port     int
	// metricsPort serves the metrics, apart from the API so that they stay private.
	metricsPort int
	gatewayURL  string
	database    postgres.Config
	// serviceKey is what a service must send to look up a user.
	serviceKey string
	// trustedProxies is how many proxies stand between the internet and this service.
	trustedProxies int
}

func loadConfiguration() (configuration, error) {
	port, err := environment.Port("PORT", 8004)
	if err != nil {
		return configuration{}, err
	}
	metricsPort, err := environment.Port("METRICS_PORT", 8104)
	if err != nil {
		return configuration{}, err
	}
	database, err := postgres.LoadConfig("user_manager")
	if err != nil {
		return configuration{}, err
	}
	gatewayURL, err := environment.URL("GATEWAY_URL", "http://host.docker.internal:8000")
	if err != nil {
		return configuration{}, err
	}
	serviceKey, err := servicekey.Load()
	if err != nil {
		return configuration{}, err
	}
	trustedProxies, err := environment.TrustedProxies()
	if err != nil {
		return configuration{}, err
	}
	return configuration{
		rootPath:       environment.String("ROOT_PATH", "/api/user-manager"),
		version:        environment.String("VERSION", "0.0.0"),
		port:           port,
		metricsPort:    metricsPort,
		gatewayURL:     gatewayURL,
		database:       database,
		serviceKey:     serviceKey,
		trustedProxies: trustedProxies,
	}, nil
}
