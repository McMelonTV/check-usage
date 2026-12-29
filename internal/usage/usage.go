// Package usage fetches provider usage for saved accounts and formats it as dashboard rows and plain tables.
package usage

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/McMelonTV/check-usage/internal/providers"
	"github.com/McMelonTV/check-usage/internal/storage"
)

func CollectRows(accountsPath string, client *http.Client) ([]Row, error) {
	store, err := storage.LoadAccountsOrEmpty(accountsPath)
	if err != nil {
		return nil, err
	}
	cache, err := storage.LoadCache(store.Accounts)
	if err != nil {
		return nil, err
	}

	rows := make([]Row, len(store.Accounts))
	results := make(chan accountResult, len(store.Accounts))

	var wg sync.WaitGroup
	for i := range store.Accounts {
		wg.Add(1)
		acc := store.Accounts[i]
		previousCache := cache[acc.ID]
		go func(idx int, account storage.Account, previous storage.CacheEntry) {
			defer wg.Done()

			row := BaseRow(account)

			updated := account
			tokenRefreshed := false
			var cache *storage.CacheEntry
			if throttled, ok := ThrottledRow(account, previous, time.Now()); ok {
				results <- accountResult{Index: idx, Row: throttled, Updated: updated}
				return
			}
			result, fetchErr := FetchProviderUsage(context.Background(), client, account)
			if fetchErr != nil {
				if providerCredentialError(fetchErr) || authenticationRequired(fetchErr) {
					row = AuthenticationRequiredRow(account)
				} else {
					row = CachedOrUnavailableRow(account, previous, time.Now())
				}
				if !result.NextFetchAt.IsZero() {
					// Rate limited: back off, and show the cache as a throttled
					// row instead of a stale one while it is still recent.
					cache = &storage.CacheEntry{NextFetchAt: result.NextFetchAt.Unix()}
					previous.NextFetchAt = cache.NextFetchAt
					if throttled, ok := ThrottledRow(account, previous, time.Now()); ok {
						row = throttled
					}
				}
				if result.AccountChanged {
					updated, tokenRefreshed = result.Account, true
				}
				results <- accountResult{Index: idx, Row: row, Updated: updated, TokenRefreshed: tokenRefreshed, Cache: cache}
				return
			}
			updated, tokenRefreshed = result.Account, result.AccountChanged
			ApplyProviderUsage(&row, result.Usage)
			now := time.Now()
			cache = &storage.CacheEntry{PlanType: row.Plan, ProviderUsage: &result.Usage, RateLimit: result.RateLimit, FetchedAt: now.Unix()}
			if !result.NextFetchAt.IsZero() {
				cache.NextFetchAt = result.NextFetchAt.Unix()
			}
			if !result.PlanCheckedAt.IsZero() {
				cache.PlanCheckedAt = result.PlanCheckedAt.Unix()
			}
			if result.ResetCredits != nil {
				cache.ResetCredits, cache.ResetFetchedAt = result.ResetCredits, now.Unix()
				setResetCredits(&row, result.ResetCredits, now)
			} else if row.SupportsResetCredits {
				if previous.ResetCredits != nil {
					setResetCredits(&row, previous.ResetCredits, now)
					row.ResetsStale = true
				} else if result.ResetError != nil {
					row.ResetCredits = "unavailable"
				}
			}

			results <- accountResult{Index: idx, Row: row, Updated: updated, TokenRefreshed: tokenRefreshed, Cache: cache}
		}(i, acc, previousCache)
	}

	wg.Wait()
	close(results)

	accountsChanged := false
	for result := range results {
		rows[result.Index] = result.Row
		if result.TokenRefreshed {
			store.Accounts[result.Index] = result.Updated
			accountsChanged = true
		}
		if result.Cache != nil {
			if err := storage.MergeAccountCache(result.Updated.ID, *result.Cache); err != nil {
				return nil, err
			}
		}
	}

	if accountsChanged {
		if err := storage.SaveAccounts(accountsPath, store); err != nil {
			return nil, err
		}
	}

	SortRows(rows)
	return rows, nil
}

