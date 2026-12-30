package main

import (
	"strings"

	"common/environment"
	"common/postgres"
)

type configuration struct {
	rootPath string
	version  string
	port     int
	// metricsPort serves the metrics, apart from the API so that they stay private.
	metricsPort int
	gatewayURL  string
	database    postgres.Config
	storage     objectStorageConfig
}

func loadConfiguration() (configuration, error) {
	port, err := environment.Port("PORT", 8002)
	if err != nil {
		return configuration{}, err
	}
	metricsPort, err := environment.Port("METRICS_PORT", 8102)
	if err != nil {
		return configuration{}, err
	}
	database, err := postgres.LoadConfig("file_vault")
	if err != nil {
		return configuration{}, err
	}
	gatewayURL, err := environment.URL("GATEWAY_URL", "http://host.docker.internal:8000")
	if err != nil {
		return configuration{}, err
	}
	return configuration{
		rootPath:    environment.String("ROOT_PATH", "/api/file-vault"),
		version:     environment.String("VERSION", "0.0.0"),
		port:        port,
		metricsPort: metricsPort,
		gatewayURL:  gatewayURL,
		database:    database,
		// The variables are named after MinIO, whose S3 client this service uses.
		storage: objectStorageConfig{
			address:   environment.String("MINIO_ADDRESS", "host.docker.internal:9000"),
			accessKey: environment.String("MINIO_ACCESS_KEY", "minioadmin"),
			secretKey: environment.String("MINIO_SECRET_KEY", "minioadmin"),
			bucket:    environment.String("MINIO_BUCKET_NAME", "receipt-tracker"),
			secure:    strings.EqualFold(environment.String("MINIO_SECURE", "false"), "true"),
		},
	}, nil
}
