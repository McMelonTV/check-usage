package usageapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/McMelonTV/check-usage/internal/nativecli"
	"github.com/McMelonTV/check-usage/internal/providers"
	"github.com/McMelonTV/check-usage/internal/providers/claudeapi"
	"github.com/McMelonTV/check-usage/internal/providers/codexapi"
	"github.com/McMelonTV/check-usage/internal/providers/cursorapi"
	"github.com/McMelonTV/check-usage/internal/usage"
)

// Config controls persistence, networking, and time for an embedded Service.
type Config struct {
	AccountsFile       string
	CacheDir           string
	HTTPClient         *http.Client
	UserAgent          string
	Now                func() time.Time
	NativeFetch        func(context.Context, string, nativecli.Config) (nativecli.Result, error)
	MinRefreshInterval time.Duration
	ProviderMinRefresh map[string]time.Duration
}

// DefaultServerProviderMinRefresh returns per-provider minimum refresh
// intervals used by the shared usage server.
func DefaultServerProviderMinRefresh() map[string]time.Duration {
	return map[string]time.Duration{
		providers.Codex:      30 * time.Second,
		providers.OpenCodeGo: 30 * time.Second,
		providers.DeepSeek:   30 * time.Second,
		providers.Cursor:     30 * time.Second,
	}
}

// Service is the high-level, credential-owning check-usage application API.
// Its methods are safe for concurrent use within one process.
type Service struct {
	nativeFetch        func(context.Context, string, nativecli.Config) (nativecli.Result, error)
	minRefresh         time.Duration
	providerMinRefresh map[string]time.Duration
	accountsFile       string
	cacheDir           string
	client             *http.Client
	userAgent          string
	now                func() time.Time
	mu                 sync.Mutex
	accountLocks       sync.Map
	browserSessions    map[string]cursorapi.LoginSession
}

// New creates a Service, applying platform defaults to omitted configuration.
func New(config Config) *Service {
	if strings.TrimSpace(config.AccountsFile) == "" {
		config.AccountsFile = DefaultAccountsPath()
	}
	if strings.TrimSpace(config.CacheDir) == "" {
		config.CacheDir = DefaultCacheDir()
	}
	if config.HTTPClient == nil {
		config.HTTPClient = &http.Client{Timeout: 20 * time.Second}
	}
	if strings.TrimSpace(config.UserAgent) == "" {
		config.UserAgent = codexapi.DefaultUserAgent
	}
	if config.Now == nil {
		config.Now = time.Now
	}
	if config.NativeFetch == nil {
		config.NativeFetch = nativecli.Fetch
	}
	var providerMinRefresh map[string]time.Duration
	if len(config.ProviderMinRefresh) > 0 {
		providerMinRefresh = make(map[string]time.Duration, len(config.ProviderMinRefresh))
		for provider, interval := range config.ProviderMinRefresh {
			if interval > 0 {
				providerMinRefresh[provider] = interval
			}
		}
	}
	return &Service{
		minRefresh:         config.MinRefreshInterval,
		providerMinRefresh: providerMinRefresh,
		nativeFetch:        config.NativeFetch,
		accountsFile:       config.AccountsFile, cacheDir: config.CacheDir,
		client: config.HTTPClient, userAgent: config.UserAgent, now: config.Now,
		browserSessions: make(map[string]cursorapi.LoginSession),
	}
}

func (service *Service) minRefreshFor(provider string) time.Duration {
	if interval, ok := service.providerMinRefresh[provider]; ok && interval > 0 {
		return interval
	}
	return service.minRefresh
}

// ListAccounts returns public account metadata grouped by provider, then sorted by display name.
func (service *Service) ListAccounts() ([]Account, error) {
	unlock, err := service.lockAccounts()
	if err != nil {
		return nil, err
	}
	defer unlock()
	store, err := service.loadAccounts()
	if err != nil {
		return nil, err
	}
	accounts := make([]Account, len(store.Accounts))
	for index := range store.Accounts {
		accounts[index] = store.Accounts[index].public()
	}
	sort.SliceStable(accounts, func(i, j int) bool {
		leftProvider := strings.ToLower(usage.ProviderName(accounts[i].Provider))
		rightProvider := strings.ToLower(usage.ProviderName(accounts[j].Provider))
		if leftProvider != rightProvider {
			return leftProvider < rightProvider
		}
		return strings.ToLower(accounts[i].Name) < strings.ToLower(accounts[j].Name)
	})
	return accounts, nil
}

// RenameAccount renames the account selected by ID, name, or email.
func (service *Service) RenameAccount(target, newName string) (AccountMutation, error) {
	unlock, err := service.lockAccounts()
	if err != nil {
		return AccountMutation{}, err
	}
	defer unlock()
	newName = strings.TrimSpace(newName)
	if newName == "" {
		return AccountMutation{}, fmt.Errorf("new account name cannot be empty")
	}
	store, err := service.loadAccounts()
	if err != nil {
		return AccountMutation{}, err
	}
	index, err := findAccount(store.Accounts, target)
	if err != nil {
		return AccountMutation{}, err
	}
	for other := range store.Accounts {
		if other != index && strings.EqualFold(strings.TrimSpace(store.Accounts[other].Name), newName) {
			return AccountMutation{}, fmt.Errorf("account name %q already exists", newName)
		}
	}
	store.Accounts[index].Name = newName
	if err := service.saveAccounts(store); err != nil {
		return AccountMutation{}, err
	}
	return AccountMutation{Action: "renamed", Account: store.Accounts[index].public()}, nil
}

