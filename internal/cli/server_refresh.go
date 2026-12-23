package cli

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/McMelonTV/check-usage/usageapi"
)

const (
	usageRefreshInterval = time.Hour
	usageRefreshTimeout  = 5 * time.Minute
	// usageRefreshGrace is how long a stopping server waits for a refresh.
	usageRefreshGrace = 10 * time.Second
)

// refreshPeriodically calls refresh now and then once per interval until ctx
// ends. Stopping does not cancel a running refresh: it may be renewing a login,
// and the provider can replace the refresh token before the new one is saved.
func refreshPeriodically(ctx context.Context, interval time.Duration, refresh func(context.Context)) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		refreshCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), usageRefreshTimeout)
		refresh(refreshCtx)
		cancel()
		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
}

// refreshAllUsage updates every account's cached usage, renewing logins that
// are about to expire. Minimum intervals and rate-limit backoff still apply.
func refreshAllUsage(ctx context.Context, service *usageapi.Service) {
	results, err := service.Usage(ctx, "", true)
	if err != nil {
		fmt.Fprintln(os.Stderr, "background refresh:", err)
		return
	}
	for _, result := range results {
		if result.Error != "" {
			fmt.Fprintf(os.Stderr, "background refresh: %s: %s\n", result.Account.Name, result.Error)
		}
	}
}
