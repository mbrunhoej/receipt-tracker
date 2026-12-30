package environment

import (
	"os"
	"testing"
)

const name = "COMMON_ENVIRONMENT_TEST"

func unset(t *testing.T) {
	t.Helper()
	t.Setenv(name, "") // Registers the restore.
	if err := os.Unsetenv(name); err != nil {
		t.Fatal(err)
	}
}

func TestString(t *testing.T) {
	unset(t)
	if got := String(name, "fallback"); got != "fallback" {
		t.Errorf("unset: got %q, want the fallback", got)
	}
	for _, value := range []string{"", "value"} {
		t.Setenv(name, value)
		if got := String(name, "fallback"); got != value {
			t.Errorf("got %q, want %q", got, value)
		}
	}
}

func TestPort(t *testing.T) {
	unset(t)
	if got, err := Port(name, 8000); got != 8000 || err != nil {
		t.Errorf("unset: got %d, %v, want the fallback", got, err)
	}
	t.Setenv(name, "65535")
	if got, err := Port(name, 8000); got != 65535 || err != nil {
		t.Errorf("got %d, %v, want 65535", got, err)
	}
	for _, value := range []string{"", "abc", "-1", "65536", "80.5"} {
		t.Setenv(name, value)
		if got, err := Port(name, 8000); err == nil {
			t.Errorf("%q was accepted as %d", value, got)
		}
	}
}

// UP26
func TestURL(t *testing.T) {
	unset(t)
	const fallback = "http://fallback:8000"
	if got, err := URL(name, fallback); got != fallback || err != nil {
		t.Errorf("unset: got %q, %v, want the fallback", got, err)
	}
	for value, want := range map[string]string{
		"http://gateway:80":            "http://gateway:80",
		"http://gateway:80/":           "http://gateway:80",
		"https://gateway.example:8443": "https://gateway.example:8443",
	} {
		t.Setenv(name, value)
		if got, err := URL(name, fallback); got != want || err != nil {
			t.Errorf("%q: got %q, %v, want %q", value, got, err, want)
		}
	}
	for _, value := range []string{"gateway:80", "gateway", "", "ftp://x", "http://"} {
		t.Setenv(name, value)
		if got, err := URL(name, fallback); err == nil {
			t.Errorf("%q was accepted as %q", value, got)
		}
	}
}