// RemoveAccount deletes an account and its CLI usage cache.
func (service *Service) RemoveAccount(target string) (AccountMutation, error) {
	unlock, err := service.lockAccounts()
	if err != nil {
		return AccountMutation{}, err
	}
	defer unlock()
	store, err := service.loadAccounts()
	if err != nil {
		return AccountMutation{}, err
	}
	index, err := findAccount(store.Accounts, target)
	if err != nil {
		return AccountMutation{}, err
	}
	removed := store.Accounts[index]
	store.Accounts = append(store.Accounts[:index], store.Accounts[index+1:]...)
	if err := service.saveAccounts(store); err != nil {
		return AccountMutation{}, err
	}
	if err := os.Remove(service.cachePath(removed.ID)); err != nil && !os.IsNotExist(err) {
		return AccountMutation{}, err
	}
	return AccountMutation{Action: "removed", Account: removed.public()}, nil
}

// Settings returns the normalized dashboard settings.
func (service *Service) Settings() (Settings, error) {
	service.mu.Lock()
	defer service.mu.Unlock()
	return service.loadSettings()
}

// UpdateSettings normalizes and replaces the dashboard settings.
func (service *Service) UpdateSettings(settings Settings) (Settings, error) {
	service.mu.Lock()
	defer service.mu.Unlock()
	normalizeSettings(&settings)
	if err := service.saveSettings(settings); err != nil {
		return Settings{}, err
	}
	return settings, nil
}

// BeginDeviceAuth starts device authorization for an explicit provider.
func (service *Service) BeginDeviceAuth(ctx context.Context, provider string) (DeviceAuthSession, error) {
	if provider != providerCodex {
		return DeviceAuthSession{}, fmt.Errorf("provider %q does not support device authentication", provider)
	}
	response, err := codexapi.RequestDeviceUserCode(ctx, service.client)
	if err != nil {
		return DeviceAuthSession{}, err
	}
	interval, err := strconv.Atoi(strings.TrimSpace(response.Interval))
	if err != nil || interval < 1 {
		interval = 5
	}
	return DeviceAuthSession{
		Provider:  providerCodex,
		SessionID: response.DeviceAuthID, UserCode: response.UserCode,
		VerificationURL: codexapi.DeviceVerificationURL, PollIntervalSeconds: interval,
	}, nil
}

// PollDeviceAuth polls once and persists credentials when authorization completes.
func (service *Service) PollDeviceAuth(ctx context.Context, request DeviceAuthPoll) (DeviceAuthResult, error) {
	if request.Provider != providerCodex {
		return DeviceAuthResult{}, fmt.Errorf("provider %q does not support device authentication", request.Provider)
	}
	if strings.TrimSpace(request.SessionID) == "" || strings.TrimSpace(request.UserCode) == "" {
		return DeviceAuthResult{}, fmt.Errorf("session_id and user_code are required")
	}
	poll, pending, err := codexapi.PollDeviceToken(ctx, service.client, request.SessionID, request.UserCode)
	if err != nil {
		return DeviceAuthResult{}, err
	}
	if pending {
		return DeviceAuthResult{Status: "pending"}, nil
	}
	tokens, err := codexapi.ExchangeAuthorizationCode(ctx, service.client, poll.AuthorizationCode, codexapi.DeviceRedirectURI, poll.CodeVerifier)
	if err != nil {
		return DeviceAuthResult{}, err
	}
	if tokens.IDToken == "" || tokens.RefreshToken == "" {
		return DeviceAuthResult{}, fmt.Errorf("token exchange response missing required tokens")
	}
	identity, err := codexapi.ParseIdentity(tokens.IDToken)
	if err != nil {
		return DeviceAuthResult{}, err
	}
	name := strings.TrimSpace(request.Name)
	if name == "" {
		name = defaultAccountName(identity.Email, service.now())
	}
	candidate := storedAccount{
		ID: newAccountID(service.now()), Name: name, Provider: providerCodex,
		Email: stringPointer(identity.Email), PlanType: stringPointer(identity.PlanType),
		AuthData: authData{
			Type: "chatgpt", IDToken: &tokens.IDToken, AccessToken: &tokens.AccessToken,
			RefreshToken: &tokens.RefreshToken, AccountID: stringPointer(identity.AccountID),
		},
	}
	return service.saveLogin(candidate, strings.TrimSpace(request.Name) != "")
}

// BeginOAuthAuth starts a browser login for providers that use a pasted authorization code.
func (service *Service) BeginOAuthAuth(provider string) (OAuthSession, error) {
	if provider != providerClaude {
		return OAuthSession{}, fmt.Errorf("provider %q does not support browser code authentication", provider)
	}
	session, err := claudeapi.NewAuthSession()
	if err != nil {
		return OAuthSession{}, err
	}
	return OAuthSession{Provider: providerClaude, SessionID: session.SessionID(), VerificationURL: session.URL}, nil
}

// CompleteOAuthAuth exchanges the pasted code and persists the account.
func (service *Service) CompleteOAuthAuth(ctx context.Context, request OAuthComplete) (DeviceAuthResult, error) {
	if request.Provider != providerClaude {
		return DeviceAuthResult{}, fmt.Errorf("provider %q does not support browser code authentication", request.Provider)
	}
	session, err := claudeapi.ParseSessionID(request.SessionID)
	if err != nil {
		return DeviceAuthResult{}, err
	}
	login, err := claudeapi.CompleteLogin(ctx, service.client, session, request.Code, service.now())
	if err != nil {
		return DeviceAuthResult{}, err
	}
	name := strings.TrimSpace(request.Name)
	if name == "" {
		name = defaultAccountName(login.Email, service.now())
	}
	candidate := storedAccount{
		ID: newAccountID(service.now()), Name: name, Provider: providerClaude,
		Email: stringPointer(login.Email), PlanType: stringPointer(login.Plan),
		AuthData: authData{Type: "claude_oauth", AccountID: stringPointer(login.AccountUUID)},
	}
	setClaudeCredentials(&candidate, login.Credentials)
	return service.saveLogin(candidate, strings.TrimSpace(request.Name) != "")
}

