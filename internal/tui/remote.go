package tui

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"time"

	"github.com/McMelonTV/check-usage/internal/providers/codexapi"
	"github.com/McMelonTV/check-usage/internal/remote"
	"github.com/McMelonTV/check-usage/internal/storage"
	"github.com/McMelonTV/check-usage/usageapi"
	tea "github.com/charmbracelet/bubbletea"
)

func NewRemoteModel(connectionPath string, client *remote.Client) Model {
	prefsPath := filepath.Join(filepath.Dir(connectionPath), "client-display", "preferences.json")
	cachePath := filepath.Join(filepath.Dir(connectionPath), "client-display", "usage-cache.json")
	settings, err := storage.LoadSettings(prefsPath)
	if err != nil {
		settings = storage.DefaultSettings()
	}
	m := Model{remote: client, accountsPath: prefsPath, loading: true, settings: settings, resetCache: map[string]*codexapi.ResetCreditsPayload{}}
	m.rows, m.accounts = remote.Rows(remote.LoadDisplayCache(cachePath, client.Config.ServerID))
	for i := range m.rows {
		m.rows[i].Stale = true
	}
	m.initialized = len(m.rows) > 0
	m.loader = func(force bool) dashboardLoadedMsg {
		var results []usageapi.UsageResult
		var notice string
		var err error
		if force {
			var forced bool
			results, forced, err = client.ForceUsage(context.Background())
			notice = rateLimitNotice(results, time.Now())
			if !forced {
				notice = "Update the usage server to refresh on demand; it kept its minimum intervals."
			}
		} else {
			results, err = client.Usage(context.Background(), "", true)
		}
		if err != nil {
			return dashboardLoadedMsg{err: err}
		}
		if err := remote.SaveDisplayCache(cachePath, client.Config.ServerID, results); err != nil {
			return dashboardLoadedMsg{err: err}
		}
		settings, err := storage.LoadSettings(prefsPath)
		rows, accounts := remote.Rows(results)
		return dashboardLoadedMsg{rows: rows, accounts: accounts, settings: settings, resetCache: map[string]*codexapi.ResetCreditsPayload{}, notice: notice, err: err}
	}
	m.resetLoader = func(accountID string) (*codexapi.ResetCreditsPayload, error) {
		result, err := client.Resets(context.Background(), accountID)
		if err != nil {
			return nil, err
		}
		return remote.LocalCredits(result.Credits), nil
	}
	return m
}

// rateLimitNotice names the accounts a forced refresh could not read because
// their provider is rate limiting, and when the first of them can be read again.
func rateLimitNotice(results []usageapi.UsageResult, now time.Time) string {
	var limited []usageapi.UsageResult
	first := int64(math.MaxInt64)
	for _, result := range results {
		if result.RateLimitedUntilMillis > now.UnixMilli() {
			limited = append(limited, result)
			first = min(first, result.RateLimitedUntilMillis)
		}
	}
	until := time.UnixMilli(first).Format("15:04:05")
	switch len(limited) {
	case 0:
		return ""
	case 1:
		return limited[0].Account.Name + " is rate limited by its provider until " + until
	default:
		return fmt.Sprintf("%d accounts are rate limited by their providers, the first until %s", len(limited), until)
	}
}

func RunRemote(connectionPath string, client *remote.Client) error {
	program := tea.NewProgram(NewRemoteModel(connectionPath, client), tea.WithAltScreen(), tea.WithMouseCellMotion())
	_, err := program.Run()
	return err
}
func (m Model) renameAccount(id, name string) tea.Cmd {
	if m.remote == nil {
		return renameAccountCmd(m.accountsPath, id, name)
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := m.remote.Call(ctx, "accounts.rename", map[string]string{"account": id, "new_name": name}, nil)
		return storeSavedMsg{action: "Shared account renamed", reload: true, err: err}
	}
}
func (m Model) removeAccount(id, name string) tea.Cmd {
	if m.remote == nil {
		return removeAccountCmd(m.accountsPath, id, name)
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := m.remote.Call(ctx, "accounts.remove", map[string]string{"account": id}, nil)
		return storeSavedMsg{action: "Removed shared account " + name, reload: true, err: err}
	}
}