// SortAccounts groups accounts by provider display name, then alphabetically by
// account name. Provider names are compared case-insensitively so the order
// matches the provider column shown in the dashboard.
func SortAccounts(accounts []storage.Account) {
	sort.SliceStable(accounts, func(i, j int) bool {
		leftProvider := strings.ToLower(ProviderName(accounts[i].Provider))
		rightProvider := strings.ToLower(ProviderName(accounts[j].Provider))
		if leftProvider != rightProvider {
			return leftProvider < rightProvider
		}
		return strings.ToLower(accounts[i].Name) < strings.ToLower(accounts[j].Name)
	})
}

// SortRows groups rows by provider display name, then alphabetically by account
// name. Provider aliases resolve to the same display name, keeping their
// accounts in one group.
func SortRows(rows []Row) {
	sort.SliceStable(rows, func(i, j int) bool {
		leftProvider := rowProviderSortName(rows[i])
		rightProvider := rowProviderSortName(rows[j])
		if leftProvider != rightProvider {
			return leftProvider < rightProvider
		}
		return rowAccountSortName(rows[i]) < rowAccountSortName(rows[j])
	})
}

func rowProviderSortName(row Row) string {
	if row.ProviderID != "" {
		return strings.ToLower(ProviderName(row.ProviderID))
	}
	return strings.ToLower(row.Provider)
}

func rowAccountSortName(row Row) string {
	if row.SortName != "" {
		return row.SortName
	}
	return strings.ToLower(row.Name)
}

func BaseRow(account storage.Account) Row {
	provider, _ := ProviderFor(account.Provider)
	return Row{
		ID:                   account.ID,
		Name:                 account.Name,
		ProviderID:           account.Provider,
		Provider:             ProviderName(account.Provider),
		Email:                ValueOrDash(account.Email),
		Plan:                 AccountPlan(account),
		Metrics:              emptyProviderMetrics(account.Provider),
		ResetCredits:         "-",
		SupportsResetCredits: provider.ResetCredits,
		SortName:             strings.ToLower(account.Name),
	}
}

func CachedRows(accounts []storage.Account, cache map[string]storage.CacheEntry, now time.Time) ([]Row, time.Time) {
	rows := make([]Row, 0, len(accounts))
	var newest time.Time
	for _, account := range accounts {
		row := BaseRow(account)
		entry, ok := cache[account.ID]
		if !ok || entry.FetchedAt <= 0 {
			row.Loading = true
		} else if entry.ProviderUsage != nil {
			ApplyProviderUsage(&row, *entry.ProviderUsage)
			if row.SupportsResetCredits {
				if entry.ResetCredits != nil {
					setResetCredits(&row, entry.ResetCredits, now)
				} else {
					row.ResetCredits = "unavailable"
				}
			}
			fetchedAt := time.Unix(entry.FetchedAt, 0)
			if fetchedAt.After(newest) {
				newest = fetchedAt
			}
		} else {
			row.Loading = true
		}
		rows = append(rows, row)
	}
	SortRows(rows)
	return rows, newest
}

// throttledStaleAfter is how old throttled cached usage may be before the
// dashboard marks it stale anyway.
const throttledStaleAfter = 30 * time.Minute

// ThrottledRow returns the cached row for an account whose provider must
// not be asked again yet (see storage.CacheEntry.NextFetchAt).
func ThrottledRow(account storage.Account, entry storage.CacheEntry, now time.Time) (Row, bool) {
	if account.Provider == providers.Antigravity && entry.NextFetchAt > now.Unix() && (entry.ProviderUsage == nil || entry.FetchedAt <= 0) {
		return CachedOrUnavailableRow(account, entry, now), true
	}
	if entry.NextFetchAt <= now.Unix() || entry.ProviderUsage == nil || entry.FetchedAt <= 0 {
		return Row{}, false
	}
	rows, _ := CachedRows([]storage.Account{account}, map[string]storage.CacheEntry{account.ID: entry}, now)
	row := rows[0]
	row.Stale = now.Sub(time.Unix(entry.FetchedAt, 0)) > throttledStaleAfter
	return row, true
}

