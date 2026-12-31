// Package usageapi exposes the application capabilities of check-usage without
// requiring callers to parse terminal output or manage credential files.
package usageapi

import (
	"github.com/McMelonTV/check-usage/internal/nativecli"
	"github.com/McMelonTV/check-usage/internal/providers"
	"github.com/McMelonTV/check-usage/internal/providers/codexapi"
)

// ProtocolVersion is the compatibility version returned by rpc.discover.
const ProtocolVersion = "2.0"

// Account is the public, credential-free representation of a saved account.
type Account struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Provider string `json:"provider"`
	Email    string `json:"email,omitempty"`
	PlanType string `json:"plan_type,omitempty"`
	AuthType string `json:"auth_type"`
}

// Settings contains the preferences shared with the terminal dashboard.
type Settings struct {
	UsageDisplay       string `json:"usage_display"`
	BarFill            string `json:"bar_fill"`
	BarOrder           string `json:"bar_order"`
	ShowBar            *bool  `json:"show_bar,omitempty"`
	ShowPercent        *bool  `json:"show_percent,omitempty"`
	ShowReset          *bool  `json:"show_reset,omitempty"`
	ColorTheme         string `json:"color_theme"`
	AutoRefreshSeconds int    `json:"auto_refresh_seconds"`
	CompactMode        bool   `json:"compact_mode"`
	UsageLayout        string `json:"usage_layout"`
	// Lab settings opt in to experimental features.
	LabTiles bool `json:"lab_tiles"`
	LabCards bool `json:"lab_cards"`
}

// DeviceAuthSession contains the values an app displays after beginning login.
type DeviceAuthSession struct {
	Provider            string `json:"provider"`
	SessionID           string `json:"session_id"`
	UserCode            string `json:"user_code"`
	VerificationURL     string `json:"verification_url"`
	PollIntervalSeconds int    `json:"poll_interval_seconds"`
}

// DeviceAuthPoll identifies a device flow that should be polled once.
type DeviceAuthPoll struct {
	Provider  string `json:"provider"`
	SessionID string `json:"session_id"`
	UserCode  string `json:"user_code"`
	Name      string `json:"name,omitempty"`
}

// OAuthSession contains the URL an app opens to begin browser login. The user
// pastes the code shown after signing in into auth.oauth.complete.
type OAuthSession struct {
	Provider        string `json:"provider"`
	SessionID       string `json:"session_id"`
	VerificationURL string `json:"verification_url"`
}

// OAuthComplete finishes a browser login with the code pasted by the user.
type OAuthComplete struct {
	Provider  string `json:"provider"`
	SessionID string `json:"session_id"`
	Code      string `json:"code"`
	Name      string `json:"name,omitempty"`
}

// BrowserAuthSession contains the public portion of a browser login. The
// verifier stays in the Service that created it; poll using the same instance.
type BrowserAuthSession struct {
	Provider            string `json:"provider"`
	SessionID           string `json:"session_id"`
	VerificationURL     string `json:"verification_url"`
	PollIntervalSeconds int    `json:"poll_interval_seconds"`
}

// BrowserAuthPoll polls a login, optionally replacing a saved account's login.
type BrowserAuthPoll struct {
	Provider  string `json:"provider"`
	SessionID string `json:"session_id"`
	Name      string `json:"name,omitempty"`
	Account   string `json:"account,omitempty"`
}

// DeviceAuthResult is pending or complete. Complete results include the saved account.
type DeviceAuthResult struct {
	Status  string   `json:"status"`
	Action  string   `json:"action,omitempty"`
	Account *Account `json:"account,omitempty"`
}

// UsageResult contains one account snapshot or an account-scoped provider error.
type UsageResult struct {
	FetchedAtMillis int64 `json:"fetched_at_epoch_millis,omitempty"`
	RetryAtMillis   int64 `json:"retry_at_epoch_millis,omitempty"`
	// RateLimitedUntilMillis is set while the provider's own rate limit holds
	// back every refresh, including a forced one.
	RateLimitedUntilMillis int64          `json:"rate_limited_until_epoch_millis,omitempty"`
	Source                 string         `json:"source,omitempty"`
	Account                Account        `json:"account"`
	Snapshot               *UsageSnapshot `json:"snapshot,omitempty"`
	Metrics                []Metric       `json:"metrics,omitempty"`
	Cached                 bool           `json:"cached"`
	Error                  string         `json:"error,omitempty"`
}

// ResetCreditsResult contains reset-credit details for one account.
type ResetCreditsResult struct {
	Account Account       `json:"account"`
	Credits *ResetCredits `json:"credits,omitempty"`
	Cached  bool          `json:"cached"`
}

// AccountMutation describes a persisted account change.
type AccountMutation struct {
	Action  string  `json:"action"`
	Account Account `json:"account"`
}

// APIKeyAccount creates or updates an account for a provider authenticated by API key.
// The key is accepted only for this call and is never returned in results.
type APIKeyAccount struct {
	Account  string `json:"account,omitempty"`
	Provider string `json:"provider"`
	Name     string `json:"name,omitempty"`
	APIKey   string `json:"api_key"`
}

type storedAccount struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Provider string   `json:"provider"`
	Email    *string  `json:"email,omitempty"`
	PlanType *string  `json:"plan_type,omitempty"`
	AuthData authData `json:"auth_data"`
}

type authData struct {
	Native       *nativecli.Config `json:"native_cli,omitempty"`
	Type         string            `json:"type"`
	APIKey       *string           `json:"api_key,omitempty"`
	IDToken      *string           `json:"id_token,omitempty"`
	AccessToken  *string           `json:"access_token,omitempty"`
	RefreshToken *string           `json:"refresh_token,omitempty"`
	AccountID    *string           `json:"account_id,omitempty"`
	ExpiresAt    *int64            `json:"expires_at,omitempty"`
}

type accountsStore struct {
	Accounts []storedAccount `json:"accounts"`
}

type cacheEntry struct {
	NativeError    string                        `json:"native_error,omitempty"`
	Source         string                        `json:"source,omitempty"`
	PlanType       string                        `json:"plan_type,omitempty"`
	RateLimit      *codexapi.RateLimitDetails    `json:"rate_limit,omitempty"`
	ResetCredits   *codexapi.ResetCreditsPayload `json:"reset_credits,omitempty"`
	FetchedAt      int64                         `json:"fetched_at"`
	ResetFetchedAt int64                         `json:"reset_fetched_at,omitempty"`
	ProviderUsage  *providers.Usage              `json:"provider_usage,omitempty"`
	NextFetchAt    int64                         `json:"next_fetch_at,omitempty"`
	// BackoffUntil is the part of NextFetchAt the provider asked for with an
	// HTTP 429. Unlike the minimum interval, a forced refresh respects it.
	BackoffUntil int64 `json:"backoff_until,omitempty"`
	// ForcePaidUntil tracks the forced refresh allowance; see spendForce.
	ForcePaidUntil int64 `json:"force_paid_until,omitempty"`
	PlanCheckedAt  int64 `json:"plan_checked_at,omitempty"`
}

func (account storedAccount) public() Account {
	plan := stringValue(account.PlanType)
	if plan == "" {
		if provider, ok := providerDefinitions[account.Provider]; ok {
			plan = provider.Plan
		}
	}
	return Account{
		ID: account.ID, Name: account.Name, Provider: account.Provider,
		Email: stringValue(account.Email), PlanType: plan,
		AuthType: account.AuthData.Type,
	}
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func stringPointer(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}
