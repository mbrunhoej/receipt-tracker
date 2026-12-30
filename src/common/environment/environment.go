// Package environment reads configuration from environment variables.
package environment

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// String returns the fallback only when the variable is unset; an empty value is kept.
func String(name, fallback string) string {
	if value, ok := os.LookupEnv(name); ok {
		return value
	}
	return fallback
}

// Port returns the fallback only when the variable is unset. An empty value is an error.
func Port(name string, fallback int) (int, error) {
	value, ok := os.LookupEnv(name)
	if !ok {
		return fallback, nil
	}
	port, err := strconv.ParseUint(value, 10, 16)
	if err != nil {
		return 0, fmt.Errorf("%s is not a valid port: %q", name, value)
	}
	return int(port), nil
}

// TrustedProxies reads how many proxies stand between the internet and the services. Each must add
// the address of its caller to X-Forwarded-For. Too high a number lets clients forge their address.
func TrustedProxies() (int, error) {
	const name = "TRUSTED_PROXIES"
	value := String(name, "1")
	count, err := strconv.ParseUint(value, 10, 8)
	if err != nil {
		return 0, fmt.Errorf("%s must be a whole number from 0 to 255, not %q", name, value)
	}
	return int(count), nil
}

// URL returns an http or https URL without a trailing slash, so that a path can be appended to it.
func URL(name, fallback string) (string, error) {
	value := String(name, fallback)
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", fmt.Errorf("%s must start with http:// or https:// and name a host", name)
	}
	return strings.TrimSuffix(value, "/"), nil
}
