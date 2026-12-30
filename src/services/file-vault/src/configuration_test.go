package main

import (
	"os"
	"testing"

	"file-vault/src/db"
)

// clearEnvironment unsets every variable the service reads and restores them after the test.
func clearEnvironment(t *testing.T) {
	t.Helper()
	for _, name := range []string{
		"PORT", "METRICS_PORT", "ROOT_PATH", "VERSION", "GATEWAY_URL", "DATABASE_NAME", "DATABASE_ADDRESS",
		"DATABASE_PORT", "DATABASE_USERNAME", "DATABASE_PASSWORD", "MINIO_ADDRESS", "MINIO_ACCESS_KEY",
		"MINIO_SECRET_KEY", "MINIO_BUCKET_NAME", "MINIO_SECURE",
	} {
		t.Setenv(name, "") // Registers the restore.
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
}

// TC24, UP26
func TestLoadConfiguration(t *testing.T) {
	for _, test := range []struct {
		name        string
		environment map[string]string
		want        configuration
	}{
		{
			"defaults",
			nil,
			configuration{
				rootPath:    "/api/file-vault",
				version:     "0.0.0",
				port:        8002,
				metricsPort: 8102,
				gatewayURL:  "http://host.docker.internal:8000",
				database: db.Config{
					Name: "file_vault", Address: "host.docker.internal", Port: 5432,
					Username: "postgres", Password: "postgres",
				},
				storage: objectStorageConfig{
					address: "host.docker.internal:9000", accessKey: "minioadmin",
					secretKey: "minioadmin", bucket: "receipt-tracker", secure: false,
				},
			},
		},
		{
			"all set",
			map[string]string{
				"PORT": "9000", "METRICS_PORT": "9100", "ROOT_PATH": "/files", "VERSION": "1.2.3",
				"GATEWAY_URL": "https://gateway.example:8443", "DATABASE_NAME": "vault", "DATABASE_ADDRESS": "db.example",
				"DATABASE_PORT": "6543", "DATABASE_USERNAME": "svc", "DATABASE_PASSWORD": "pw",
				"MINIO_ADDRESS": "s3.example:9443", "MINIO_ACCESS_KEY": "key",
				"MINIO_SECRET_KEY": "secret", "MINIO_BUCKET_NAME": "bucket", "MINIO_SECURE": "true",
			},
			configuration{
				rootPath:    "/files",
				version:     "1.2.3",
				port:        9000,
				metricsPort: 9100,
				gatewayURL:  "https://gateway.example:8443",
				database: db.Config{
					Name: "vault", Address: "db.example", Port: 6543, Username: "svc", Password: "pw",
				},
				storage: objectStorageConfig{
					address: "s3.example:9443", accessKey: "key", secretKey: "secret",
					bucket: "bucket", secure: true,
				},
			},
		},
	} {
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

// TC24
func TestLoadConfigurationSecure(t *testing.T) {
	for value, want := range map[string]bool{
		"true": true, "True": true, "TRUE": true,
		"false": false, "": false, "1": false, "yes": false, "t": false,
	} {
		t.Run(value, func(t *testing.T) {
			clearEnvironment(t)
			t.Setenv("MINIO_SECURE", value)
			got, err := loadConfiguration()
			if err != nil {
				t.Fatal(err)
			}
			if got.storage.secure != want {
				t.Errorf("secure = %t, want %t", got.storage.secure, want)
			}
		})
	}
}

// TC24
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

// UP26
func TestLoadConfigurationInvalidGatewayURL(t *testing.T) {
	for _, value := range []string{"gateway:80", "gateway", "", "ftp://x", "http://"} {
		t.Run(value, func(t *testing.T) {
			clearEnvironment(t)
			t.Setenv("GATEWAY_URL", value)
			if _, err := loadConfiguration(); err == nil {
				t.Errorf("GATEWAY_URL=%q was accepted", value)
			}
		})
	}
}