func (service *Service) saveLogin(candidate storedAccount, explicitName bool) (DeviceAuthResult, error) {
	unlock, err := service.lockAccounts()
	if err != nil {
		return DeviceAuthResult{}, err
	}
	defer unlock()
	store, err := service.loadAccounts()
	if err != nil {
		return DeviceAuthResult{}, err
	}
	action := "added"
	if index := matchingLogin(store.Accounts, candidate, explicitName); index >= 0 {
		candidate.ID = store.Accounts[index].ID
		if !explicitName {
			candidate.Name = store.Accounts[index].Name
		}
		store.Accounts[index] = candidate
		action = "updated"
	} else {
		store.Accounts = append(store.Accounts, candidate)
	}
	if err := service.saveAccounts(store); err != nil {
		return DeviceAuthResult{}, err
	}
	account := candidate.public()
	return DeviceAuthResult{Status: "complete", Action: action, Account: &account}, nil
}

// SaveAPIKeyAccount creates an API-key account for a supported provider.
func (service *Service) SaveAPIKeyAccount(request APIKeyAccount) (AccountMutation, error) {
	provider, ok := providerDefinitions[request.Provider]
	if !ok || provider.Credentials != apiKeyCredentials {
		return AccountMutation{}, fmt.Errorf("provider %q does not support API-key accounts", request.Provider)
	}
	if strings.TrimSpace(request.APIKey) == "" {
		return AccountMutation{}, fmt.Errorf("api_key is required")
	}
	name := strings.TrimSpace(request.Name)
	if name == "" {
		name = provider.Name
	}
	unlock, err := service.lockAccounts()
	if err != nil {
		return AccountMutation{}, err
	}
	defer unlock()
	store, err := service.loadAccounts()
	if err != nil {
		return AccountMutation{}, err
	}
	if strings.TrimSpace(request.Account) != "" {
		index, err := findAccount(store.Accounts, request.Account)
		if err != nil {
			return AccountMutation{}, err
		}
		if store.Accounts[index].Provider != provider.ID {
			return AccountMutation{}, fmt.Errorf("account %q does not use provider %s", store.Accounts[index].Name, provider.Name)
		}
		store.Accounts[index].AuthData = authData{Type: string(apiKeyCredentials), APIKey: stringPointer(strings.TrimSpace(request.APIKey))}
		if err := service.saveAccounts(store); err != nil {
			return AccountMutation{}, err
		}
		if err := service.clearCache(store.Accounts[index].ID); err != nil {
			return AccountMutation{}, err
		}
		return AccountMutation{Action: "updated", Account: store.Accounts[index].public()}, nil
	}
	baseName := name
	for suffix := 2; accountNameExists(store.Accounts, name); suffix++ {
		name = fmt.Sprintf("%s %d", baseName, suffix)
	}
	account := storedAccount{ID: newAccountID(service.now()), Name: name, Provider: provider.ID, PlanType: stringPointer(provider.Plan), AuthData: authData{Type: string(apiKeyCredentials), APIKey: stringPointer(strings.TrimSpace(request.APIKey))}}
	store.Accounts = append(store.Accounts, account)
	if err := service.saveAccounts(store); err != nil {
		return AccountMutation{}, err
	}
	return AccountMutation{Action: "added", Account: account.public()}, nil
}

func accountNameExists(accounts []storedAccount, name string) bool {
	for _, account := range accounts {
		if strings.EqualFold(strings.TrimSpace(account.Name), strings.TrimSpace(name)) {
			return true
		}
	}
	return false
}

// refreshMode says when a usage read may ask the provider.
type refreshMode int

const (
	// cacheOnly never asks the provider.
	cacheOnly refreshMode = iota
	// refreshDue asks once the minimum interval and any backoff have passed.
	refreshDue
	// refreshNow skips the minimum interval. usageOne downgrades it when a
	// forced refresh has to wait, so the fetchers need not check for that.
	refreshNow
)

// forceFreshFor is how old a reading may be for a forced refresh to reuse it,
// so that pressing refresh repeatedly costs nothing.
const forceFreshFor = 10 * time.Second

// forceAllowance limits forced refreshes of one account: burst in a row, then
// one more per interval.
type forceAllowance struct {
	burst    int
	interval time.Duration
}

// forceAllowances lists the providers whose usage endpoint is known to be
// tightly limited. Claude publishes no numbers; clients have measured about 5
// quick requests and then 28 to 30 an hour, shared by every app on the account.
// Together with automatic refreshes this stays below that. Codex's own client
// polls every 5 to 60 seconds, and no limit is known for the others.
var forceAllowances = map[string]forceAllowance{
	providers.Claude: {burst: 3, interval: 3 * time.Minute},
}

// spendForce takes one forced refresh from the account's allowance and reports
// whether there was one left.
//
// Each forced refresh pays for one interval, starting now or where the last
// payment ends. Being paid up burst-1 intervals or less ahead leaves room for
// another.
func (entry *cacheEntry) spendForce(allowance forceAllowance, now time.Time) bool {
	paidUntil := time.Unix(max(entry.ForcePaidUntil, now.Unix()), 0)
	if paidUntil.Sub(now) > time.Duration(allowance.burst-1)*allowance.interval {
		return false
	}
	entry.ForcePaidUntil = paidUntil.Add(allowance.interval).Unix()
	return true
}

// Usage returns one account or all accounts when target is empty. When refresh
// is false it performs no provider requests and only reads cached data.
func (service *Service) Usage(ctx context.Context, target string, refresh bool) ([]UsageResult, error) {
	if refresh {
		return service.usage(ctx, target, refreshDue)
	}
	return service.usage(ctx, target, cacheOnly)
}