func ApplyProviderUsage(row *Row, usage providers.Usage) {
	if row.ProviderID == providers.Cursor {
		usage = providers.NormalizeCursorUsage(usage)
	}
	row.Plan = FirstNonEmpty(usage.Plan, row.Plan)
	row.Metrics = append([]providers.Metric(nil), usage.Metrics...)
}

// HasMetricGroups identifies providers whose independent families or pools
// share a set of columns under one account header.
func HasMetricGroups(row Row) bool {
	if row.ProviderID != providers.Antigravity && row.ProviderID != providers.Cursor {
		return false
	}
	for _, metric := range row.Metrics {
		if metric.Scope != "" {
			return true
		}
	}
	return false
}

// MetricGroupName is the family/pool name on a child row.
func MetricGroupName(row Row) string {
	if len(row.Metrics) > 0 {
		return row.Metrics[0].Scope
	}
	return ""
}

// MetricGroupValues removes redundant per-cell scope markers after the scope
// has been named on the child row. Its independent limits still share a scope.
func MetricGroupValues(row Row) Row {
	row.Metrics = append([]providers.Metric(nil), row.Metrics...)
	for i := range row.Metrics {
		row.Metrics[i].Scope = ""
	}
	row.SupportsResetCredits = false
	return row
}

func MetricGroupSlots(row Row) []providers.MetricSlot {
	var slots []providers.MetricSlot
	for _, slot := range Slots {
		if _, ok := MetricForSlot(row, slot); ok {
			slots = append(slots, slot)
		}
	}
	return slots
}

// MetricRows keeps model families with overlapping windows visible in tabular
// clients. Account identity and selection belong to the original account.
func MetricRows(row Row) []Row {
	seen := map[providers.MetricSlot]bool{}
	multiple := false
	for _, metric := range row.Metrics {
		multiple = multiple || seen[metric.Slot]
		seen[metric.Slot] = true
	}
	if !multiple {
		return []Row{row}
	}
	var result []Row
	for _, metric := range row.Metrics {
		index := -1
		for i, part := range result {
			if part.Metrics[0].Scope != metric.Scope {
				continue
			}
			if _, occupied := MetricForSlot(part, metric.Slot); !occupied {
				index = i
				break
			}
		}
		if index < 0 {
			index = len(result)
			part := row
			part.Metrics = nil
			result = append(result, part)
		}
		result[index].Metrics = append(result[index].Metrics, metric)
	}
	return result
}

// ScopedMarker flags a provider-specific limit shown in a borrowed column.
const ScopedMarker = "✦"

// Slots are the three usage columns shared by every provider.
var Slots = [3]providers.MetricSlot{providers.SessionSlot, providers.WeeklySlot, providers.MonthlySlot}

// ColumnLabels are the headers of the usage columns.
var ColumnLabels = [3]string{"SESSION (~5h)", "WEEKLY", "MONTHLY"}

// SlotLabel is the short label for a slot, naming the scope for scoped metrics.
func SlotLabel(row Row, slot providers.MetricSlot) string {
	if metric, ok := MetricForSlot(row, slot); ok && metric.IsScoped() {
		if row.ProviderID == providers.Antigravity {
			window := "WEEKLY"
			if slot == providers.SessionSlot {
				window = "5H"
			}
			return strings.ToUpper(metric.Scope) + " " + window
		}
		return strings.ToUpper(metric.Scope)
	}
	return strings.ToUpper(string(slot))
}

func MetricForSlot(row Row, slot providers.MetricSlot) (providers.Metric, bool) {
	for _, metric := range row.Metrics {
		if metric.Slot == slot {
			return metric, true
		}
	}
	return providers.Metric{}, false
}

