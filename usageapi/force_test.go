package usageapi

import (
	"context"
	"net/http"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/McMelonTV/check-usage/internal/nativecli"
	"github.com/McMelonTV/check-usage/internal/providers"
	"github.com/McMelonTV/check-usage/internal/providers/claudeapi"
)

func TestForceUsageSkipsMinimumIntervals(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	token := testJWT(t, map[string]any{"exp": now.Add(time.Hour).Unix()})
	service := New(Config{
		AccountsFile: filepath.Join(t.TempDir(), "accounts.json"), CacheDir: t.TempDir(),
		Now: func() time.Time { return now }, MinRefreshInterval: time.Minute, ProviderMinRefresh: DefaultServerProviderMinRefresh(),
		HTTPClient: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			switch {
			case req.URL.Path == "/backend-api/wham/usage":
				return jsonResponse(200, `{"plan_type":"pro","rate_limit":{"primary_window":{"used_percent":10,"limit_window_seconds":18000}}}`), nil
			case req.URL.Path == "/backend-api/wham/rate-limit-reset-credits":
				return jsonResponse(200, `{"available_count":0,"total_earned_count":0,"credits":[]}`), nil
			case req.URL.Host == "api.deepseek.com":
				return jsonResponse(200, `{"is_available":true,"balance_infos":[{"currency":"USD","total_balance":"10.00"}]}`), nil
			default:
				return jsonResponse(200, `{"five_hour":{"utilization":3,"resets_at":null}}`), nil
			}
		})},
		NativeFetch: func(context.Context, string, nativecli.Config) (nativecli.Result, error) {
			return nativecli.Result{Usage: providers.Usage{Metrics: []providers.Metric{{Kind: providers.Percentage, Slot: providers.WeeklySlot, Used: new(float64(10))}}}}, nil
		},
	})
	expires := now.Add(time.Hour).Unix()
	if err := service.saveAccounts(&accountsStore{Accounts: []storedAccount{
		{ID: "codex", Name: "Codex", Provider: providers.Codex, AuthData: authData{Type: "chatgpt", AccessToken: &token, RefreshToken: new("rt")}},
		{ID: "claude", Name: "Claude", Provider: providers.Claude, PlanType: new("Pro"), AuthData: authData{Type: "oauth", AccessToken: new("at"), RefreshToken: new("rt"), ExpiresAt: &expires}},
		{ID: "deepseek", Name: "DeepSeek", Provider: providers.DeepSeek, AuthData: authData{Type: "api_key", APIKey: new("dk")}},
		{ID: "agy", Name: "Google", Provider: providers.Antigravity, AuthData: authData{Type: "native_cli", Native: &nativecli.Config{Driver: "agy"}}},
	}}); err != nil {
		t.Fatal(err)
	}
	check := func(step string, results []UsageResult, err error, cached bool) {
		t.Helper()
		if err != nil || len(results) != 4 {
			t.Fatalf("%s: %d results, %v", step, len(results), err)
		}
		for _, result := range results {
			if result.Error != "" || result.Cached != cached || result.RateLimitedUntilMillis != 0 {
				t.Errorf("%s: %s = %+v, want cached %v", step, result.Account.Name, result, cached)
			}
		}
	}
	results, err := service.Usage(t.Context(), "", true)
	check("first read", results, err, false)
	now = now.Add(15 * time.Second)
	results, err = service.Usage(t.Context(), "", true)
	check("automatic refresh", results, err, true)
	results, err = service.ForceUsage(t.Context(), "")
	check("forced refresh", results, err, false)
	for _, result := range results {
		interval := 30 * time.Second
		if result.Account.Provider == providers.Claude || result.Account.Provider == providers.Antigravity {
			interval = claudeapi.MinRefreshInterval
		}
		if result.FetchedAtMillis != now.UnixMilli() || result.RetryAtMillis != now.Add(interval).UnixMilli() {
			t.Errorf("%s: fetched %d, retry %d, want the interval to restart at %d", result.Account.Name, result.FetchedAtMillis, result.RetryAtMillis, now.UnixMilli())
		}
	}
	// Automatic refreshes wait out the interval that the forced one restarted.
	now = now.Add(28 * time.Second)
	results, err = service.Usage(t.Context(), "", true)
	check("automatic refresh after a forced one", results, err, true)
}

