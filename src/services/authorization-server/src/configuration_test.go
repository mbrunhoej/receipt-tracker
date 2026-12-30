package main

import (
	"os"
	"testing"
)

// clearEnvironment unsets every variable the service reads and restores them after the test.
func clearEnvironment(t *testing.T) {
	t.Helper()
	for _, name := range []string{
		"PORT", "METRICS_PORT", "ROOT_PATH", "VERSION", "CACHE_ADDRESS", "CACHE_PORT", "HASHING_KEY",
		"GATEWAY_URL",
	} {
		t.Setenv(name, "") // Registers the restore.
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
}

// TC21
func TestLoadConfiguration(t *testing.T) {
	defaults := configuration{
		rootPath:     "/api/authorization-server",
		version:      "0.0.0",
		port:         8001,
		metricsPort:  8101,
		cacheAddress: "host.docker.internal",
		cachePort:    6379,
		hashingKey:   "unset",
		gatewayURL:   "http://host.docker.internal:8000",
	}

	tests := []struct {
		name        string
		environment map[string]string
		want        configuration
	}{
		{"defaults", nil, defaults},
		{
			"all set",
			map[string]string{
				"PORT": "9000", "METRICS_PORT": "9100", "ROOT_PATH": "/auth", "VERSION": "1.2.3",
				"CACHE_ADDRESS": "cache.example", "CACHE_PORT": "6380", "HASHING_KEY": testKey,
				"GATEWAY_URL": "http://gateway.example",
			},
			configuration{
				rootPath:     "/auth",
				version:      "1.2.3",
				port:         9000,
				metricsPort:  9100,
				cacheAddress: "cache.example",
				cachePort:    6380,
				hashingKey:   testKey,
				gatewayURL:   "http://gateway.example",
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			clearEnvironment(t)
			for name, value := range test.environment {
				t.Setenv(name, value)
			}
			got, err := loadConfiguration()
			if err != nil {
				t.Fatal(err)
			}
			if got != test.want {
				t.Errorf("configuration = %+v, want %+v", got, test.want)
			}
		})
	}
}

// TC21
func TestLoadConfigurationInvalid(t *testing.T) {
	invalid := map[string][]string{"HASHING_KEY": {""}}
	for _, name := range []string{"PORT", "METRICS_PORT", "CACHE_PORT"} {
		invalid[name] = []string{"abc", "", "80.5", "-1"}
	}
	for name, values := range invalid {
		for _, value := range values {
			t.Run(name+"="+value, func(t *testing.T) {
				clearEnvironment(t)
				t.Setenv(name, value)
				if _, err := loadConfiguration(); err == nil {
					t.Errorf("%s=%q was accepted", name, value)
				}
			})
		}
	}
}