// ForceUsage is Usage for a refresh someone asked for by hand: it reads every
// selected account now instead of waiting out the minimum refresh intervals.
// Readings under forceFreshFor old are reused. Accounts whose provider answered
// HTTP 429, or whose forceAllowances entry is used up, refresh when next due.
func (service *Service) ForceUsage(ctx context.Context, target string) ([]UsageResult, error) {
	return service.usage(ctx, target, refreshNow)
}

func (service *Service) usage(ctx context.Context, target string, mode refreshMode) ([]UsageResult, error) {
	requestedAt := service.now().Unix()
	unlock, err := service.lockAccounts()
	if err != nil {
		return nil, err
	}
	store, err := service.loadAccounts()
	if err != nil {
		unlock()
		return nil, err
	}
	indexes, err := accountIndexes(store.Accounts, target)
	if err != nil {
		unlock()
		return nil, err
	}
	accounts := make([]storedAccount, 0, len(indexes))
	for _, index := range indexes {
		accounts = append(accounts, store.Accounts[index])
	}
	unlock()
	results := make([]UsageResult, len(accounts))
	// A slow native probe must not block account discovery or other providers.
	// Per-account locks coalesce overlapping device refreshes.
	var group sync.WaitGroup
	slots := make(chan struct{}, 4)
	for index, account := range accounts {
		group.Add(1)
		go func(index int, account storedAccount) {
			defer group.Done()
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-ctx.Done():
				results[index] = UsageResult{Account: account.public(), Error: "Usage refresh cancelled"}
				return
			}
			results[index] = service.usageOne(ctx, account.ID, mode, requestedAt)
		}(index, account)
	}
	group.Wait()
	return results, nil
}

func (service *Service) usageOne(ctx context.Context, id string, mode refreshMode, requestedAt int64) UsageResult {
	value, _ := service.accountLocks.LoadOrStore(id, &sync.Mutex{})
	lock := value.(*sync.Mutex)
	lock.Lock()
	defer lock.Unlock()
	unlock, err := service.lockAccounts()
	if err != nil {
		return UsageResult{Error: "Cannot lock server accounts"}
	}
	store, err := service.loadAccounts()
	if err != nil {
		unlock()
		return UsageResult{Error: "Cannot read server accounts"}
	}
	index, err := findAccount(store.Accounts, id)
	if err != nil {
		unlock()
		return UsageResult{Error: "Account was removed"}
	}
	account := store.Accounts[index]
	original := account
	unlock()
	if mode == refreshNow {
		previous, _, err := service.loadCache(id)
		if err != nil {
			return UsageResult{Account: account.public(), Error: "Cannot read server usage cache"}
		}
		allowance, limited := forceAllowances[account.Provider]
		switch {
		case previous.BackoffUntil > service.now().Unix():
			mode = refreshDue
		case previous.FetchedAt+int64(forceFreshFor.Seconds()) > requestedAt:
			// Includes a read that finished while this one waited for it.
			mode = cacheOnly
		case limited:
			if !previous.spendForce(allowance, service.now()) {
				mode = refreshDue
			} else if err := service.saveCache(id, previous); err != nil {
				return UsageResult{Account: account.public(), Error: "Cannot save server usage cache"}
			}
		}
	}
	result, changed, fetchErr := service.usageForAccount(ctx, &account, mode)
	if fetchErr != nil {
		result = UsageResult{Account: account.public(), Error: fetchErr.Error()}
	}
	entry, cached, cacheErr := service.loadCache(id)
	if cacheErr != nil {
		result.Error = "Cannot read server usage cache"
	}
	if cached && cacheErr == nil {
		result.FetchedAtMillis, result.RetryAtMillis = entry.FetchedAt*1000, entry.NextFetchAt*1000
		if result.Source == "" {
			result.Source = firstNonEmpty(entry.Source, "api")
		}
	}
	minRefresh := service.minRefreshFor(account.Provider)
	backingOff := entry.BackoffUntil > service.now().Unix()
	if backingOff {
		result.RateLimitedUntilMillis = entry.BackoffUntil * 1000
	}
	if minRefresh > 0 && (mode == refreshDue && entry.NextFetchAt <= service.now().Unix() || mode == refreshNow && !backingOff) {
		// A forced read may already have set a longer interval of its own.
		entry.NextFetchAt = max(entry.NextFetchAt, service.now().Add(minRefresh).Unix())
		if err := service.saveCache(id, entry); err != nil {
			result.Error = "Cannot save server usage cache"
		}
		result.RetryAtMillis = entry.NextFetchAt * 1000
	}
	unlock, err = service.lockAccounts()
	if err != nil {
		result.Error = "Cannot lock server accounts"
		return result
	}
	defer unlock()
	latest, err := service.loadAccounts()
	if err != nil {
		result.Error = "Cannot read server accounts"
		return result
	}
	index, err = findAccount(latest.Accounts, id)
	if err != nil {
		_ = service.clearCache(id)
		return UsageResult{Account: original.public(), Error: "Account was removed"}
	}
	// Do not overwrite a local credential replacement made during this probe.
	before, _ := json.Marshal(original.AuthData)
	current, _ := json.Marshal(latest.Accounts[index].AuthData)
	if changed && bytes.Equal(before, current) {
		latest.Accounts[index].AuthData = account.AuthData
		latest.Accounts[index].Email = account.Email
		latest.Accounts[index].PlanType = account.PlanType
		if err := service.saveAccounts(latest); err != nil {
			result.Error = "Cannot save renewed server credentials"
		}
	}
	result.Account = latest.Accounts[index].public()
	return result
}

