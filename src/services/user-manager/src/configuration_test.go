package main

import (
	"os"
	"strings"
	"testing"

	"user-manager/src/db"
)

// clearEnvironment unsets every variable the service reads and restores them after the test.
func clearEnvironment(t *testing.T) {
	t.Helper()
	for _, name := range []string{
		"PORT", "METRICS_PORT", "ROOT_PATH", "VERSION", "DATABASE_NAME", "DATABASE_ADDRESS", "DATABASE_PORT",
		"DATABASE_USERNAME", "DATABASE_PASSWORD", "SERVICE_KEY", "TRUSTED_PROXIES",
		"GATEWAY_URL",
	} {
		t.Setenv(name, "") // Registers the restore.
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLoadConfiguration(t *testing.T) {
	defaults := configuration{
		rootPath:    "/api/user-manager",
		version:     "0.0.0",
		port:        8004,
		metricsPort: 8104,
		gatewayURL:  "http://host.docker.internal:8000",
		database: db.Config{
			Name:     "user_manager",
			Address:  "host.docker.internal",
			Port:     5432,
			Username: "postgres",
			Password: "postgres",
		},
		serviceKey:     testServiceKey,
		trustedProxies: 1,
	}
	emptyRootPath := defaults
	emptyRootPath.rootPath = ""

	tests := []struct {
		name        string
		environment map[string]string
		want        configuration
	}{
		// TC27
		{"defaults", nil, defaults},
		// TC28
		{
			"all set",
			map[string]string{
				"PORT": "9000", "METRICS_PORT": "9100", "ROOT_PATH": "/users", "VERSION": "1.2.3",
				"DATABASE_NAME": "accounts", "DATABASE_ADDRESS": "db.example",
				"DATABASE_PORT": "6543", "DATABASE_USERNAME": "svc", "DATABASE_PASSWORD": "pw",
				"TRUSTED_PROXIES": "2", "GATEWAY_URL": "https://gateway.example:8443",
			},
			configuration{
				rootPath:    "/users",
				version:     "1.2.3",
				port:        9000,
				metricsPort: 9100,
				gatewayURL:  "https://gateway.example:8443",
				database: db.Config{
					Name: "accounts", Address: "db.example", Port: 6543, Username: "svc", Password: "pw",
				},
				serviceKey:     testServiceKey,
				trustedProxies: 2,
			},
		},
		{"empty root path", map[string]string{"ROOT_PATH": ""}, emptyRootPath},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			clearEnvironment(t)
			t.Setenv("SERVICE_KEY", testServiceKey)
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

// TC28
func TestLoadConfigurationInvalidPort(t *testing.T) {
	for _, name := range []string{"PORT", "METRICS_PORT", "DATABASE_PORT"} {
		for _, value := range []string{"abc", "", "-1", "65536", "80.5"} {
			t.Run(name+"="+value, func(t *testing.T) {
				clearEnvironment(t)
				t.Setenv("SERVICE_KEY", testServiceKey)
				t.Setenv(name, value)
				if _, err := loadConfiguration(); err == nil {
					t.Errorf("%s=%q was accepted", name, value)
				}
			})
		}
	}
}

// TC36
func TestServiceKeyIsRequired(t *testing.T) {
	const key = "0123456789abcdef0123456789abcdef"
	clearEnvironment(t)
	if _, err := loadConfiguration(); err == nil {
		t.Error("the service starts without SERVICE_KEY")
	}
	for _, value := range []string{"", key[:31]} {
		t.Setenv("SERVICE_KEY", value)
		_, err := loadConfiguration()
		if err == nil {
			t.Errorf("a key of %d characters was accepted", len(value))
		} else if value != "" && strings.Contains(err.Error(), value) {
			t.Errorf("the error contains the key: %v", err)
		}
	}
	t.Setenv("SERVICE_KEY", key)
	if config, err := loadConfiguration(); err != nil || config.serviceKey != key {
		t.Errorf("a key of 32 characters: %v", err)
	}
}

// TC78
func TestInvalidGatewayURL(t *testing.T) {
	for _, value := range []string{"gateway:80", "", "ftp://x"} {
		clearEnvironment(t)
		t.Setenv("SERVICE_KEY", testServiceKey)
		t.Setenv("GATEWAY_URL", value)
		if _, err := loadConfiguration(); err == nil || !strings.Contains(err.Error(), "GATEWAY_URL") {
			t.Errorf("GATEWAY_URL=%q: error = %v, want one that names it", value, err)
		}
	}
}

// TC7
func TestInvalidTrustedProxies(t *testing.T) {
	for _, value := range []string{"-1", "abc", ""} {
		clearEnvironment(t)
		t.Setenv("SERVICE_KEY", testServiceKey)
		t.Setenv("TRUSTED_PROXIES", value)
		if _, err := loadConfiguration(); err == nil {
			t.Errorf("TRUSTED_PROXIES=%q was accepted", value)
		}
	}
}
