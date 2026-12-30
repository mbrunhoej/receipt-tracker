package main

import (
	"context"
	"time"

	"common/settings"
)

// settingsClient reads the system settings from config-store, through the gateway.
type settingsClient struct {
	gatewayURL string
}

// TokenExpire implements settingsReader. It has no fallback: a guess could keep users signed in
// for longer than the operator allows.
func (c settingsClient) TokenExpire(ctx context.Context) (time.Duration, error) {
	seconds, err := settings.System(ctx, c.gatewayURL, "tokenExpireSeconds")
	return time.Duration(seconds) * time.Second, err
}