// ResetCredits returns available credits for one account, optionally using cache only.
func (service *Service) ResetCredits(ctx context.Context, target string, refresh bool) (ResetCreditsResult, error) {
	unlock, err := service.lockAccounts()
	if err != nil {
		return ResetCreditsResult{}, err
	}
	store, err := service.loadAccounts()
	if err != nil {
		unlock()
		return ResetCreditsResult{}, err
	}
	index, err := findAccount(store.Accounts, target)
	if err != nil {
		unlock()
		return ResetCreditsResult{}, err
	}
	account := store.Accounts[index]
	unlock()
	if account.AuthData.Native == nil && service.minRefreshFor(account.Provider) == 0 {
		return service.legacyResetCredits(ctx, target, refresh)
	}
	definition, ok := providerDefinitions[account.Provider]
	if !ok || !definition.ResetCredits {
		return ResetCreditsResult{}, fmt.Errorf("banked resets are unavailable for %s", account.Provider)
	}
	results, err := service.Usage(ctx, account.ID, refresh)
	if err != nil {
		return ResetCreditsResult{}, err
	}
	service.mu.Lock()
	defer service.mu.Unlock()
	entry, _, err := service.loadCache(account.ID)
	if err != nil {
		return ResetCreditsResult{}, err
	}
	if entry.ResetCredits == nil {
		return ResetCreditsResult{}, fmt.Errorf("this account's source does not report banked reset details")
	}
	return ResetCreditsResult{Account: results[0].Account, Credits: publicResetCredits(entry.ResetCredits), Cached: results[0].Cached || results[0].Error != "" || entry.ResetFetchedAt < entry.FetchedAt}, nil
}

func (service *Service) legacyResetCredits(ctx context.Context, target string, refresh bool) (ResetCreditsResult, error) {
	unlock, err := service.lockAccounts()
	if err != nil {
		return ResetCreditsResult{}, err
	}
	defer unlock()
	store, err := service.loadAccounts()
	if err != nil {
		return ResetCreditsResult{}, err
	}
	index, err := findAccount(store.Accounts, target)
	if err != nil {
		return ResetCreditsResult{}, err
	}
	account := &store.Accounts[index]
	provider, ok := providerDefinitions[account.Provider]
	if !ok || !provider.ResetCredits {
		return ResetCreditsResult{}, fmt.Errorf("banked resets are unavailable for %s", account.Provider)
	}
	entry, cached, err := service.loadCache(account.ID)
	if err != nil {
		return ResetCreditsResult{}, err
	}
	if !refresh {
		if !cached || entry.ResetCredits == nil {
			return ResetCreditsResult{}, fmt.Errorf("no cached banked resets for account %q", account.Name)
		}
		return ResetCreditsResult{Account: account.public(), Credits: publicResetCredits(entry.ResetCredits), Cached: true}, nil
	}
	if account.AuthData.Native != nil {
		_, changed, fetchErr := service.nativeUsage(ctx, account, refreshDue)
		if changed {
			if err := service.saveAccounts(store); err != nil {
				return ResetCreditsResult{}, err
			}
		}
		if fetchErr != nil {
			return ResetCreditsResult{}, fetchErr
		}
		entry, _, err = service.loadCache(account.ID)
		if err != nil {
			return ResetCreditsResult{}, err
		}
		if entry.ResetCredits == nil {
			return ResetCreditsResult{}, fmt.Errorf("native CLI does not report banked reset details")
		}
		return ResetCreditsResult{Account: account.public(), Credits: publicResetCredits(entry.ResetCredits), Cached: entry.FetchedAt < service.now().Unix()}, nil
	}
	if provider.ID == providerClaude {
		return service.claudeResetCredits(ctx, store, account)
	}
	changed, err := service.refreshCredentials(ctx, account)
	if err != nil {
		return ResetCreditsResult{}, err
	}
	if changed {
		if err := service.saveAccounts(store); err != nil {
			return ResetCreditsResult{}, err
		}
	}
	credits, err := codexapi.FetchResetCredits(ctx, service.client, stringValue(account.AuthData.AccessToken), stringValue(account.AuthData.AccountID), service.userAgent)
	if err != nil {
		return ResetCreditsResult{}, err
	}
	now := service.now()
	entry.ResetCredits, entry.ResetFetchedAt = credits, now.Unix()
	if err := service.saveCache(account.ID, entry); err != nil {
		return ResetCreditsResult{}, err
	}
	return ResetCreditsResult{Account: account.public(), Credits: publicResetCredits(credits)}, nil
}

// claudeResetCredits refreshes a Claude account's usage, which carries its
// resets, honoring the usage throttle: within it the cached credits are
// returned and marked as cached.
func (service *Service) claudeResetCredits(ctx context.Context, store *accountsStore, account *storedAccount) (ResetCreditsResult, error) {
	usage, changed, err := service.claudeUsage(ctx, account, refreshDue)
	if changed {
		if saveErr := service.saveAccounts(store); saveErr != nil {
			return ResetCreditsResult{}, saveErr
		}
	}
	if err != nil {
		return ResetCreditsResult{}, err
	}
	entry, _, err := service.loadCache(account.ID)
	if err != nil {
		return ResetCreditsResult{}, err
	}
	if entry.ResetCredits == nil {
		if usage.Error != "" {
			return ResetCreditsResult{}, errors.New(usage.Error)
		}
		return ResetCreditsResult{}, fmt.Errorf("banked resets are unavailable for account %q", account.Name)
	}
	// Credits not read by this request (throttled, failed, or a malformed
	// reset block) are the cached ones.
	stale := usage.Cached || usage.Snapshot == nil || usage.Snapshot.CreditsError != ""
	return ResetCreditsResult{Account: account.public(), Credits: publicResetCredits(entry.ResetCredits), Cached: stale}, nil
}