func TestForceUsageWaitsOutRateLimit(t *testing.T) {
	for _, provider := range []string{providers.DeepSeek, providers.Claude} {
		t.Run(provider, func(t *testing.T) {
			now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
			calls, limited := 0, false
			service := testService(t, &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				calls++
				if limited {
					response := jsonResponse(http.StatusTooManyRequests, `{}`)
					response.Header.Set("Retry-After", "420")
					return response, nil
				}
				return jsonResponse(200, `{"is_available":true,"balance_infos":[{"currency":"USD","total_balance":"5.00"}],"five_hour":{"utilization":3,"resets_at":null}}`), nil
			})})
			service.now, service.minRefresh = func() time.Time { return now }, time.Minute
			expires, checked := now.Add(time.Hour).Unix(), now.Unix()
			if err := service.saveAccounts(&accountsStore{Accounts: []storedAccount{{ID: "one", Name: "One", Provider: provider, PlanType: new("Pro"),
				AuthData: authData{APIKey: new("key"), AccessToken: new("at"), RefreshToken: new("rt"), ExpiresAt: &expires}}}}); err != nil {
				t.Fatal(err)
			}
			if err := service.saveCache("one", cacheEntry{PlanCheckedAt: checked}); err != nil {
				t.Fatal(err)
			}
			force := func() UsageResult {
				t.Helper()
				results, err := service.ForceUsage(t.Context(), "one")
				if err != nil {
					t.Fatal(err)
				}
				return results[0]
			}
			if result := force(); result.Error != "" || result.Cached || calls != 1 {
				t.Fatalf("first read: calls = %d, %+v", calls, result)
			}
			now, limited = now.Add(10*time.Second), true
			until := now.Add(7 * time.Minute)
			if result := force(); result.Error == "" || result.RateLimitedUntilMillis != until.UnixMilli() || calls != 2 {
				t.Fatalf("rate limited read: calls = %d, %+v", calls, result)
			}
			now, limited = until.Add(-10*time.Second), false
			if result := force(); !result.Cached || result.FetchedAtMillis == 0 || result.RateLimitedUntilMillis != until.UnixMilli() || result.RetryAtMillis != until.UnixMilli() || calls != 2 {
				t.Fatalf("forced through the backoff: calls = %d, %+v", calls, result)
			}
			now = until
			if result := force(); result.Error != "" || result.Cached || result.RateLimitedUntilMillis != 0 || calls != 3 {
				t.Fatalf("after the backoff: calls = %d, %+v", calls, result)
			}
		})
	}
}

func TestForceUsageAllowance(t *testing.T) {
	for _, provider := range []string{providers.DeepSeek, providers.Claude} {
		t.Run(provider, func(t *testing.T) {
			now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
			var calls atomic.Int32
			config := Config{
				AccountsFile: filepath.Join(t.TempDir(), "accounts.json"), CacheDir: t.TempDir(),
				Now: func() time.Time { return now }, MinRefreshInterval: time.Minute,
				HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
					calls.Add(1)
					return jsonResponse(200, `{"is_available":true,"balance_infos":[{"currency":"USD","total_balance":"5.00"}],"five_hour":{"utilization":3,"resets_at":null}}`), nil
				})},
			}
			service := New(config)
			expires := now.Add(24 * time.Hour).Unix()
			if err := service.saveAccounts(&accountsStore{Accounts: []storedAccount{{ID: "one", Name: "One", Provider: provider, PlanType: new("Pro"),
				AuthData: authData{APIKey: new("key"), AccessToken: new("at"), RefreshToken: new("rt"), ExpiresAt: &expires}}}}); err != nil {
				t.Fatal(err)
			}
			if err := service.saveCache("one", cacheEntry{PlanCheckedAt: now.Unix()}); err != nil {
				t.Fatal(err)
			}
			force := func(step string, read bool) {
				t.Helper()
				before := calls.Load()
				results, err := service.ForceUsage(t.Context(), "one")
				if err != nil || results[0].Error != "" {
					t.Fatalf("%s: %+v, %v", step, results, err)
				}
				if got := calls.Load() > before; got != read || results[0].Cached == read {
					t.Fatalf("%s: asked the provider %v, want %v", step, got, read)
				}
			}
			start := now
			force("first", true)
			for range 5 {
				now = now.Add(time.Second)
				force("mashing", false)
			}
			now = start.Add(10 * time.Second)
			force("second", true)
			now = start.Add(20 * time.Second)
			force("third", true)
			now = start.Add(30 * time.Second)
			if provider != providers.Claude {
				force("fourth without an allowance", true)
				return
			}
			force("fourth", false)
			// The allowance outlives a server restart.
			service = New(config)
			now = start.Add(3*time.Minute - time.Second)
			force("just before the refill", false)
			now = start.Add(3 * time.Minute)
			force("refilled one", true)
			now = now.Add(10 * time.Second)
			force("only one", false)
			// An unused allowance refills to the full burst and no further.
			start = start.Add(time.Hour)
			for i := range 3 {
				now = start.Add(time.Duration(i) * 10 * time.Second)
				force("full again", true)
			}
			now = start.Add(30 * time.Second)
			force("beyond the burst", false)
		})
	}
}

func TestForceUsageReusesReadThatFinishedWhileWaiting(t *testing.T) {
	service := testService(t, nil)
	started, release := make(chan struct{}, 2), make(chan struct{})
	service.nativeFetch = func(context.Context, string, nativecli.Config) (nativecli.Result, error) {
		started <- struct{}{}
		<-release
		return nativecli.Result{Usage: providers.Usage{Metrics: []providers.Metric{{Kind: providers.Percentage, Slot: providers.WeeklySlot, Used: new(float64(10))}}}}, nil
	}
	account, err := service.SaveNativeAccount(NativeAccount{Provider: providers.Antigravity, Config: nativecli.Config{Driver: "agy"}})
	if err != nil {
		t.Fatal(err)
	}
	automatic := make(chan struct{})
	go func() {
		defer close(automatic)
		_, _ = service.Usage(t.Context(), account.Account.ID, true)
	}()
	<-started
	requestedAt := service.now().Unix()
	forced := make(chan UsageResult)
	go func() { forced <- service.usageOne(t.Context(), account.Account.ID, refreshNow, requestedAt) }()
	close(release)
	<-automatic
	if result := <-forced; result.Error != "" || len(result.Metrics) != 1 || len(started) != 0 {
		t.Fatalf("forced refresh repeated the running probe: %+v", result)
	}
}
