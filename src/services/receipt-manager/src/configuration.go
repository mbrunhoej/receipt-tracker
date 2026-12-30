package main

import (
	"common/environment"
	"common/postgres"
)

type configuration struct {
	rootPath   string
	version    string
	port       int
	gatewayURL string
	database   postgres.Config
}

func loadConfiguration() (configuration, error) {
	port, err := environment.Port("PORT", 8003)
	if err != nil {
		return configuration{}, err
	}
	database, err := postgres.LoadConfig("receipt_manager")
	if err != nil {
		return configuration{}, err
	}
	gatewayURL, err := environment.URL("GATEWAY_URL", "http://host.docker.internal:8000")
	if err != nil {
		return configuration{}, err
	}
	return configuration{
		rootPath:   environment.String("ROOT_PATH", "/api/receipt-manager"),
		version:    environment.String("VERSION", "0.0.0"),
		port:       port,
		gatewayURL: gatewayURL,
		database:   database,
	}, nil
}