func (service *Service) usageForAccount(ctx context.Context, account *storedAccount, mode refreshMode) (UsageResult, bool, error) {
	minRefresh := service.minRefreshFor(account.Provider)
	if mode == refreshDue && minRefresh > 0 && account.AuthData.Native == nil && account.Provider != providers.Claude {
		entry, exists, err := service.loadCache(account.ID)
		if err != nil {
			return UsageResult{}, false, err
		}
		if exists && entry.NextFetchAt > service.now().Unix() && entry.FetchedAt == 0 {
			return UsageResult{}, false, fmt.Errorf("provider refresh is backing off; try again later")
		}
		if exists && entry.FetchedAt > 0 && (entry.NextFetchAt > service.now().Unix() || service.now().Before(time.Unix(entry.FetchedAt, 0).Add(minRefresh))) {
			return service.usageForAccount(ctx, account, cacheOnly)
		}
	}
	if account.AuthData.Native != nil {
		return service.nativeUsage(ctx, account, mode)
	}
	provider, ok := providerDefinitions[account.Provider]
	if !ok {
		return UsageResult{}, false, fmt.Errorf("unsupported provider %q", account.Provider)
	}
	if account.Provider == providers.Antigravity {
		return UsageResult{}, false, fmt.Errorf("configure Antigravity as a native agy account on the server")
	}
	if provider.Credentials == apiKeyCredentials {
		entry, cached, err := service.loadCache(account.ID)
		if err != nil {
			return UsageResult{}, false, err
		}
		if mode == cacheOnly {
			if !cached || entry.ProviderUsage == nil {
				return UsageResult{}, false, fmt.Errorf("no cached usage for account %q", account.Name)
			}
			usage := *entry.ProviderUsage
			if account.Provider == providers.Cursor {
				usage = providers.NormalizeCursorUsage(usage)
			}
			resultAccount := account.public()
			if usage.Plan != "" {
				resultAccount.PlanType = usage.Plan
			}
			return UsageResult{Account: resultAccount, Metrics: publicMetrics(usage.Metrics), Cached: true}, false, nil
		}
		var usage providers.Usage
		changed := false
		if account.Provider == providerCursor {
			var token string
			usage, token, err = providers.FetchCursorUsage(ctx, service.client, stringValue(account.AuthData.APIKey), stringValue(account.AuthData.AccessToken), service.now())
			if err == nil && token != stringValue(account.AuthData.AccessToken) {
				account.AuthData.AccessToken = stringPointer(token)
				changed = true
			}
		} else {
			usage, err = fetchAPIKeyUsage(ctx, service.client, *account, service.userAgent)
		}
		if err != nil {
			if delay, limited := rateLimitDelay(err); limited {
				entry.backOff(service.now().Add(delay))
				if saveErr := service.saveCache(account.ID, entry); saveErr != nil {
					return UsageResult{}, false, saveErr
				}
			}
			if cached && entry.ProviderUsage != nil {
				cachedUsage := *entry.ProviderUsage
				resultAccount := account.public()
				if cachedUsage.Plan != "" {
					resultAccount.PlanType = cachedUsage.Plan
				}
				return UsageResult{Account: resultAccount, Metrics: publicMetrics(cachedUsage.Metrics), Cached: true, Error: err.Error()}, false, nil
			}
			return UsageResult{}, false, err
		}
		now := service.now()
		entry.ProviderUsage, entry.FetchedAt = &usage, now.Unix()
		if usage.Plan != "" && stringValue(account.PlanType) != usage.Plan {
			account.PlanType = &usage.Plan
			changed = true
		}
		if err := service.saveCache(account.ID, entry); err != nil {
			return UsageResult{}, false, err
		}
		return UsageResult{Account: account.public(), Metrics: publicMetrics(usage.Metrics)}, changed, nil
	}
	if provider.ID == providerClaude {
		return service.claudeUsage(ctx, account, mode)
	}
	entry, cached, err := service.loadCache(account.ID)
	if err != nil {
		return UsageResult{}, false, err
	}
	if mode == cacheOnly {
		result, ok := cachedUsageResult(account, entry, cached)
		if !ok {
			return UsageResult{}, false, fmt.Errorf("no cached usage for account %q", account.Name)
		}
		return result, false, nil
	}

	changed, err := service.refreshCredentials(ctx, account)
	if err != nil {
		if delay, limited := rateLimitDelay(err); limited {
			entry.backOff(service.now().Add(delay))
			if saveErr := service.saveCache(account.ID, entry); saveErr != nil {
				return UsageResult{}, false, saveErr
			}
		}
		if result, ok := cachedUsageResult(account, entry, cached); ok {
			result.Error = err.Error()
			return result, false, nil
		}
		return UsageResult{}, false, err
	}
	accessToken, accountID := stringValue(account.AuthData.AccessToken), stringValue(account.AuthData.AccountID)
	var usage *codexapi.RateLimitStatusPayload
	var credits *codexapi.ResetCreditsPayload
	var usageErr, creditsErr error
	var requests sync.WaitGroup
	requests.Add(2)
	go func() {
		defer requests.Done()
		usage, usageErr = codexapi.FetchUsage(ctx, service.client, accessToken, accountID, service.userAgent)
	}()
	go func() {
		defer requests.Done()
		credits, creditsErr = codexapi.FetchResetCredits(ctx, service.client, accessToken, accountID, service.userAgent)
	}()
	requests.Wait()
	if usageErr != nil {
		if delay, limited := rateLimitDelay(usageErr); limited {
			entry.backOff(service.now().Add(delay))
			if saveErr := service.saveCache(account.ID, entry); saveErr != nil {
				return UsageResult{}, changed, saveErr
			}
		}
		if result, ok := cachedUsageResult(account, entry, cached); ok {
			result.Error = usageErr.Error()
			return result, changed, nil
		}
		return UsageResult{}, changed, usageErr
	}
	now := service.now()
	snapshotCredits, snapshotCreditsErr := credits, creditsErr
	if creditsErr != nil && entry.ResetCredits != nil {
		snapshotCredits, snapshotCreditsErr = entry.ResetCredits, nil
	}
	snapshot := codexapi.BuildSnapshot(usage, snapshotCredits, snapshotCreditsErr, now)
	if creditsErr != nil {
		snapshot.CreditsError = codexapi.CreditsUnavailable
	}
	entry.PlanType, entry.RateLimit, entry.FetchedAt = usage.PlanType, usage.RateLimit, now.Unix()
	providerUsage := codexProviderUsage(usage)
	entry.ProviderUsage = &providerUsage
	if creditsErr == nil {
		entry.ResetCredits, entry.ResetFetchedAt = credits, now.Unix()
	}
	if err := service.saveCache(account.ID, entry); err != nil {
		return UsageResult{}, changed, err
	}
	if usage.PlanType != "" && stringValue(account.PlanType) != usage.PlanType {
		account.PlanType = &usage.PlanType
		changed = true
	}
	return UsageResult{Account: account.public(), Snapshot: publicSnapshot(snapshot), Metrics: publicMetrics(providerUsage.Metrics)}, changed, nil
}

