package main

import (
	"os"
	"testing"

	"receipt-manager/src/db"
)

// clearEnvironment unsets every variable the service reads and restores them after the test.
func clearEnvironment(t *testing.T) {
	t.Helper()
	for _, name := range []string{
		"PORT", "METRICS_PORT", "ROOT_PATH", "VERSION", "GATEWAY_URL", "DATABASE_NAME", "DATABASE_ADDRESS",
		"DATABASE_PORT", "DATABASE_USERNAME", "DATABASE_PASSWORD",
	} {
		t.Setenv(name, "") // Registers the restore.
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLoadConfiguration(t *testing.T) {
	defaults := configuration{
		rootPath:    "/api/receipt-manager",
		version:     "0.0.0",
		port:        8003,
		metricsPort: 8103,
		gatewayURL:  "http://host.docker.internal:8000",
		database: db.Config{
			Name:     "receipt_manager",
			Address:  "host.docker.internal",
			Port:     5432,
			Username: "postgres",
			Password: "postgres",
		},
	}
	emptyRootPath := defaults
	emptyRootPath.rootPath = ""
	trailingSlash := defaults
	trailingSlash.gatewayURL = "http://gateway:80"

	tests := []struct {
		name        string
		environment map[string]string
		want        configuration
	}{
		// TC39
		{"defaults", nil, defaults},
		// TC40
		{
			"all set",
			map[string]string{
				"PORT": "9000", "METRICS_PORT": "9100", "ROOT_PATH": "/receipts-api", "VERSION": "1.2.3",
				"GATEWAY_URL": "https://gateway.example:8443", "DATABASE_NAME": "receipts",
				"DATABASE_ADDRESS": "db.example", "DATABASE_PORT": "6543",
				"DATABASE_USERNAME": "svc", "DATABASE_PASSWORD": "pw",
			},
			configuration{
				rootPath:    "/receipts-api",
				version:     "1.2.3",
				port:        9000,
				metricsPort: 9100,
				gatewayURL:  "https://gateway.example:8443",
				database: db.Config{
					Name: "receipts", Address: "db.example", Port: 6543, Username: "svc", Password: "pw",
				},
			},
		},
		{"empty root path", map[string]string{"ROOT_PATH": ""}, emptyRootPath},
		{"trailing slash", map[string]string{"GATEWAY_URL": "http://gateway:80/"}, trailingSlash},
		// TC16: only config-store reads that file.
		{"missing config file", map[string]string{"CONFIG_FILE_PATH": "/nonexistent/config.yaml"}, defaults},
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

// TC40
func TestLoadConfigurationInvalid(t *testing.T) {
	ports := []string{"abc", "", "-1", "65536", "80.5"}
	for name, values := range map[string][]string{
		"PORT":          ports,
		"METRICS_PORT":  ports,
		"DATABASE_PORT": ports,
		"GATEWAY_URL":   {"gateway:80", "gateway", "", "ftp://x", "http://"},
	} {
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
