package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"

	"go.yaml.in/yaml/v3"

	"common/environment"
	"common/postgres"
	"config-store/src/db"
)

type configuration struct {
	rootPath string
	version  string
	port     int
	// metricsPort serves the metrics, apart from the API so that they stay private.
	metricsPort int
	gatewayURL  string
	database    postgres.Config
	// system holds the system settings of the configuration file.
	system db.Settings
}

func loadConfiguration() (configuration, error) {
	port, err := environment.Port("PORT", 8005)
	if err != nil {
		return configuration{}, err
	}
	metricsPort, err := environment.Port("METRICS_PORT", 8105)
	if err != nil {
		return configuration{}, err
	}
	database, err := postgres.LoadConfig("config_store")
	if err != nil {
		return configuration{}, err
	}
	gatewayURL, err := environment.URL("GATEWAY_URL", "http://host.docker.internal:8000")
	if err != nil {
		return configuration{}, err
	}
	path := environment.String("CONFIG_FILE_PATH", "../../../config.yaml")
	content, err := os.ReadFile(path)
	if err != nil {
		return configuration{}, fmt.Errorf("reading the configuration file: %w", err)
	}
	system, err := parseSystemSettings(content)
	if err != nil {
		return configuration{}, fmt.Errorf("configuration file %s: %w", path, err)
	}
	return configuration{
		rootPath:    environment.String("ROOT_PATH", "/api/config-store"),
		version:     environment.String("VERSION", "0.0.0"),
		port:        port,
		metricsPort: metricsPort,
		gatewayURL:  gatewayURL,
		database:    database,
		system:      system,
	}, nil
}

// configurationFile holds text, because the YAML package would cut 1.5 down to 1 for an integer.
type configurationFile struct {
	TokenExpireSeconds string `yaml:"token_expire_seconds"`
	StorageQuotaMib    string `yaml:"storage_quota_mib"`
	MaxAccounts        string `yaml:"max_accounts"`
	ReceiptDefaults    struct {
		RightOfComplaintMonths string `yaml:"right_of_complaint_months"`
		WarrantyMonths         string `yaml:"warranty_months"`
	} `yaml:"receipt_defaults"`
}

// parseSystemSettings reads the project's config.yaml. Every setting must be in it.
func parseSystemSettings(content []byte) (db.Settings, error) {
	var file configurationFile
	decoder := yaml.NewDecoder(bytes.NewReader(content))
	// A misspelled key would otherwise be ignored.
	decoder.KnownFields(true)
	if err := decoder.Decode(&file); errors.Is(err, io.EOF) {
		return nil, errors.New("the file is empty")
	} else if err != nil {
		return nil, err
	}
	settings := db.Settings{}
	for _, entry := range []struct {
		name    string
		setting setting
		value   string
	}{
		{"token_expire_seconds", tokenExpireSeconds, file.TokenExpireSeconds},
		{"storage_quota_mib", storageQuotaMib, file.StorageQuotaMib},
		{"max_accounts", maxAccounts, file.MaxAccounts},
		{"receipt_defaults.right_of_complaint_months", rightOfComplaintMonths,
			file.ReceiptDefaults.RightOfComplaintMonths},
		{"receipt_defaults.warranty_months", warrantyMonths, file.ReceiptDefaults.WarrantyMonths},
	} {
		number, ok := entry.setting.parse(entry.value)
		if !ok {
			return nil, fmt.Errorf("%s must be a whole number from 0 to %d", entry.name, entry.setting.max)
		}
		settings[entry.setting.key] = strconv.FormatInt(number, 10)
	}
	return settings, nil
}