func (service *Service) claudeUsage(ctx context.Context, account *storedAccount, mode refreshMode) (UsageResult, bool, error) {
	entry, cached, err := service.loadCache(account.ID)
	if err != nil {
		return UsageResult{}, false, err
	}
	cachedResult := func() (UsageResult, bool) {
		if !cached || entry.ProviderUsage == nil {
			return UsageResult{}, false
		}
		return UsageResult{Account: account.public(), Snapshot: claudeSnapshot(entry), Metrics: publicMetrics(entry.ProviderUsage.Metrics), Cached: true}, true
	}
	now := service.now()
	// The usage endpoint is rate limited: within the throttle window (shared
	// with the dashboard through the cache) serve the cache instead.
	if mode == cacheOnly || mode == refreshDue && entry.NextFetchAt > now.Unix() {
		if result, ok := cachedResult(); ok {
			return result, false, nil
		}
		if mode == cacheOnly {
			return UsageResult{}, false, fmt.Errorf("no cached usage for account %q", account.Name)
		}
	}
	credentials := claudeapi.Credentials{AccessToken: stringValue(account.AuthData.AccessToken), RefreshToken: stringValue(account.AuthData.RefreshToken)}
	if account.AuthData.ExpiresAt != nil {
		credentials.ExpiresAt = *account.AuthData.ExpiresAt
	}
	fetchPlan := providers.ClaudePlanDue(stringValue(account.PlanType), time.Unix(entry.PlanCheckedAt, 0), now)
	fetched, err := providers.FetchClaudeUsage(ctx, service.client, credentials, now, fetchPlan)
	changed := fetched.CredentialsChanged
	if changed {
		setClaudeCredentials(account, fetched.Credentials)
	}
	if err != nil {
		if delay, limited := claudeapi.RateLimitDelay(err); limited {
			entry.backOff(now.Add(delay))
			if saveErr := service.saveCache(account.ID, entry); saveErr != nil {
				return UsageResult{}, changed, saveErr
			}
		}
		if result, ok := cachedResult(); ok {
			result.Error = err.Error()
			return result, changed, nil
		}
		return UsageResult{}, changed, err
	}
	usage := fetched.Usage
	usage.Plan = firstNonEmpty(usage.Plan, stringValue(account.PlanType))
	entry.PlanType, entry.ProviderUsage, entry.FetchedAt = usage.Plan, &usage, now.Unix()
	entry.NextFetchAt = now.Add(claudeapi.MinRefreshInterval).Unix()
	if fetched.PlanChecked {
		entry.PlanCheckedAt = now.Unix()
	}
	if fetched.ResetCredits != nil {
		entry.ResetCredits, entry.ResetFetchedAt = fetched.ResetCredits, now.Unix()
	}
	if err := service.saveCache(account.ID, entry); err != nil {
		return UsageResult{}, changed, err
	}
	if usage.Plan != "" && stringValue(account.PlanType) != usage.Plan {
		account.PlanType = &usage.Plan
		changed = true
	}
	// Like Codex, a failed reset read falls back to cached credits but still
	// reports the failure.
	snapshot := claudeSnapshot(entry)
	if fetched.ResetError != nil {
		snapshot.CreditsError = codexapi.CreditsUnavailable
	}
	return UsageResult{Account: account.public(), Snapshot: snapshot, Metrics: publicMetrics(usage.Metrics)}, changed, nil
}

// claudeSnapshot builds a Claude account's snapshot from its cache entry,
// whose ProviderUsage must be set.
func claudeSnapshot(entry cacheEntry) *UsageSnapshot {
	var creditsErr error
	if entry.ResetCredits == nil {
		creditsErr = errResetCreditsNotCached
	}
	return publicSnapshot(providers.ClaudeSnapshot(*entry.ProviderUsage, entry.ResetCredits, creditsErr, time.Unix(entry.FetchedAt, 0)))
}

var errResetCreditsNotCached = errors.New("banked resets not cached")

// backOff records that the provider refused requests until the given time.
func (entry *cacheEntry) backOff(until time.Time) {
	entry.NextFetchAt, entry.BackoffUntil = until.Unix(), until.Unix()
}

