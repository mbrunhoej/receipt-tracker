package main

import (
	"context"

	"common/settings"
)

// systemAccountLimit reads the largest number of accounts from config-store, through the gateway.
type systemAccountLimit struct {
	gatewayURL string
}

// MaxAccounts implements accountLimit.
func (l systemAccountLimit) MaxAccounts(ctx context.Context) (int64, error) {
	accounts, err := settings.System(ctx, l.gatewayURL, "maxAccounts")
	return int64(accounts), err
}
