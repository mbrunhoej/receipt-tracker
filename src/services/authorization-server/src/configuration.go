package main

import (
	"errors"

	"common/environment"
)

const defaultHashingKey = "unset"

type configuration struct {
	rootPath string
	version  string
	port     int
	// metricsPort serves the metrics, apart from the API so that they stay private.
	metricsPort  int
	cacheAddress string
	cachePort    int
	hashingKey   string
	gatewayURL   string
}

func loadConfiguration() (configuration, error) {
	port, err := environment.Port("PORT", 8001)
	if err != nil {
		return configuration{}, err
	}
	metricsPort, err := environment.Port("METRICS_PORT", 8101)
	if err != nil {
		return configuration{}, err
	}
	cachePort, err := environment.Port("CACHE_PORT", 6379)
	if err != nil {
		return configuration{}, err
	}
	hashingKey := environment.String("HASHING_KEY", defaultHashingKey)
	if hashingKey == "" {
		return configuration{}, errors.New("HASHING_KEY must not be empty")
	}
	return configuration{
		rootPath:     environment.String("ROOT_PATH", "/api/authorization-server"),
		version:      environment.String("VERSION", "0.0.0"),
		port:         port,
		metricsPort:  metricsPort,
		cacheAddress: environment.String("CACHE_ADDRESS", "host.docker.internal"),
		cachePort:    cachePort,
		hashingKey:   hashingKey,
		gatewayURL:   environment.String("GATEWAY_URL", "http://host.docker.internal:8000"),
	}, nil
}
