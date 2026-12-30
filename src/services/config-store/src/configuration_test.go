package main

import (
	"os"
	"reflect"
	"testing"

	"config-store/src/db"
)

// clearEnvironment unsets every variable the service reads and restores them after the test.
func clearEnvironment(t *testing.T) {
	t.Helper()
	for _, name := range []string{
		"PORT", "METRICS_PORT", "ROOT_PATH", "VERSION", "GATEWAY_URL", "DATABASE_NAME", "DATABASE_ADDRESS",
		"DATABASE_PORT", "DATABASE_USERNAME", "DATABASE_PASSWORD", "CONFIG_FILE_PATH",
	} {
		t.Setenv(name, "") // Registers the restore.
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLoadConfiguration(t *testing.T) {
	defaults := configuration{
		rootPath:    "/api/config-store",
		version:     "0.0.0",
		port:        8005,
		metricsPort: 8105,
		gatewayURL:  "http://host.docker.internal:8000",
		database: db.Config{
			Name:     "config_store",
			Address:  "host.docker.internal",
			Port:     5432,
			Username: "postgres",
			Password: "postgres",
		},
		system: system(7, 31, 3600),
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
		// TC2
		{"defaults", nil, defaults},
		// TC2
		{
			"all set",
			map[string]string{
				"PORT": "9000", "METRICS_PORT": "9100", "ROOT_PATH": "/config-api", "VERSION": "1.2.3",
				"GATEWAY_URL": "https://gateway.example:8443", "DATABASE_NAME": "settings",
				"DATABASE_ADDRESS": "db.example", "DATABASE_PORT": "6543",
				"DATABASE_USERNAME": "svc", "DATABASE_PASSWORD": "pw",
			},
			configuration{
				rootPath:    "/config-api",
				version:     "1.2.3",
				port:        9000,
				metricsPort: 9100,
				gatewayURL:  "https://gateway.example:8443",
				database: db.Config{
					Name: "settings", Address: "db.example", Port: 6543, Username: "svc", Password: "pw",
				},
				system: system(7, 31, 3600),
			},
		},
		{"empty root path", map[string]string{"ROOT_PATH": ""}, emptyRootPath},
		{"trailing slash", map[string]string{"GATEWAY_URL": "http://gateway:80/"}, trailingSlash},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			clearEnvironment(t)
			t.Setenv("CONFIG_FILE_PATH", writeConfigFile(t, configYAML("7", "31")))
			for name, value := range test.environment {
				t.Setenv(name, value)
			}
			got, err := loadConfiguration()
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, test.want) {
				t.Errorf("configuration = %+v, want %+v", got, test.want)
			}
		})
	}
}

// TC2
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
				t.Setenv("CONFIG_FILE_PATH", writeConfigFile(t, configYAML("7", "31")))
				t.Setenv(name, value)
				if _, err := loadConfiguration(); err == nil {
					t.Errorf("%s=%q was accepted", name, value)
				}
			})
		}
	}
}
