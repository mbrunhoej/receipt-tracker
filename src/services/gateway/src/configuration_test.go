package main

import (
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Tests run in src, one level below the directory the service is started from.
const localServicesFile = "../../../../deploy/local/gateway/services.yaml"

var localServices = map[string]string{
	"authorization-server": "localhost:8001",
	"config-store":         "localhost:8005",
	"file-vault":           "localhost:8002",
	"receipt-manager":      "localhost:8003",
	"user-manager":         "localhost:8004",
}

// clearEnvironment unsets every variable the service reads and restores them after the test.
// SERVICES_FILE_PATH is set, because its default does not resolve from the test directory.
func clearEnvironment(t *testing.T) {
	t.Helper()
	for _, name := range []string{"PORT", "METRICS_PORT", "ROOT_PATH", "VERSION"} {
		t.Setenv(name, "") // Registers the restore.
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("SERVICES_FILE_PATH", localServicesFile)
}

func writeServices(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "services.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// TC21, and TC19 through SERVICES_FILE_PATH
func TestLoadConfiguration(t *testing.T) {
	tests := []struct {
		name        string
		environment map[string]string
		want        configuration
	}{
		{"defaults", nil, configuration{version: "0.0.0", port: 8000, metricsPort: 8100, services: localServices}},
		{
			"all set",
			map[string]string{"PORT": "9000", "METRICS_PORT": "9100", "ROOT_PATH": "/api/gateway", "VERSION": "1.2.3"},
			configuration{
				rootPath: "/api/gateway", version: "1.2.3", port: 9000, metricsPort: 9100,
				services: localServices,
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
			if !reflect.DeepEqual(got, test.want) {
				t.Errorf("configuration = %+v, want %+v", got, test.want)
			}
		})
	}
}

// TC21
func TestLoadConfigurationInvalidPort(t *testing.T) {
	for _, name := range []string{"PORT", "METRICS_PORT"} {
		for _, value := range []string{"abc", "70000", ""} {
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

// TC19
func TestLoadServices(t *testing.T) {
	written := writeServices(t, `# Addresses inside the cluster

user-manager: "user-manager:8080"

receipt-manager: name.ns.svc.cluster.local:80
`)
	tests := []struct {
		name, path string
		want       map[string]string
	}{
		{"local file", localServicesFile, localServices},
		{"comment, blank line and quotes", written, map[string]string{
			"user-manager":    "user-manager:8080",
			"receipt-manager": "name.ns.svc.cluster.local:80",
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := loadServices(test.path)
			if err != nil {
				t.Fatal(err)
			}
			if !maps.Equal(got, test.want) {
				t.Errorf("services = %v, want %v", got, test.want)
			}
		})
	}
}

// TC20
func TestMissingServicesFile(t *testing.T) {
	clearEnvironment(t)
	path := filepath.Join(t.TempDir(), "absent.yaml")
	t.Setenv("SERVICES_FILE_PATH", path)
	_, err := loadConfiguration()
	if err == nil || !strings.Contains(err.Error(), path) {
		t.Errorf("error = %v, want one naming %s", err, path)
	}
}

// TC20
func TestInvalidServicesFile(t *testing.T) {
	tests := []struct {
		name, content string
	}{
		{"malformed", "user-manager: [localhost:8004"},
		{"top-level list", "- localhost:8001\n- localhost:8002\n"},
		{"empty", ""},
		{"blank address", `user-manager: ""`},
		{"no address", "user-manager:"},
		{"scheme", "user-manager: http://localhost:8004"},
		{"path", "user-manager: localhost:8004/api"},
		{"user info", "user-manager: admin:secret@localhost:8004"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := loadServices(writeServices(t, test.content))
			if err == nil {
				t.Errorf("%q was accepted as %v", test.content, got)
			}
		})
	}
}