func rateLimitDelay(err error) (time.Duration, bool) {
	if delay, limited := claudeapi.RateLimitDelay(err); limited {
		return delay, true
	}
	var codexErr *codexapi.HTTPError
	if errors.As(err, &codexErr) && codexErr.StatusCode == http.StatusTooManyRequests {
		return max(codexErr.RetryAfter, claudeapi.RateLimitBackoff), true
	}
	var cursorErr *cursorapi.HTTPError
	if errors.As(err, &cursorErr) && cursorErr.StatusCode == http.StatusTooManyRequests {
		return max(cursorErr.RetryAfter, claudeapi.RateLimitBackoff), true
	}
	var providerErr *providers.HTTPError
	if errors.As(err, &providerErr) && providerErr.StatusCode == http.StatusTooManyRequests {
		return max(providerErr.RetryAfter, claudeapi.RateLimitBackoff), true
	}
	return 0, false
}

func setClaudeCredentials(account *storedAccount, credentials claudeapi.Credentials) {
	account.AuthData.AccessToken = stringPointer(credentials.AccessToken)
	account.AuthData.RefreshToken = stringPointer(credentials.RefreshToken)
	account.AuthData.ExpiresAt = nil
	if credentials.ExpiresAt > 0 {
		expiresAt := credentials.ExpiresAt
		account.AuthData.ExpiresAt = &expiresAt
	}
}

func cachedUsageResult(account *storedAccount, entry cacheEntry, exists bool) (UsageResult, bool) {
	if !exists || entry.FetchedAt <= 0 || entry.ProviderUsage == nil {
		return UsageResult{}, false
	}
	creditsErr := error(nil)
	if entry.ResetCredits == nil {
		creditsErr = errResetCreditsNotCached
	}
	snapshot := codexapi.BuildSnapshot(
		&codexapi.RateLimitStatusPayload{PlanType: entry.PlanType, RateLimit: entry.RateLimit},
		entry.ResetCredits, creditsErr, time.Unix(entry.FetchedAt, 0),
	)
	usage := *entry.ProviderUsage
	return UsageResult{Account: account.public(), Snapshot: publicSnapshot(snapshot), Metrics: publicMetrics(usage.Metrics), Cached: true}, true
}

func (service *Service) refreshCredentials(ctx context.Context, account *storedAccount) (bool, error) {
	if account.AuthData.AccessToken == nil || account.AuthData.RefreshToken == nil {
		return false, fmt.Errorf("account %q is missing credentials", account.Name)
	}
	credentials := codexapi.Credentials{
		AccessToken: stringValue(account.AuthData.AccessToken), RefreshToken: stringValue(account.AuthData.RefreshToken),
		IDToken: stringValue(account.AuthData.IDToken), AccountID: stringValue(account.AuthData.AccountID),
	}
	updated, changed, err := codexapi.RefreshCredentials(ctx, service.client, credentials, service.now())
	if err != nil {
		return false, err
	}
	if changed {
		account.AuthData.AccessToken = &updated.AccessToken
		account.AuthData.RefreshToken = &updated.RefreshToken
		account.AuthData.IDToken = stringPointer(updated.IDToken)
	}
	return changed, nil
}

func findAccount(accounts []storedAccount, target string) (int, error) {
	target = strings.TrimSpace(target)
	if target == "" {
		return -1, fmt.Errorf("account target cannot be empty")
	}
	matches := make([]int, 0, 1)
	for index := range accounts {
		if accounts[index].ID == target || strings.EqualFold(strings.TrimSpace(accounts[index].Name), target) || strings.EqualFold(stringValue(accounts[index].Email), target) {
			matches = append(matches, index)
		}
	}
	if len(matches) == 0 {
		return -1, fmt.Errorf("account not found: %s", target)
	}
	if len(matches) > 1 {
		return -1, fmt.Errorf("multiple accounts match %q; use account ID", target)
	}
	return matches[0], nil
}

func accountIndexes(accounts []storedAccount, target string) ([]int, error) {
	if strings.TrimSpace(target) != "" {
		index, err := findAccount(accounts, target)
		return []int{index}, err
	}
	indexes := make([]int, len(accounts))
	for index := range accounts {
		indexes[index] = index
	}
	return indexes, nil
}

func matchingLogin(accounts []storedAccount, candidate storedAccount, explicitName bool) int {
	for index := range accounts {
		if accounts[index].Provider != candidate.Provider {
			continue
		}
		matches := candidate.Email != nil && accounts[index].Email != nil && strings.EqualFold(*accounts[index].Email, *candidate.Email)
		if candidate.Provider == providerCursor && stringValue(candidate.AuthData.AccountID) != "" && stringValue(candidate.AuthData.AccountID) == stringValue(accounts[index].AuthData.AccountID) {
			matches = true
		}
		if !matches {
			continue
		}
		if explicitName && !strings.EqualFold(accounts[index].Name, candidate.Name) {
			continue
		}
		if accounts[index].PlanType != nil && candidate.PlanType != nil && !strings.EqualFold(*accounts[index].PlanType, *candidate.PlanType) {
			continue
		}
		return index
	}
	return -1
}

func defaultAccountName(email string, now time.Time) string {
	if at := strings.Index(email, "@"); at > 0 {
		return email[:at]
	}
	if strings.TrimSpace(email) != "" {
		return email
	}
	return fmt.Sprintf("account-%d", now.Unix())
}

func newAccountID(now time.Time) string {
	bytes := make([]byte, 12)
	if _, err := rand.Read(bytes); err != nil {
		return fmt.Sprintf("acc-%d", now.UnixNano())
	}
	return hex.EncodeToString(bytes)
}

func creditAvailable(credit codexapi.ResetCreditDetail) bool {
	return strings.EqualFold(strings.TrimSpace(credit.Status), "available")
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
