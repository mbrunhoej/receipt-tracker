package main

import (
	"errors"
	"fmt"
	"net/url"
	"os"

	"go.yaml.in/yaml/v3"

	"common/environment"
)

type configuration struct {
	rootPath string
	version  string
	port     int
	// metricsPort serves the metrics, apart from the API so that they stay private.
	metricsPort int
	// services maps a service name to its host:port.
	services map[string]string
}

func loadConfiguration() (configuration, error) {
	port, err := environment.Port("PORT", 8000)
	if err != nil {
		return configuration{}, err
	}
	metricsPort, err := environment.Port("METRICS_PORT", 8100)
	if err != nil {
		return configuration{}, err
	}
	services, err := loadServices(
		environment.String("SERVICES_FILE_PATH", "../../../deploy/local/gateway/services.yaml"))
	if err != nil {
		return configuration{}, err
	}
	return configuration{
		rootPath:    environment.String("ROOT_PATH", ""),
		version:     environment.String("VERSION", "0.0.0"),
		port:        port,
		metricsPort: metricsPort,
		services:    services,
	}, nil
}

func loadServices(path string) (map[string]string, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading the services file: %w", err)
	}
	services, err := parseServices(content)
	if err != nil {
		return nil, fmt.Errorf("services file %s: %w", path, err)
	}
	return services, nil
}

func parseServices(content []byte) (map[string]string, error) {
	var services map[string]string
	if err := yaml.Unmarshal(content, &services); err != nil {
		return nil, err
	}
	if len(services) == 0 {
		return nil, errors.New("no services are defined")
	}
	for name, address := range services {
		target, err := url.Parse("http://" + address)
		if err != nil || target.Host != address || target.Hostname() == "" {
			return nil, fmt.Errorf("the address of %s must be host:port, not %q", name, address)
		}
	}
	return services, nil
}
