package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"common/metrics"
)

// configStore is limited by the context of each request.
var configStore = &http.Client{Transport: metrics.Transport("config-store")}

// settingsClient reads the system settings from config-store, through the gateway.
type settingsClient struct {
	gatewayURL string
}

// TokenExpire implements settingsReader. It has no fallback: a guess could keep users signed in
// for longer than the operator allows.
func (c settingsClient) TokenExpire(ctx context.Context) (time.Duration, error) {
	address := strings.TrimSuffix(c.gatewayURL, "/") + "/config-store/system"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return 0, err
	}
	response, err := configStore.Do(request)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("config-store answered with status %d", response.StatusCode)
	}

	// A pointer, because a missing value must not be read as 0, which means forever. The type is
	// also the range config-store allows.
	var settings struct {
		TokenExpireSeconds *uint32 `json:"tokenExpireSeconds"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxBodyBytes)).Decode(&settings); err != nil {
		return 0, fmt.Errorf("reading the answer from config-store: %w", err)
	}
	if settings.TokenExpireSeconds == nil {
		return 0, errors.New("the answer from config-store has no tokenExpireSeconds")
	}
	return time.Duration(*settings.TokenExpireSeconds) * time.Second, nil
}
