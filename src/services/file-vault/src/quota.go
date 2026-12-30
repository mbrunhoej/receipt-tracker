package main

import (
	"context"

	"common/settings"
)

// systemQuota reads the storage quota from config-store, through the gateway.
type systemQuota struct {
	gatewayURL string
}

// StorageQuota implements quotaReader.
func (q systemQuota) StorageQuota(ctx context.Context) (int64, error) {
	mebibytes, err := settings.System(ctx, q.gatewayURL, "storageQuotaMib")
	return int64(mebibytes) << 20, err
}
