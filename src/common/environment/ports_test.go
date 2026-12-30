package environment

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Metrics TC19: everything started by "make run-solution" shares the ports of one machine.
func TestDefaultPortsAreDistinct(t *testing.T) {
	files, err := filepath.Glob("../../services/*/src/configuration.go")
	if err != nil || len(files) != 6 {
		t.Fatalf("found the configurations %q, %v, want those of 6 services", files, err)
	}
	users := map[string]string{
		"5432": "Postgres", "6379": "Valkey", "8080": "nginx", "8180": "the landing page",
		"8190": "the landing page's metrics", "9000": "RustFS", "9001": "the console of RustFS",
	}
	port := regexp.MustCompile(`environment\.Port\("(PORT|METRICS_PORT)", (\d+)\)`)
	for _, file := range files {
		service := strings.Split(filepath.ToSlash(file), "/")[3]
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		found := port.FindAllStringSubmatch(string(content), -1)
		if len(found) != 2 {
			t.Errorf("%s has the ports %q, want PORT and METRICS_PORT", service, found)
		}
		for _, match := range found {
			name, number := service+"'s "+match[1], match[2]
			if user, taken := users[number]; taken {
				t.Errorf("%s is %s, the port of %s", name, number, user)
			}
			users[number] = name
		}
	}
}