func providerSupportsUsageSlot(providerID string, slot providers.MetricSlot) bool {
	switch providerID {
	case providers.Codex, providers.Claude, providers.Antigravity:
		return slot == providers.SessionSlot || slot == providers.WeeklySlot
	case providers.OpenCodeGo:
		return slot == providers.SessionSlot || slot == providers.WeeklySlot || slot == providers.MonthlySlot
	case providers.Fireworks, providers.Vercel, providers.VercelTokenPass:
		return slot == providers.SessionSlot || slot == providers.MonthlySlot
	case providers.Cursor:
		return slot == providers.MonthlySlot
	default:
		return false
	}
}

func SlotText(row Row, slot providers.MetricSlot, now time.Time) string {
	if row.AuthRequired && slot == providers.SessionSlot {
		return credentialRequiredText(row)
	}
	if metric, ok := MetricForSlot(row, slot); ok {
		if row.Loading && metric.Used == nil && metric.Text == "" {
			return "loading…"
		}
		if text := MetricText(metric, now); metric.IsScoped() && text != "-" {
			// The scope name is shown with the reset time below the value.
			return ScopedMarker + " " + text
		}
		return MetricText(metric, now)
	}
	if row.Loading && providerSupportsUsageSlot(row.ProviderID, slot) {
		return "loading…"
	}
	return "-"
}

func ResetSlotText(row Row) string {
	if !row.SupportsResetCredits {
		return "-"
	}
	if row.Loading && row.ResetCredits == "-" {
		return "loading…"
	}
	return FirstNonEmpty(row.ResetCredits, "unavailable")
}

func CachedOrUnavailableRow(account storage.Account, entry storage.CacheEntry, now time.Time) Row {
	if entry.FetchedAt > 0 {
		rows, _ := CachedRows([]storage.Account{account}, map[string]storage.CacheEntry{account.ID: entry}, now)
		row := rows[0]
		row.Stale = true
		return row
	}
	row := BaseRow(account)
	row.Metrics = nil
	if row.SupportsResetCredits {
		row.ResetCredits = "unavailable"
	}
	return row
}

func AuthenticationRequiredRow(account storage.Account) Row {
	row := BaseRow(account)
	row.Metrics = nil
	if row.SupportsResetCredits {
		row.ResetCredits = "sign in required"
	}
	row.AuthRequired = true
	return row
}

func slotRank(slot providers.MetricSlot) (int, bool) {
	switch slot {
	case providers.SessionSlot:
		return 0, true
	case providers.WeeklySlot:
		return 1, true
	case providers.MonthlySlot:
		return 2, true
	default:
		return 0, false
	}
}

func IsSlotBlockedByLongerWindow(row Row, slot providers.MetricSlot) bool {
	rank, ok := slotRank(slot)
	if !ok {
		return false
	}
	if row.ProviderID == providers.Antigravity {
		target, ok := MetricForSlot(row, slot)
		if !ok {
			return false
		}
		for _, metric := range row.Metrics {
			otherRank, _ := slotRank(metric.Slot)
			if metric.Scope == target.Scope && otherRank > rank && metric.Used != nil && PercentValue(*metric.Used) >= 100 {
				return true
			}
		}
		return false
	}
	if target, ok := MetricForSlot(row, slot); ok && target.IsScoped() {
		// A scoped limit is blocked only by a longer shared limit (the weekly window).
		rank, _ = slotRank(providers.SessionSlot)
	}
	for _, metric := range row.Metrics {
		// Exhausting a scoped limit leaves the other windows usable.
		if metric.IsScoped() {
			continue
		}
		otherRank, ok := slotRank(metric.Slot)
		if !ok || otherRank <= rank {
			continue
		}
		if metric.Used == nil {
			continue
		}
		if PercentValue(*metric.Used) >= 100 {
			return true
		}
	}
	return false
}
