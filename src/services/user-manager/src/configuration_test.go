package main

import (
	"os"
	"testing"

	"user-manager/src/db"
)

// clearEnvironment unsets every variable the service reads and restores them after the test.
func clearEnvironment(t *testing.T) {
	t.Helper()
	for _, name := range []string{
		"PORT", "METRICS_PORT", "ROOT_PATH", "VERSION", "DATABASE_NAME", "DATABASE_ADDRESS", "DATABASE_PORT",
		"DATABASE_USERNAME", "DATABASE_PASSWORD",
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
		database: db.Config{
			Name:     "user_manager",
			Address:  "host.docker.internal",
			Port:     5432,
			Username: "postgres",
			Password: "postgres",
		},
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
			},
			configuration{
				rootPath:    "/users",
				version:     "1.2.3",
				port:        9000,
				metricsPort: 9100,
				database: db.Config{
					Name: "accounts", Address: "db.example", Port: 6543, Username: "svc", Password: "pw",
				},
			},
		},
		{"empty root path", map[string]string{"ROOT_PATH": ""}, emptyRootPath},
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

// TC28
func TestLoadConfigurationInvalidPort(t *testing.T) {
	for _, name := range []string{"PORT", "METRICS_PORT", "DATABASE_PORT"} {
		for _, value := range []string{"abc", "", "-1", "65536", "80.5"} {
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
