package remoteserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/McMelonTV/check-usage/internal/providers"
	"github.com/McMelonTV/check-usage/usageapi"
)

const (
	// T3 Code gives up on a quota source after 10 seconds.
	quotaWait = 8 * time.Second
	// A reading older than this is marked, since the format has no age field.
	quotaMaxAge = 15 * time.Minute
)

// quotaReport is the document T3 Code reads from an HTTP usage limit source.
// One invalid entry makes it reject the whole report.
type quotaReport struct {
	Version  int            `json:"version"`
	Accounts []quotaAccount `json:"accounts"`
}

type quotaAccount struct {
	ID      string        `json:"id"`
	Label   string        `json:"label"`
	Windows []quotaWindow `json:"windows"`
}

type quotaWindow struct {
	ID          string  `json:"id"`
	Kind        string  `json:"kind"`
	Label       string  `json:"label"`
	UsedPercent float64 `json:"usedPercent"`
	ResetsAt    string  `json:"resetsAt,omitempty"`
}

// serveQuota reports the limits of every account. Accounts still refreshing
// after wait are reported from their last reading.
func (handler *Handler) serveQuota(w http.ResponseWriter, r *http.Request, now time.Time, wait time.Duration) {
	accounts, err := handler.Service.ListAccounts()
	if err != nil {
		http.Error(w, `{"error":"cannot read server accounts"}`, http.StatusInternalServerError)
		return
	}
	var mu sync.Mutex
	latest := make([]usageapi.UsageResult, len(accounts))
	// A refresh may be renewing a login, so it outlives a caller that stops
	// waiting. Its reading is then cached for the next request.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 2*time.Minute)
	var group sync.WaitGroup
	for i, account := range accounts {
		group.Go(func() {
			for _, refresh := range []bool{false, true} {
				results, err := handler.Service.Usage(ctx, account.ID, refresh)
				if err != nil || len(results) != 1 {
					continue
				}
				mu.Lock()
				// Keep the last reading when a refresh fails without one.
				if len(results[0].Metrics) > 0 {
					latest[i] = results[0]
				}
				mu.Unlock()
			}
		})
	}
	done := make(chan struct{})
	go func() {
		defer cancel()
		group.Wait()
		close(done)
	}()
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
	case <-r.Context().Done():
		return
	}
	report := quotaReport{Version: 1, Accounts: make([]quotaAccount, len(accounts))}
	mu.Lock()
	for i, account := range accounts {
		report.Accounts[i] = quotaFor(account, latest[i], now)
	}
	mu.Unlock()
	_ = json.NewEncoder(w).Encode(report)
}

func quotaFor(account usageapi.Account, result usageapi.UsageResult, now time.Time) quotaAccount {
	quota := quotaAccount{ID: account.ID, Label: strings.TrimSpace(account.Name), Windows: []quotaWindow{}}
	provider := account.Provider
	if definition, ok := providers.Get(provider); ok {
		provider = definition.Name
	}
	if quota.Label == "" {
		quota.Label = provider
	} else if !strings.Contains(strings.ToLower(quota.Label), strings.ToLower(provider)) {
		quota.Label += " · " + provider
	}
	for i, metric := range result.Metrics {
		if metric.Kind != usageapi.Percentage || metric.Used == nil {
			continue
		}
		kind, label := quotaName(metric)
		window := quotaWindow{ID: fmt.Sprintf("%s-%d", metric.Slot, i), Kind: kind, Label: label, UsedPercent: min(100, max(0, *metric.Used))}
		if metric.ResetAt != nil {
			window.ResetsAt = time.Unix(*metric.ResetAt, 0).UTC().Format(time.RFC3339)
		}
		quota.Windows = append(quota.Windows, window)
	}
	switch {
	case len(result.Metrics) == 0:
		quota.Label += " (unavailable)"
	case now.Sub(time.UnixMilli(result.FetchedAtMillis)) > quotaMaxAge:
		quota.Label += " (outdated)"
	}
	return quota
}

// quotaName returns a limit's kind and display name. A scoped metric's slot is
// its real cadence only when its label says so, as in "GEMINI WEEKLY".
func quotaName(metric usageapi.Metric) (kind, label string) {
	slot := string(metric.Slot)
	if metric.IsScoped() {
		if strings.HasSuffix(strings.ToLower(metric.Label), " "+slot) {
			return slot, metric.Scope + " " + slot
		}
		return "other", metric.Scope
	}
	return slot, strings.ToUpper(slot[:1]) + slot[1:]
}
