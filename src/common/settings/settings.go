// Package settings reads the system settings from config-store, through the gateway.
package settings

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"common/metrics"
)

const maxResponseBytes = 64 << 10

// client is limited by the context of each request.
var client = &http.Client{Transport: metrics.Transport("config-store")}

// System returns the system setting with the given field name. It has no fallback, because a guess
// could be less strict than what the operator chose.
func System(ctx context.Context, gatewayURL, field string) (uint32, error) {
	address := strings.TrimSuffix(gatewayURL, "/") + "/config-store/system"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return 0, err
	}
	response, err := client.Do(request)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("config-store answered with status %d", response.StatusCode)
	}

	var fields map[string]json.RawMessage
	if err := json.NewDecoder(io.LimitReader(response.Body, maxResponseBytes)).Decode(&fields); err != nil {
		return 0, fmt.Errorf("reading the answer from config-store: %w", err)
	}
	// A pointer, because a missing value or null must not be read as 0, which has a meaning of its
	// own. The type is also the range config-store allows.
	var value *uint32
	if raw, ok := fields[field]; ok {
		if err := json.Unmarshal(raw, &value); err != nil {
			return 0, fmt.Errorf("reading %s from config-store: %w", field, err)
		}
	}
	if value == nil {
		return 0, fmt.Errorf("the answer from config-store has no %s", field)
	}
	return *value, nil
}
