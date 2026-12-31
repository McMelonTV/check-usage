// Package tui implements the interactive Bubble Tea dashboard.
package tui

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/McMelonTV/check-usage/internal/login"
	"github.com/McMelonTV/check-usage/internal/providers"
	"github.com/McMelonTV/check-usage/internal/providers/claudeapi"
	"github.com/McMelonTV/check-usage/internal/providers/codexapi"
	"github.com/McMelonTV/check-usage/internal/providers/cursorapi"
	"github.com/McMelonTV/check-usage/internal/remote"
	"github.com/McMelonTV/check-usage/internal/storage"
	"github.com/McMelonTV/check-usage/internal/terminal"
	"github.com/McMelonTV/check-usage/internal/usage"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

const (
	tuiMaxWidth     = 120
	tuiWideAt       = 98
	tuiMinWidth     = 102
	tuiMinHeight    = 12
	tuiMinListLen   = 1
	tuiSettingsRows = 11
	tuiFooterHeight = 2
	tuiLabStart     = 9 // The first setting of the lab category.
)

type tuiTab int

const (
	usageTab tuiTab = iota
	resetsTab
	settingsTab
	tuiTabCount
)

var (
	accentColor   = lipgloss.AdaptiveColor{Light: "#087F72", Dark: "#63D8C5"}
	textColor     = lipgloss.AdaptiveColor{Light: "#20242C", Dark: "#E7EAF0"}
	mutedColor    = lipgloss.AdaptiveColor{Light: "#68707D", Dark: "#7F8794"}
	borderColor   = lipgloss.AdaptiveColor{Light: "#CFD5DD", Dark: "#333A46"}
	greenColor    = lipgloss.AdaptiveColor{Light: "#16824F", Dark: "#6DDBA2"}
	amberColor    = lipgloss.AdaptiveColor{Light: "#A15C00", Dark: "#F3B45A"}
	redColor      = lipgloss.AdaptiveColor{Light: "#B42335", Dark: "#FF7585"}
	blueColor     = lipgloss.AdaptiveColor{Light: "#1769AA", Dark: "#6CB6FF"}
	orangeColor   = lipgloss.AdaptiveColor{Light: "#B54708", Dark: "#FFB86B"}
	magentaColor  = lipgloss.AdaptiveColor{Light: "#A53A87", Dark: "#F18ACB"}
	dimTrackColor = lipgloss.AdaptiveColor{Light: "#DDE2E8", Dark: "#303743"}
	blockedColor  = lipgloss.AdaptiveColor{Light: "#7A2323", Dark: "#6B1F1F"}
	// scopedColor marks provider-specific limits; violet stays clear of the usage palettes.
	scopedColor    = lipgloss.AdaptiveColor{Light: "#6F42C1", Dark: "#B392F0"}
	tuiTitleStyle  = lipgloss.NewStyle().Bold(true).Foreground(textColor)
	tuiAccentStyle = lipgloss.NewStyle().Bold(true).Foreground(accentColor)
	tuiMutedStyle  = lipgloss.NewStyle().Foreground(mutedColor)
	tuiErrorStyle  = lipgloss.NewStyle().Bold(true).Foreground(redColor)
	tuiBorderStyle = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(borderColor).Padding(0, 1)
)

// tuiDataLoader reads the dashboard. With force it asks every provider now
// instead of accepting readings within their minimum refresh intervals.
type tuiDataLoader func(force bool) dashboardLoadedMsg

type resetLoader func(string) (*codexapi.ResetCreditsPayload, error)

type dashboardLoadedMsg struct {
	rows       []usage.Row
	accounts   []storage.Account
	settings   storage.Settings
	resetCache map[string]*codexapi.ResetCreditsPayload
	notice     string
	err        error
	at         time.Time
	version    int
}

type resetLoadedMsg struct {
	accountID string
	payload   *codexapi.ResetCreditsPayload
	err       error
}

type storeSavedMsg struct {
	action string
	reload bool
	err    error
}

type authCodeLoadedMsg struct {
	code    *codexapi.DeviceUserCodeResponse
	err     error
	version int
}

type authCompletedMsg struct {
	account storage.Account
	err     error
	version int
}

type authSavedMsg struct {
	err     error
	version int
}

type linkCopiedMsg struct {
	native  bool
	err     error
	version int
}

type autoRefreshTickMsg struct{ version int }

type spinnerTickMsg struct{}

type Model struct {
	remote       *remote.Client
	accountsPath string
	client       *http.Client
	loader       tuiDataLoader
	resetLoader  resetLoader

	rows           []usage.Row
	accounts       []storage.Account
	settings       storage.Settings
	tab            tuiTab
	cursor         int
	tabCursors     [tuiTabCount]int
	creditCursor   int
	settingsCursor int
	gridScroll     int

	width         int
	height        int
	loading       bool
	forcing       bool
	loadVersion   int
	initialized   bool
	showHelp      bool
	tabRowFocused bool
	spinnerStep   int
	lastUpdated   time.Time
	err           error
	notice        string

	resetPayload     *codexapi.ResetCreditsPayload
	resetCache       map[string]*codexapi.ResetCreditsPayload
	resetAccountID   string
	resetLoading     bool
	resetErr         error
	resetRowsFocused bool
	consumeArmed     string
	removeArmed      string

	editingName  bool
	nameInput    string
	nameCursor   int
	timerVersion int

	authActive            bool
	authLoading           bool
	authSaving            bool
	authCode              *codexapi.DeviceUserCodeResponse
	authErr               error
	authReauthID          string
	authVersion           int
	authProviderID        string
	authSelectingProvider bool
	authAPIKeyInput       string
	authClaudeSession     *claudeapi.AuthSession
	authCodeInput         string
	authLinkNotice        string
	authLink              string
	authCursorSession     *cursorapi.LoginSession
	authCancel            context.CancelFunc
	lastMouseTarget       string
	lastMouseAt           time.Time
}

func NewModel(accountsPath string, client *http.Client) Model {
	m := Model{
		accountsPath: accountsPath,
		client:       client,
		loading:      true,
		settings:     storage.DefaultSettings(),
	}
	// Local accounts have no server interval to skip, so every load is a full one.
	m.loader = func(bool) dashboardLoadedMsg {
		store, err := storage.LoadAccountsOrEmpty(accountsPath)
		if err != nil {
			return dashboardLoadedMsg{err: err}
		}
		if store.NeedsSave {
			if err := storage.SaveAccounts(accountsPath, store); err != nil {
				return dashboardLoadedMsg{err: err}
			}
		}

		rows, err := usage.CollectRows(accountsPath, client)
		if err != nil {
			return dashboardLoadedMsg{err: err}
		}
		store, err = storage.LoadAccountsOrEmpty(accountsPath)
		if err != nil {
			return dashboardLoadedMsg{err: err}
		}
		settings, err := storage.LoadSettings(accountsPath)
		if err != nil {
			return dashboardLoadedMsg{err: err}
		}
		cache, err := storage.LoadCache(store.Accounts)
		if err != nil {
			return dashboardLoadedMsg{err: err}
		}
		accounts := append([]storage.Account(nil), store.Accounts...)
		usage.SortAccounts(accounts)
		return dashboardLoadedMsg{rows: rows, accounts: accounts, settings: settings, resetCache: resetPayloadCache(cache)}
	}
	m.resetLoader = func(accountID string) (*codexapi.ResetCreditsPayload, error) {
		return loadResetCredits(accountsPath, accountID, client)
	}
	store, err := storage.LoadAccountsOrEmpty(accountsPath)
	if err != nil {
		m.err = err
		return m
	}
	if store.NeedsSave {
		if err := storage.SaveAccounts(accountsPath, store); err != nil {
			m.err = err
			return m
		}
	}
	settings, err := storage.LoadSettings(accountsPath)
	if err != nil {
		m.err = err
		return m
	}
	cache, err := storage.LoadCache(store.Accounts)
	if err != nil {
		m.err = err
		return m
	}
	m.accounts = append([]storage.Account(nil), store.Accounts...)
	usage.SortAccounts(m.accounts)
	m.rows, m.lastUpdated = usage.CachedRows(store.Accounts, cache, time.Now())
	m.resetCache = resetPayloadCache(cache)
	m.settings = settings
	m.initialized = true
	return m
}

func Run(accountsPath string, client *http.Client) error {
	program := tea.NewProgram(NewModel(accountsPath, client), tea.WithAltScreen(), tea.WithMouseCellMotion())
	_, err := program.Run()
	return err
}

func resetPayloadCache(cache map[string]storage.CacheEntry) map[string]*codexapi.ResetCreditsPayload {
	payloads := make(map[string]*codexapi.ResetCreditsPayload)
	for accountID, entry := range cache {
		if entry.ResetCredits != nil {
			payloads[accountID] = entry.ResetCredits
		}
	}
	return payloads
}

func loadResetCredits(accountsPath, accountID string, client *http.Client) (*codexapi.ResetCreditsPayload, error) {
	store, err := storage.LoadAccounts(accountsPath)
	if err != nil {
		return nil, err
	}
	idx, err := storage.FindAccount(store.Accounts, accountID)
	if err != nil {
		return nil, err
	}
	updated, changed, payload, err := usage.RefreshResetCredits(store.Accounts[idx], client)
	if changed {
		store.Accounts[idx] = updated
		if saveErr := storage.SaveAccounts(accountsPath, store); saveErr != nil {
			return nil, saveErr
		}
	}
	if err != nil {
		return nil, err
	}
	return payload, nil
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(m.loadDashboard(false), spinnerTick())
}

func (m Model) loadDashboard(force bool) tea.Cmd {
	loader, version := m.loader, m.loadVersion
	return func() tea.Msg {
		msg := loader(force)
		msg.at, msg.version = time.Now(), version
		return msg
	}
}

// applyLocalReload rebuilds the account list from the saved store and usage
// cache without any network traffic, so renames, removals, and new accounts
// appear immediately while the background refresh is still in flight.
func (m *Model) applyLocalReload() {
	if m.remote != nil {
		return
	}
	store, err := storage.LoadAccountsOrEmpty(m.accountsPath)
	if err != nil {
		return
	}
	cache, err := storage.LoadCache(store.Accounts)
	if err != nil {
		return
	}
	accounts := append([]storage.Account(nil), store.Accounts...)
	usage.SortAccounts(accounts)
	rows, newest := usage.CachedRows(store.Accounts, cache, time.Now())
	m.accounts = accounts
	m.rows = rows
	m.resetCache = resetPayloadCache(cache)
	if !newest.IsZero() {
		m.lastUpdated = newest
	}
	m.clampCursor()
}

func (m Model) loadSelectedResets() tea.Cmd {
	account, ok := m.selectedAccount()
	if !ok || m.resetLoader == nil {
		return nil
	}
	loader := m.resetLoader
	return func() tea.Msg {
		payload, err := loader(account.ID)
		return resetLoadedMsg{accountID: account.ID, payload: payload, err: err}
	}
}

func spinnerStepAt(now time.Time) int {
	return int(now.UnixMilli() / spinnerInterval.Milliseconds())
}

const spinnerInterval = 90 * time.Millisecond

func spinnerTick() tea.Cmd {
	return tea.Tick(spinnerInterval, func(time.Time) tea.Msg { return spinnerTickMsg{} })
}

func (m Model) scheduleAutoRefresh() tea.Cmd {
	if m.settings.AutoRefreshSeconds <= 0 {
		return nil
	}
	version := m.timerVersion
	duration := time.Duration(m.settings.AutoRefreshSeconds) * time.Second
	return tea.Tick(duration, func(time.Time) tea.Msg { return autoRefreshTickMsg{version: version} })
}

func (m Model) beginRefresh() (Model, tea.Cmd) {
	if m.loading {
		return m, nil
	}
	m.loading = true
	m.err = nil
	m.notice = ""
	m.spinnerStep = 0
	m.timerVersion++
	return m, tea.Batch(m.loadDashboard(false), spinnerTick())
}

// forceRefresh starts the refresh the user asked for. It replaces an automatic
// one that is still running, whose late result is then dropped by its version.
func (m Model) forceRefresh() (Model, tea.Cmd) {
	if m.forcing {
		return m, nil
	}
	if m.tab == resetsTab && len(m.resetAccounts()) > 0 {
		m.resetPayload, m.resetErr, m.resetAccountID = nil, nil, ""
		m.resetLoading = true
	}
	m.loading, m.forcing = true, true
	m.err = nil
	m.consumeArmed, m.removeArmed, m.notice = "", "", ""
	m.loadVersion++
	m.timerVersion++
	return m, tea.Batch(m.loadDashboard(true), spinnerTick())
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.editingName {
		if loaded, ok := msg.(dashboardLoadedMsg); ok && loaded.version == m.loadVersion {
			// New rows could move the account being renamed, so they wait for
			// the next refresh, which this load must not block.
			m.loading, m.forcing = false, false
			return m, m.scheduleAutoRefresh()
		}
		return m.updateNameEditor(msg)
	}

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height

	case dashboardLoadedMsg:
		if msg.version != m.loadVersion {
			return m, nil
		}
		m.loading, m.forcing = false, false
		m.err = msg.err
		if msg.err == nil {
			m.rows = msg.rows
			m.accounts = msg.accounts
			m.resetCache = msg.resetCache
			if m.resetAccountID != "" && !m.resetLoading && m.resetCache[m.resetAccountID] != nil {
				m.resetPayload = m.resetCache[m.resetAccountID]
				usage.SortResetCredits(m.resetPayload.Credits)
			}
			if !m.initialized {
				m.settings = msg.settings
			}
			m.initialized = true
			m.lastUpdated = msg.at
			m.clampCursor()
			if m.tab == resetsTab && m.resetAccountID == "" && len(m.resetAccounts()) > 0 {
				m.showFocusedResetCache()
				m.resetLoading = true
				m.notice = msg.notice
				return m, tea.Batch(m.scheduleAutoRefresh(), m.loadSelectedResets(), spinnerTick())
			}
			if msg.notice != "" {
				m.notice = msg.notice
			}
		} else if m.tab == resetsTab && m.resetAccountID == "" {
			m.showFocusedResetCache()
		}
		return m, m.scheduleAutoRefresh()

	case resetLoadedMsg:
		if msg.payload != nil {
			usage.SortResetCredits(msg.payload.Credits)
		}
		if msg.err == nil && msg.payload != nil {
			if m.resetCache == nil {
				m.resetCache = make(map[string]*codexapi.ResetCreditsPayload)
			}
			m.resetCache[msg.accountID] = msg.payload
		}
		if m.resetAccountID == msg.accountID {
			m.resetLoading = false
			m.resetAccountID = msg.accountID
			if msg.payload != nil {
				m.resetPayload = msg.payload
			}
			m.resetErr = msg.err
			m.creditCursor = 0
		}

	case storeSavedMsg:
		if msg.err != nil {
			m.notice = "Couldn’t save: " + msg.err.Error()
			return m, nil
		}
		if !msg.reload {
			m.notice = ""
			return m, nil
		}
		m.applyLocalReload()
		m.notice = msg.action
		m.removeArmed = ""
		m.loading = true
		m.timerVersion++
		return m, tea.Batch(m.loadDashboard(false), spinnerTick())

	case authCodeLoadedMsg:
		if msg.version != m.authVersion {
			return m, nil
		}
		m.authLoading = false
		m.authCode, m.authErr = msg.code, msg.err
		if msg.err != nil {
			return m, nil
		}
		m.authLoading = true
		return m, tea.Batch(m.showAuthLink(codexapi.DeviceVerificationURL), m.pollDeviceAuthorization(msg.code))

	case authCompletedMsg:
		if msg.version != m.authVersion {
			return m, nil
		}
		m.authLoading = false
		if msg.err != nil {
			m.authErr = msg.err
			return m, nil
		}
		m.authSaving = true
		return m, m.saveAuthenticatedAccount(msg.account)

	case linkCopiedMsg:
		if msg.version != m.authVersion {
			return m, nil
		}
		switch {
		case msg.err != nil:
			m.authLinkNotice = "Couldn’t copy link: " + msg.err.Error()
		case msg.native:
			m.authLinkNotice = "Link copied to clipboard"
		default:
			m.authLinkNotice = "Link sent to the terminal clipboard (OSC 52)"
		}
		return m, nil

	case authSavedMsg:
		if msg.version != m.authVersion {
			return m, nil
		}
		m.authSaving = false
		if msg.err != nil {
			m.authErr = msg.err
			return m, nil
		}
		m.clearAuthentication()
		m.notice = "Authentication finished"
		m.applyLocalReload()
		m.loading = true
		m.timerVersion++
		return m, tea.Batch(m.loadDashboard(false), spinnerTick())

	case autoRefreshTickMsg:
		if msg.version == m.timerVersion && !m.loading {
			updated, cmd := m.beginRefresh()
			return updated, cmd
		}

	case spinnerTickMsg:
		if m.loading || m.resetLoading || m.authActive {
			// Derive the frame from the clock so overlapping tick loops
			// cannot speed the animation up.
			m.spinnerStep = spinnerStepAt(time.Now())
			return m, spinnerTick()
		}

	case tea.MouseMsg:
		if m.authActive {
			return m.updateAuthMouse(msg)
		}
		return m.updateMouse(msg)

	case tea.KeyMsg:
		key := msg.String()
		if m.authActive {
			if m.authSelectingProvider {
				return m.updateProviderSelection(key)
			}
			if m.authProviderUsesAPIKey() {
				return m.updateAPIKeyAuthentication(msg)
			}
			if key == "ctrl+y" && m.authLink != "" {
				return m, m.copyAuthLink()
			}
			if m.authProviderUsesCode() {
				return m.updateCodeAuthentication(msg)
			}
			if key == "esc" {
				m.authVersion++
				m.clearAuthentication()
			}
			return m, nil
		}
		switch key {
		case "ctrl+c", "q":
			return m, tea.Quit
		case "?":
			m.showHelp = !m.showHelp
			return m, nil
		case "esc":
			if m.tab == resetsTab && m.resetRowsFocused {
				m.resetRowsFocused = false
				m.consumeArmed, m.notice = "", ""
				return m, nil
			}
			m.showHelp = false
			m.consumeArmed, m.removeArmed, m.notice = "", "", ""
			return m, nil
		}
		if m.showHelp {
			return m, nil
		}
		if key == "tab" {
			m.tabRowFocused = !m.tabRowFocused
			return m, nil
		}
		if m.tabRowFocused && (key == "left" || key == "right") {
			direction := 1
			if key == "left" {
				direction = -1
			}
			m.tabCursors[m.tab] = m.cursor
			m.tab = tuiTab((int(m.tab) + direction + int(tuiTabCount)) % int(tuiTabCount))
			m.cursor = m.tabCursors[m.tab]
			m.clampCursor()
			m.consumeArmed, m.removeArmed, m.notice = "", "", ""
			if m.tab == resetsTab && len(m.resetAccounts()) > 0 {
				m.resetRowsFocused = false
				m.showFocusedResetCache()
				m.resetLoading = true
				return m, tea.Batch(m.loadSelectedResets(), spinnerTick())
			}
			return m, nil
		}
		if key == "r" {
			updated, cmd := m.forceRefresh()
			return updated, cmd
		}
		if m.tabRowFocused {
			if key == "up" || key == "k" || key == "down" || key == "j" {
				m.tabRowFocused = false
				return m.updateActiveTab(key)
			}
			return m, nil
		}
		return m.updateActiveTab(key)
	}

	return m, nil
}

func (m Model) updateActiveTab(key string) (tea.Model, tea.Cmd) {
	switch m.tab {
	case usageTab:
		if layouts := m.settings.AvailableLayouts(); key == "v" && len(layouts) > 1 {
			m.settings.UsageLayout = layouts[(slices.Index(layouts, m.settings.UsageLayout)+1)%len(layouts)]
			m.gridScroll, m.removeArmed, m.notice = 0, "", ""
			return m, saveSettingsCmd(m.accountsPath, m.settings)
		}
		if grid, ok := m.usageGrid(); ok {
			// Accounts are selected and managed in the list only.
			m.gridScroll = grid.scrollBy(key)
			return m, nil
		}
		before := m.cursor
		m.cursor = moveCursor(m.cursor, len(m.rows), key)
		if before != m.cursor {
			m.removeArmed, m.notice = "", ""
		}
		switch key {
		case "a":
			return m.startAccountAdd()
		case "x":
			if account, ok := m.selectedRowAccount(); ok {
				return m.startAccountReauthentication(account)
			}
		case "e":
			if account, ok := m.selectedRowAccount(); ok {
				m.editingName = true
				m.nameInput = account.Name
				m.nameCursor = len([]rune(account.Name))
				m.notice = ""
			}
		case "d":
			if account, ok := m.selectedRowAccount(); ok {
				if m.removeArmed != account.ID {
					m.removeArmed = account.ID
					m.notice = "Press d again to remove " + account.Name
				} else {
					return m, m.removeAccount(account.ID, account.Name)
				}
			}
		}

	case resetsTab:
		if !m.resetRowsFocused {
			before := m.cursor
			m.cursor = moveCursor(m.cursor, len(m.resetAccounts()), key)
			if before != m.cursor {
				m.showFocusedResetCache()
			}
			if key == "enter" || key == "right" {
				account, ok := m.selectedAccount()
				if !ok {
					return m, nil
				}
				m.resetRowsFocused = true
				m.creditCursor = 0
				m.consumeArmed, m.notice = "", ""
				m.resetAccountID = account.ID
				m.resetLoading = true
				return m, tea.Batch(m.loadSelectedResets(), spinnerTick())
			}
			return m, nil
		}
		creditCount := 0
		if m.resetPayload != nil {
			creditCount = len(m.resetPayload.Credits)
		}
		before := m.creditCursor
		m.creditCursor = moveCursor(m.creditCursor, creditCount, key)
		if before != m.creditCursor {
			m.consumeArmed, m.notice = "", ""
		}
		if key == "left" {
			m.resetRowsFocused = false
			m.consumeArmed, m.notice = "", ""
		} else if key == "enter" {
			m.armResetConsumption()
		}

	case settingsTab:
		if key == "up" || key == "k" {
			m.settingsCursor = max(0, m.settingsCursor-1)
			return m, nil
		}
		if key == "down" || key == "j" {
			m.settingsCursor = min(tuiSettingsRows-1, m.settingsCursor+1)
			return m, nil
		}
		if key == "left" || key == "right" || key == "[" || key == "]" || key == "enter" || key == " " {
			direction := 1
			if key == "left" || key == "[" {
				direction = -1
			}
			switch m.settingsCursor {
			case 0:
				if m.settings.UsageDisplay == "used" {
					m.settings.UsageDisplay = "remaining"
				} else {
					m.settings.UsageDisplay = "used"
				}
			case 1:
				if m.settings.BarFill == "left" {
					m.settings.BarFill = "right"
				} else {
					m.settings.BarFill = "left"
				}
			case 2:
				m.settings.BarOrder = nextBarOrder(m.settings.BarOrder, direction)
			case 3:
				m.settings.ShowPercent = new(!m.settings.PercentVisible())
			case 4:
				m.settings.ShowReset = new(!m.settings.ResetVisible())
			case 5:
				m.settings.ShowBar = new(!m.settings.BarVisible())
			case 6:
				m.settings.ColorTheme = nextColorTheme(m.settings.ColorTheme, direction)
			case 7:
				m.settings.AutoRefreshSeconds = nextRefreshInterval(m.settings.AutoRefreshSeconds, direction)
				m.timerVersion++
			case 8:
				m.settings.CompactMode = !m.settings.CompactMode
			case 9:
				m.settings.LabTiles = !m.settings.LabTiles
			default:
				m.settings.LabCards = !m.settings.LabCards
			}
			if !slices.Contains(m.settings.AvailableLayouts(), m.settings.UsageLayout) {
				m.settings.UsageLayout = storage.LayoutList
			}
			if m.settingsCursor == 7 {
				return m, tea.Batch(saveSettingsCmd(m.accountsPath, m.settings), m.scheduleAutoRefresh())
			}
			return m, saveSettingsCmd(m.accountsPath, m.settings)
		}
	}
	return m, nil
}

func (m Model) startAccountAdd() (tea.Model, tea.Cmd) {
	if m.remote != nil {
		m.notice = "Add accounts on the server with check-usage server accounts; refresh to sync."
		return m, nil
	}
	m.authVersion++
	m.authActive, m.authSelectingProvider, m.authLoading, m.authSaving = true, true, false, false
	m.authProviderID, m.authAPIKeyInput, m.authCode, m.authErr, m.authReauthID = usage.ProviderDefinitions()[0].ID, "", nil, nil, ""
	// The spinner and input cursor animate for as long as the dialog is open.
	return m, spinnerTick()
}

func (m Model) startAccountReauthentication(account storage.Account) (tea.Model, tea.Cmd) {
	model, command := m.beginReauthentication(account)
	return model, tea.Batch(command, spinnerTick())
}

func (m Model) beginReauthentication(account storage.Account) (tea.Model, tea.Cmd) {
	if m.remote != nil {
		m.notice = "Sign in again using the provider CLI or check-usage server accounts reauth on the server."
		return m, nil
	}
	provider, err := usage.ProviderFor(account.Provider)
	if err != nil {
		m.notice = err.Error()
		return m, nil
	}
	if provider.ID == providers.Cursor {
		m.authVersion++
		m.authActive, m.authSelectingProvider, m.authSaving = true, false, false
		m.authProviderID, m.authReauthID, m.authErr = provider.ID, account.ID, nil
		return m.startCursorAuthentication()
	}
	if provider.Credentials == providers.APIKey {
		m.authVersion++
		m.authActive, m.authSelectingProvider, m.authLoading, m.authSaving = true, false, false, false
		m.authProviderID, m.authAPIKeyInput, m.authCode, m.authErr, m.authReauthID = provider.ID, "", nil, nil, account.ID
		return m, nil
	}
	if provider.Credentials == providers.OAuthCode {
		m.authVersion++
		m.authActive, m.authSelectingProvider, m.authLoading, m.authSaving = true, false, false, false
		m.authProviderID, m.authCode, m.authErr, m.authReauthID = provider.ID, nil, nil, account.ID
		return m.startCodeAuthorization()
	}
	m.authVersion++
	m.authActive, m.authLoading, m.authSaving = true, true, false
	m.authSelectingProvider, m.authProviderID, m.authAPIKeyInput = false, provider.ID, ""
	m.authCode, m.authErr, m.authReauthID = nil, nil, account.ID
	return m, m.requestDeviceAuthorization()
}

func (m Model) updateProviderSelection(key string) (tea.Model, tea.Cmd) {
	if key == "esc" {
		m.clearAuthentication()
		return m, nil
	}
	current := -1
	for index, provider := range usage.ProviderDefinitions() {
		if provider.ID == m.authProviderID {
			current = index
			break
		}
	}
	if key == "left" || key == "up" || key == "h" || key == "k" {
		if current < 0 {
			current = len(usage.ProviderDefinitions())
		}
		current = (current - 1 + len(usage.ProviderDefinitions())) % len(usage.ProviderDefinitions())
		m.authProviderID = usage.ProviderDefinitions()[current].ID
		return m, nil
	}
	if key == "right" || key == "down" || key == "l" || key == "j" {
		current = (current + 1) % len(usage.ProviderDefinitions())
		m.authProviderID = usage.ProviderDefinitions()[current].ID
		return m, nil
	}
	if key != "enter" {
		return m, nil
	}
	if m.authProviderID == "" {
		m.authErr = fmt.Errorf("choose a provider first")
		return m, nil
	}
	provider, _ := usage.ProviderFor(m.authProviderID)
	m.authSelectingProvider = false
	if provider.ID == providers.Cursor {
		return m.startCursorAuthentication()
	}
	if provider.Credentials == providers.APIKey {
		return m, nil
	}
	if provider.Credentials == providers.OAuthCode {
		return m.startCodeAuthorization()
	}
	m.authLoading = true
	return m, m.requestDeviceAuthorization()
}

func (m Model) updateAPIKeyAuthentication(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.authSaving || m.authLoading {
		if key.String() == "esc" {
			m.authVersion++
			m.clearAuthentication()
		}
		return m, nil
	}
	switch key.String() {
	case "esc":
		m.clearAuthentication()
	case "enter":
		if strings.TrimSpace(m.authAPIKeyInput) == "" {
			m.authErr = fmt.Errorf("credentials cannot be empty")
			return m, nil
		}

		m.authSaving = true
		return m, m.saveAPIKeyAccount()
	case "backspace":
		runes := []rune(m.authAPIKeyInput)
		if len(runes) > 0 {
			m.authAPIKeyInput = string(runes[:len(runes)-1])
		}
	default:
		if key.Type == tea.KeyRunes {
			m.authAPIKeyInput += string(key.Runes)
		}
	}
	return m, nil
}

func (m *Model) clearAuthentication() {
	if m.authCancel != nil {
		m.authCancel()
		m.authCancel = nil
	}
	m.authCursorSession = nil
	m.authActive, m.authSelectingProvider, m.authLoading, m.authSaving = false, false, false, false
	m.authCode, m.authErr, m.authReauthID, m.authProviderID, m.authAPIKeyInput = nil, nil, "", "", ""
	m.authClaudeSession, m.authCodeInput, m.authLinkNotice, m.authLink = nil, "", "", ""
}

func (m Model) authProviderUsesAPIKey() bool {
	provider, err := usage.ProviderFor(m.authProviderID)
	return err == nil && (provider.Credentials == providers.APIKey) && provider.ID != providers.Cursor
}

func (m Model) authProviderUsesCode() bool {
	provider, err := usage.ProviderFor(m.authProviderID)
	return err == nil && provider.Credentials == providers.OAuthCode
}

func (m Model) startCodeAuthorization() (tea.Model, tea.Cmd) {
	session, err := claudeapi.NewAuthSession()
	if err != nil {
		m.authErr = err
		return m, nil
	}
	m.authClaudeSession, m.authCodeInput = &session, ""
	return m, tea.Batch(spinnerTick(), m.showAuthLink(session.URL))
}

// showAuthLink records the sign-in link every browser flow displays and opens it.
func (m *Model) showAuthLink(link string) tea.Cmd {
	m.authLink, m.authLinkNotice = link, ""
	return func() tea.Msg {
		_ = terminal.OpenBrowser(link)
		return nil
	}
}

func (m Model) updateCodeAuthentication(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	if key.String() == "esc" {
		m.authVersion++
		m.clearAuthentication()
		return m, nil
	}
	if m.authLoading || m.authSaving || m.authClaudeSession == nil {
		return m, nil
	}
	switch key.String() {
	case "enter":
		if strings.TrimSpace(m.authCodeInput) == "" {
			m.authErr = fmt.Errorf("authorization code cannot be empty")
			return m, nil
		}
		m.authLoading, m.authErr = true, nil
		return m, m.completeCodeAuthorization()
	case "backspace":
		runes := []rune(m.authCodeInput)
		if len(runes) > 0 {
			m.authCodeInput = string(runes[:len(runes)-1])
		}
	default:
		if key.Type == tea.KeyRunes {
			m.authCodeInput += strings.TrimSpace(string(key.Runes))
		}
	}
	return m, nil
}

// authLinkAt reports whether the screen cell x, y is part of the printed sign-in link.
func (m Model) authLinkAt(x, y int) bool {
	lines := strings.Split(m.View(), "\n")
	if m.authLink == "" || y < 0 || y >= len(lines) || !strings.Contains(lines[y], "\x1b]8;;"+m.authLink) {
		return false
	}
	plain := ansi.Strip(lines[y])
	start := len(plain) - len(strings.TrimLeft(plain, " "))
	end := start + len(strings.TrimSpace(plain))
	return x >= start && x < end
}

func (m Model) copyAuthLink() tea.Cmd {
	link, version := m.authLink, m.authVersion
	return func() tea.Msg {
		native, err := terminal.CopyToClipboard(link)
		return linkCopiedMsg{native: native, err: err, version: version}
	}
}

func (m Model) completeCodeAuthorization() tea.Cmd {
	client, session, code, version := m.client, *m.authClaudeSession, m.authCodeInput, m.authVersion
	name := ""
	if m.authReauthID != "" {
		if index, err := storage.FindAccount(m.accounts, m.authReauthID); err == nil {
			name = m.accounts[index].Name
		}
	}
	return func() tea.Msg {
		account, err := login.CompleteClaude(client, session, name, code)
		return authCompletedMsg{account: account, err: err, version: version}
	}
}

func (m Model) requestDeviceAuthorization() tea.Cmd {
	client := m.client
	version := m.authVersion
	return func() tea.Msg {
		code, err := login.RequestDeviceUserCode(client)
		return authCodeLoadedMsg{code: code, err: err, version: version}
	}
}

func (m Model) pollDeviceAuthorization(code *codexapi.DeviceUserCodeResponse) tea.Cmd {
	client := m.client
	version := m.authVersion
	name := ""
	if m.authReauthID != "" {
		if index, err := storage.FindAccount(m.accounts, m.authReauthID); err == nil {
			name = m.accounts[index].Name
		}
	}
	return func() tea.Msg {
		poll, err := login.PollDeviceToken(client, code)
		if err != nil {
			return authCompletedMsg{err: err, version: version}
		}
		tokens, err := login.ExchangeAuthorizationCode(client, poll.AuthorizationCode, codexapi.DeviceRedirectURI, poll.CodeVerifier)
		if err != nil {
			return authCompletedMsg{err: fmt.Errorf("device auth token exchange failed: %w", err), version: version}
		}
		email, planType, accountID := login.ParseIDTokenClaims(tokens.IDToken)
		account := login.BuildCodexAccount(name, email, planType, accountID, tokens)
		account.Provider = m.authProviderID
		return authCompletedMsg{account: account, version: version}
	}
}

func (m Model) saveAuthenticatedAccount(account storage.Account) tea.Cmd {
	accountsPath, reauthID := m.accountsPath, m.authReauthID
	version := m.authVersion
	return func() tea.Msg {
		store, err := storage.LoadAccountsOrEmpty(accountsPath)
		if err != nil {
			return authSavedMsg{err: err, version: version}
		}
		if reauthID != "" {
			index, err := storage.FindAccount(store.Accounts, reauthID)
			if err != nil {
				return authSavedMsg{err: err, version: version}
			}
			existing := store.Accounts[index]
			if existing.Email != nil && account.Email != nil && !strings.EqualFold(strings.TrimSpace(*existing.Email), strings.TrimSpace(*account.Email)) {
				return authSavedMsg{err: fmt.Errorf("signed-in email does not match the selected account"), version: version}
			}
			if existing.Email != nil && account.Email == nil {
				return authSavedMsg{err: fmt.Errorf("signed-in account did not provide the expected email"), version: version}
			}
			if existing.AuthData.AccountID != nil && (account.AuthData.AccountID == nil || strings.TrimSpace(*existing.AuthData.AccountID) != strings.TrimSpace(*account.AuthData.AccountID)) {
				return authSavedMsg{err: fmt.Errorf("signed-in account does not match the selected account ID"), version: version}
			}
			account.ID, account.Name = existing.ID, existing.Name
			account.Provider = existing.Provider
			store.Accounts[index] = account
			if err := storage.SaveAccounts(accountsPath, store); err != nil {
				return authSavedMsg{err: err, version: version}
			}
			return authSavedMsg{err: storage.RemoveAccountCache(account.ID), version: version}
		}

		if index := storage.FindMatchingAccount(store.Accounts, account); index >= 0 {
			account.ID = store.Accounts[index].ID
			if strings.TrimSpace(store.Accounts[index].Name) != "" {
				account.Name = store.Accounts[index].Name
			}
			store.Accounts[index] = account
		} else {
			store.Accounts = append(store.Accounts, account)
		}
		if err := storage.SaveAccounts(accountsPath, store); err != nil {
			return authSavedMsg{err: err, version: version}
		}
		return authSavedMsg{err: storage.RemoveAccountCache(account.ID), version: version}
	}
}

func (m Model) saveAPIKeyAccount() tea.Cmd {
	accountsPath, providerID, key, reauthID := m.accountsPath, m.authProviderID, m.authAPIKeyInput, m.authReauthID
	version := m.authVersion
	return func() tea.Msg {
		store, err := storage.LoadAccountsOrEmpty(accountsPath)
		if err != nil {
			return authSavedMsg{err: err, version: version}
		}
		if reauthID != "" {
			index, err := storage.FindAccount(store.Accounts, reauthID)
			if err != nil {
				return authSavedMsg{err: err, version: version}
			}
			store.Accounts[index].AuthData = storage.AuthData{Type: string(providers.APIKey), APIKey: new(strings.TrimSpace(key))}
			if err := storage.SaveAccounts(accountsPath, store); err != nil {
				return authSavedMsg{err: err, version: version}
			}
			return authSavedMsg{err: storage.RemoveAccountCache(store.Accounts[index].ID), version: version}
		}
		provider, err := usage.ProviderFor(providerID)
		if err != nil {
			return authSavedMsg{err: err, version: version}
		}
		name := provider.Name
		for suffix := 2; accountNameExists(store.Accounts, name); suffix++ {
			name = fmt.Sprintf("%s %d", provider.Name, suffix)
		}
		store.Accounts = append(store.Accounts, storage.Account{ID: storage.NewAccountID(), Name: name, Provider: provider.ID, PlanType: storage.OptionalString(provider.Plan), AuthData: storage.AuthData{Type: string(providers.APIKey), APIKey: new(strings.TrimSpace(key))}})
		return authSavedMsg{err: storage.SaveAccounts(accountsPath, store), version: version}
	}
}

func accountNameExists(accounts []storage.Account, name string) bool {
	for _, account := range accounts {
		if strings.EqualFold(strings.TrimSpace(account.Name), strings.TrimSpace(name)) {
			return true
		}
	}
	return false
}

func (m Model) updateMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if m.showHelp {
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
			m.showHelp = false
		}
		return m, nil
	}
	if msg.Button == tea.MouseButtonWheelUp {
		return m.updateActiveTab("up")
	}
	if msg.Button == tea.MouseButtonWheelDown {
		return m.updateActiveTab("down")
	}
	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return m, nil
	}

	x := msg.X - tuiContentOrigin(m.width)
	if msg.Y == 2 {
		for i, right := range []int{8, 17, 28} {
			if x < right {
				m.tab = tuiTab(i)
				m.tabRowFocused = false
				m.clampCursor()
				if m.tab == resetsTab && len(m.accounts) > 0 {
					m.resetRowsFocused = false
					if len(m.resetAccounts()) > 0 {
						m.showFocusedResetCache()
						m.resetLoading = true
						return m, tea.Batch(m.loadSelectedResets(), spinnerTick())
					}
				}
				return m, nil
			}
		}
	}

	switch m.tab {
	case usageTab:
		if len(m.rows) == 0 && msg.Y >= 5 {
			return m.startAccountAdd()
		}
		if _, ok := m.usageGrid(); ok {
			return m, nil
		}
		if index, ok := m.usageMouseRowIndex(msg.Y); ok {
			m.cursor = index
			if m.registerMouseClick("account:" + m.rows[index].ID) {
				if account, ok := m.selectedRowAccount(); ok {
					return m.startAccountReauthentication(account)
				}
			}
		}
	case resetsTab:
		sidebarWidth := max(10, min(24, tuiContentWidth(m.width)/3))
		if x < sidebarWidth {
			if index, ok := m.mouseResetAccountIndex(msg.Y); ok {
				m.cursor = index
				m.resetRowsFocused = false
				m.showFocusedResetCache()
				m.resetLoading = true
				return m, tea.Batch(m.loadSelectedResets(), spinnerTick())
			}
		} else if index, ok := m.mouseResetCreditIndex(msg.Y); ok {
			doubleClick := m.registerMouseClick("reset:" + resetCreditKey(m.resetPayload.Credits[index]))
			m.creditCursor, m.resetRowsFocused = index, true
			if doubleClick {
				m.armResetConsumption()
			} else {
				m.consumeArmed, m.notice = "", ""
			}
		}
	case settingsTab:
		if msg.Y >= 5 {
			if index, ok := m.settingsRowAt(msg.Y - 5); ok {
				items := m.settingsItems()
				m.settingsCursor = index
				contentWidth := tuiContentWidth(m.width)
				layout := settingsValueLayoutFor(items[index].label, items[index].value, contentWidth)
				valueWidth := lipgloss.Width(tuiAccentStyle.Render(layout.value))
				valueMid := contentWidth - valueWidth/2
				direction := "left"
				if x >= valueMid {
					direction = "right"
				}
				return m.updateActiveTab(direction)
			}
		}
	}
	return m, nil
}

func (m *Model) registerMouseClick(target string) bool {
	now := time.Now()
	doubleClick := m.lastMouseTarget == target && now.Sub(m.lastMouseAt) <= 500*time.Millisecond
	m.lastMouseTarget, m.lastMouseAt = target, now
	return doubleClick
}

func (m Model) updateAuthMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if m.authSelectingProvider && msg.Button == tea.MouseButtonWheelUp {
		return m.updateProviderSelection("up")
	}
	if m.authSelectingProvider && msg.Button == tea.MouseButtonWheelDown {
		return m.updateProviderSelection("down")
	}
	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return m, nil
	}
	if m.authLinkAt(msg.X, msg.Y) {
		return m, m.copyAuthLink()
	}
	if m.authSelectingProvider {
		index := msg.Y - 9
		definitions := usage.ProviderDefinitions()
		if index >= 0 && index < len(definitions) {
			m.authProviderID = definitions[index].ID
			return m.updateProviderSelection("enter")
		}
	}
	return m, nil
}

func (m Model) usageMouseRowIndex(y int) (int, bool) {
	width := tuiContentWidth(m.width)
	height := m.usageListHeight(width, max(1, m.height-2))
	wide := width >= tuiWideAt
	currentY := 5
	if wide {
		m = m.fitUsageRows(width, height)
		currentY = 7
		if !m.usageListSpaced(width, height) {
			currentY = 5
		}
	}
	if m.err != nil {
		currentY += lipgloss.Height(m.renderRefreshWarning(width, m.err))
	}
	start, end := m.usageVisibleRange(width, height)
	for index := start; index < end; index++ {
		height := m.usageRowHeight(m.rows[index], wide)
		if y >= currentY && y < currentY+height {
			return index, true
		}
		currentY += height
	}
	return 0, false
}

func (m Model) mouseResetAccountIndex(y int) (int, bool) {
	width := tuiContentWidth(m.width)
	_, shown := m.renderResetSidebar(24, m.resetPaneHeight(width, max(1, m.height-2)))
	return m.resetLineAt(y, shown)
}

// resetLineAt looks up a screen line in one of the columns of the Resets tab.
func (m Model) resetLineAt(y int, shown []int) (int, bool) {
	line := y - 5
	if m.err != nil {
		line -= lipgloss.Height(m.renderRefreshWarning(tuiContentWidth(m.width), m.err))
	}
	if line < 0 || line >= len(shown) || shown[line] < 0 {
		return 0, false
	}
	return shown[line], true
}

func (m Model) mouseResetCreditIndex(y int) (int, bool) {
	if m.resetPayload == nil {
		return 0, false
	}
	width := tuiContentWidth(m.width)
	_, shown := m.renderResetMain(width, m.resetPaneHeight(width, max(1, m.height-2)))
	return m.resetLineAt(y, shown)
}

func tuiContentWidth(width int) int {
	if width <= 0 {
		width = 92
	}
	contentWidth := min(tuiMaxWidth, max(20, width-4))
	if width < 24 {
		return max(4, width)
	}
	return contentWidth
}

func dialogWidth(width int) int {
	return max(2, width-4)
}

func tuiContentOrigin(width int) int {
	contentWidth := tuiContentWidth(width)
	if width > contentWidth {
		return (width - contentWidth) / 2
	}
	return 0
}

func (m Model) mouseRowIndex(y, total int, wide bool, wideStart, compactStart int) (int, bool) {
	if total == 0 {
		return 0, false
	}
	startY, stride := compactStart, 3
	if wide {
		startY, stride = wideStart, 1
	}
	if !m.settings.CompactMode {
		stride++
	}
	if y < startY || (y-startY)%stride != 0 {
		return 0, false
	}
	maxRows := max(tuiMinListLen, (m.height-15)/stride)
	start, end := visibleRange(total, m.cursor, maxRows)
	index := start + (y-startY)/stride
	return index, index < end
}

func (m Model) updateNameEditor(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}
	runes := []rune(m.nameInput)
	clampCursor := func(pos int) int { return max(0, min(len(runes), pos)) }
	switch key.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc":
		m.editingName, m.nameInput, m.nameCursor = false, "", 0
	case "enter":
		name := strings.TrimSpace(m.nameInput)
		account, selected := m.selectedRowAccount()
		if !selected || name == "" {
			m.notice = "Account name cannot be empty"
			return m, nil
		}
		m.editingName, m.nameInput, m.nameCursor = false, "", 0
		return m, m.renameAccount(account.ID, name)
	case "left":
		m.nameCursor = max(0, m.nameCursor-1)
	case "right":
		m.nameCursor = clampCursor(m.nameCursor + 1)
	case "home":
		m.nameCursor = 0
	case "end":
		m.nameCursor = len(runes)
	case "backspace":
		if m.nameCursor > 0 {
			m.nameInput = string(runes[:m.nameCursor-1]) + string(runes[m.nameCursor:])
			m.nameCursor--
		}
	case "delete":
		if m.nameCursor < len(runes) {
			m.nameInput = string(runes[:m.nameCursor]) + string(runes[m.nameCursor+1:])
		}
	default:
		insert := key.Runes
		if key.Type == tea.KeySpace {
			insert = []rune(" ")
		}
		if len(insert) > 0 {
			runes = []rune(m.nameInput)
			m.nameInput = string(runes[:m.nameCursor]) + string(insert) + string(runes[m.nameCursor:])
			m.nameCursor += len(insert)
		}
	}
	return m, nil
}

func (m *Model) armResetConsumption() {
	if m.resetPayload == nil || m.creditCursor < 0 || m.creditCursor >= len(m.resetPayload.Credits) {
		return
	}
	credit := m.resetPayload.Credits[m.creditCursor]
	if !usage.ResetCreditAvailable(credit) {
		m.notice = "Only available banked resets can be consumed"
		return
	}
	key := resetCreditKey(credit)
	if m.consumeArmed != key {
		m.consumeArmed = key
		m.notice = "Press Enter again to confirm claim"
		return
	}
	// Intentionally no API call until reset consumption is implemented.
	m.consumeArmed = ""
	m.notice = "Confirmed — reset claiming is not connected yet"
}

func (m Model) selectedAccount() (storage.Account, bool) {
	accounts := m.accounts
	if m.tab == resetsTab {
		accounts = m.resetAccounts()
	}
	if m.cursor < 0 || m.cursor >= len(accounts) {
		return storage.Account{}, false
	}
	return accounts[m.cursor], true
}

func (m Model) selectedRowAccount() (storage.Account, bool) {
	if m.cursor < 0 || m.cursor >= len(m.rows) {
		return storage.Account{}, false
	}
	id := m.rows[m.cursor].ID
	for _, account := range m.accounts {
		if account.ID == id {
			return account, true
		}
	}
	return storage.Account{}, false
}

func (m Model) resetAccounts() []storage.Account {
	accounts := make([]storage.Account, 0, len(m.accounts))
	for _, account := range m.accounts {
		provider, err := usage.ProviderFor(account.Provider)
		if err == nil && provider.ResetCredits {
			accounts = append(accounts, account)
		}
	}
	return accounts
}

func (m *Model) clampCursor() {
	count := len(m.rows)
	if m.tab == resetsTab {
		count = len(m.resetAccounts())
	}
	if m.cursor >= count {
		m.cursor = max(0, count-1)
	}
}

func moveCursor(cursor, count int, key string) int {
	switch key {
	case "up", "k":
		return max(0, cursor-1)
	case "down", "j":
		return min(max(0, count-1), cursor+1)
	case "home", "g":
		return 0
	case "end", "G":
		return max(0, count-1)
	default:
		return cursor
	}
}

func nextRefreshInterval(current, direction int) int {
	options := []int{0, 30, 60, 300, 900}
	index := 0
	for i, option := range options {
		if option == current {
			index = i
			break
		}
	}
	return options[(index+direction+len(options))%len(options)]
}

func nextColorTheme(current string, direction int) string {
	options := []string{"default", "colorblind", "monochrome"}
	index := 0
	for i, option := range options {
		if option == current {
			index = i
			break
		}
	}
	return options[(index+direction+len(options))%len(options)]
}

func saveSettingsCmd(path string, settings storage.Settings) tea.Cmd {
	return func() tea.Msg {
		err := storage.SaveSettings(path, settings)
		return storeSavedMsg{err: err}
	}
}

func renameAccountCmd(path, accountID, newName string) tea.Cmd {
	return func() tea.Msg {
		store, err := storage.LoadAccountsOrEmpty(path)
		if err == nil {
			idx, findErr := storage.FindAccount(store.Accounts, accountID)
			err = findErr
			if err == nil {
				for i := range store.Accounts {
					if i != idx && strings.EqualFold(strings.TrimSpace(store.Accounts[i].Name), newName) {
						err = fmt.Errorf("account name %q already exists", newName)
						break
					}
				}
			}
			if err == nil {
				store.Accounts[idx].Name = newName
				err = storage.SaveAccounts(path, store)
			}
		}
		return storeSavedMsg{action: "Account renamed", reload: true, err: err}
	}
}

func removeAccountCmd(path, accountID, accountName string) tea.Cmd {
	return func() tea.Msg {
		store, err := storage.LoadAccountsOrEmpty(path)
		if err == nil {
			idx, findErr := storage.FindAccount(store.Accounts, accountID)
			err = findErr
			if err == nil {
				store.Accounts = append(store.Accounts[:idx], store.Accounts[idx+1:]...)
				err = storage.SaveAccounts(path, store)
				if err == nil {
					err = storage.RemoveAccountCache(accountID)
				}
			}
		}
		return storeSavedMsg{action: "Removed " + accountName, reload: true, err: err}
	}
}

func resetCreditKey(credit codexapi.ResetCreditDetail) string {
	return credit.GrantedAt + "\x00" + credit.ExpiresAt + "\x00" + credit.Title
}

func (m Model) View() string {
	width, height := m.width, m.height
	if width <= 0 {
		width = 92
	}
	if height <= 0 {
		height = 24
	}
	if width < tuiMinWidth || height < tuiMinHeight {
		return m.renderSizeHint(width, height)
	}
	innerHeight := max(1, height-2)
	contentWidth := tuiContentWidth(width)

	sections := []string{m.renderHeader(contentWidth)}
	switch {
	case m.authActive:
		sections = append(sections, m.renderAuthentication(contentWidth, innerHeight))
	case m.showHelp:
		sections = append(sections, m.renderHelp(contentWidth))
	case m.loading && !m.initialized:
		sections = append(sections, m.renderLoading(contentWidth, innerHeight))
	case m.err != nil && !m.initialized:
		sections = append(sections, m.renderError(contentWidth, m.err))
	default:
		if m.err != nil {
			sections = append(sections, m.renderRefreshWarning(contentWidth, m.err))
		}
		body := ""
		switch m.tab {
		case usageTab:
			body = m.renderUsageTab(contentWidth, innerHeight)
		case resetsTab:
			body = m.renderResetsTab(contentWidth, innerHeight)
		case settingsTab:
			body = m.renderSettingsTab(contentWidth, innerHeight)
		}
		sections = append(sections, clipLines(body, m.bodyHeight(contentWidth, innerHeight)))
	}
	sections = append(sections, m.renderFooter(contentWidth))
	view := lipgloss.JoinVertical(lipgloss.Left, sections...)
	if width > contentWidth {
		view = lipgloss.PlaceHorizontal(width, lipgloss.Center, view)
	}
	return "\n" + view + "\n"
}

// bodyHeight is how many lines a tab may use. Any more would push the header
// off the screen.
func (m Model) bodyHeight(width, height int) int {
	room := height - lipgloss.Height(m.renderHeader(width)) - tuiFooterHeight
	if m.err != nil {
		room -= lipgloss.Height(m.renderRefreshWarning(width, m.err))
	}
	return max(1, room)
}

func clipLines(text string, count int) string {
	lines := strings.Split(text, "\n")
	return strings.Join(lines[:min(len(lines), count)], "\n")
}

func (m Model) renderSizeHint(width, height int) string {
	box := tuiBorderStyle.Width(dialogWidth(width)).Render(
		tuiTitleStyle.Render("CHECK USAGE") + "\n\n" +
			tuiMutedStyle.Render(fmt.Sprintf("Terminal too small.\nResize to at least %d×%d.", tuiMinWidth, tuiMinHeight)))
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, box)
}

func (m Model) renderHeader(width int) string {
	brand := ansi.Truncate(tuiTitleStyle.Render("AI")+" "+tuiAccentStyle.Render("USAGE"), max(4, width), "…")
	status := ""
	if m.loading {
		status = tuiAccentStyle.Render(spinnerFrame(m.spinnerStep) + " refreshing")
	} else if !m.lastUpdated.IsZero() {
		status = tuiMutedStyle.Render("updated " + m.lastUpdated.Format("15:04:05"))
	}
	if lipgloss.Width(brand)+lipgloss.Width(status)+2 > width {
		status = ""
	}
	header := brand + strings.Repeat(" ", max(1, width-lipgloss.Width(brand)-lipgloss.Width(status))) + status

	tabNames := []string{"Usage", "Resets", "Settings"}
	tabs := make([]string, 0, len(tabNames))
	for i, name := range tabNames {
		style := lipgloss.NewStyle().Foreground(mutedColor).Padding(0, 1)
		if tuiTab(i) == m.tab {
			style = style.Foreground(accentColor).Bold(true).Underline(true)
			if m.tabRowFocused {
				style = style.Reverse(true)
			}
		}
		tabs = append(tabs, style.Render(name))
	}
	tabLine := ansi.Truncate(strings.Join(tabs, " "), width, "…")
	rule := lipgloss.NewStyle().Foreground(borderColor).Render(strings.Repeat("─", width))
	return header + "\n" + tabLine + "\n" + rule
}

func (m Model) renderLoading(width, height int) string {
	message := tuiAccentStyle.Render(spinnerFrame(m.spinnerStep)) + "  " + ansi.Truncate("Fetching usage across your accounts…", max(2, width-4), "…")
	space := max(2, min(8, height-8))
	return strings.Repeat("\n", space/2) + lipgloss.PlaceHorizontal(width, lipgloss.Center, message) + strings.Repeat("\n", space-space/2)
}

func (m Model) renderAuthentication(width, height int) string {
	title := "Add account"
	if m.authReauthID != "" {
		title = "Reauthenticate account"
	}
	if m.authSelectingProvider {
		textStyle := lipgloss.NewStyle().Foreground(textColor)
		lines := []string{textStyle.Render("Choose a provider:")}
		for _, provider := range usage.ProviderDefinitions() {
			marker, nameStyle, credentialStyle := "  ", textStyle.Bold(true), tuiMutedStyle
			if provider.ID == m.authProviderID {
				marker, nameStyle = selectedRowVisual(false)
				credentialStyle = textStyle
			}
			credential := "API key"
			if provider.ID == providers.Cursor {
				credential = "Browser login"
			}
			switch provider.Credentials {
			case providers.Native:
				credential = "Server CLI"
			case providers.Device:
				credential = "Device login"
			case providers.OAuthCode:
				credential = "Browser login"
			}
			lines = append(lines, marker+nameStyle.Render(provider.Name)+tuiMutedStyle.Render(" · ")+credentialStyle.Render(credential))
		}
		if m.authErr != nil {
			lines = append(lines, "", tuiErrorStyle.Render(m.authErr.Error()))
		}
		return "\n" + tuiBorderStyle.Width(dialogWidth(width)).Render(tuiTitleStyle.Render(title)+"\n\n"+strings.Join(lines, "\n"))
	}
	if m.authProviderUsesAPIKey() {
		provider, _ := usage.ProviderFor(m.authProviderID)
		key := strings.Repeat("•", len([]rune(m.authAPIKeyInput)))
		input := tuiAccentStyle.Render("> ")
		if key == "" {
			placeholder := "API key"
			if provider.ID == providers.Antigravity {
				placeholder = "Credentials JSON"
			}
			if apiKeyCursorVisible(m.spinnerStep) {
				cursorStyle := lipgloss.NewStyle().Foreground(textColor).Background(accentColor)
				input += cursorStyle.Render(placeholder[:1]) + tuiMutedStyle.Render(placeholder[1:])
			} else {
				input += tuiMutedStyle.Render(placeholder)
			}
		} else {
			input += tuiAccentStyle.Render(key)
			if apiKeyCursorVisible(m.spinnerStep) {
				input += lipgloss.NewStyle().Background(accentColor).Render(" ")
			} else {
				input += " "
			}
		}
		body := tuiMutedStyle.Render("Enter API key for "+provider.Name+":") + "\n" + input
		if provider.ID == providers.Antigravity {
			body = tuiMutedStyle.Render("Paste Antigravity OAuth credentials JSON:") + "\n" + input + "\n\n" + tuiMutedStyle.Render("Internal Google API; account restrictions remain possible.")
		}
		if m.authSaving || m.authLoading {
			body = tuiAccentStyle.Render(spinnerFrame(m.spinnerStep)+"  Saving account…") + "\n\n" + body
		}
		if m.authErr != nil {
			body = tuiErrorStyle.Render(m.authErr.Error()) + "\n\n" + body
		}
		return "\n" + tuiBorderStyle.Width(dialogWidth(width)).Render(tuiTitleStyle.Render(title)+"\n\n"+body)
	}
	provider, _ := usage.ProviderFor(m.authProviderID)
	var middle []string
	waiting := "Waiting for approval…"
	switch {
	case m.authProviderUsesCode():
		middle = []string{tuiMutedStyle.Render("Paste the code shown after signing in:"), m.renderCodeInput(width)}
		waiting = "Signing in…"
	case m.authCode != nil:
		middle = []string{
			tuiMutedStyle.Render("Enter this code when asked:"),
			lipgloss.NewStyle().Bold(true).Foreground(accentColor).Render(m.authCode.UserCode),
		}
	case m.authCursorSession == nil && m.authErr == nil:
		waiting = "Requesting authorization code…"
	}
	return m.renderBrowserAuthentication(title, width, provider.Name, middle, waiting)
}

// renderBrowserAuthentication is the shared layout of every browser sign-in:
// instructions, the flow-specific middle, a status line, and the sign-in link
// printed below the box.
func (m Model) renderBrowserAuthentication(title string, width int, providerName string, middle []string, waiting string) string {
	var lines []string
	if m.authLink != "" {
		lines = append(lines,
			tuiMutedStyle.Render("Sign in to "+providerName+" in the browser window that opened."),
			tuiMutedStyle.Render("If it did not open, press Ctrl+Y or click the link below to copy it."),
		)
	}
	if len(middle) > 0 {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, middle...)
	}
	textWidth := max(16, dialogWidth(width)-4)
	var status string
	switch {
	case m.authErr != nil:
		status = tuiErrorStyle.Render(ansi.Truncate("Authentication failed: "+m.authErr.Error(), textWidth, "…"))
	case m.authSaving:
		status = tuiAccentStyle.Render(spinnerFrame(m.spinnerStep) + "  Saving account…")
	case m.authLoading || m.authLink == "":
		status = tuiAccentStyle.Render(spinnerFrame(m.spinnerStep) + "  " + waiting)
	}
	if status != "" {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, status)
	}
	if m.authLinkNotice != "" {
		lines = append(lines, tuiAccentStyle.Render(ansi.Truncate(m.authLinkNotice, textWidth, "…")))
	}
	box := "\n" + tuiBorderStyle.Width(dialogWidth(width)).Render(tuiTitleStyle.Render(title)+"\n\n"+strings.Join(lines, "\n"))
	if m.authLink == "" {
		return box
	}
	// The link sits outside the border so the box never splits it. Each
	// wrapped line is an OSC 8 hyperlink to the full address for Ctrl+click.
	chunks := strings.Split(wrapHard(m.authLink, max(16, width)), "\n")
	for index, chunk := range chunks {
		chunks[index] = terminal.Hyperlink(m.authLink, tuiAccentStyle.Render(chunk))
	}
	return box + "\n" + strings.Join(chunks, "\n")
}

func (m Model) renderCodeInput(width int) string {
	input := tuiAccentStyle.Render("> ")
	if m.authCodeInput == "" {
		placeholder := "Authorization code"
		if apiKeyCursorVisible(m.spinnerStep) {
			cursorStyle := lipgloss.NewStyle().Foreground(textColor).Background(accentColor)
			return input + cursorStyle.Render(placeholder[:1]) + tuiMutedStyle.Render(placeholder[1:])
		}
		return input + tuiMutedStyle.Render(placeholder)
	}
	input += tuiAccentStyle.Render(ansi.Truncate(m.authCodeInput, max(8, dialogWidth(width)-8), "…"))
	if apiKeyCursorVisible(m.spinnerStep) {
		input += lipgloss.NewStyle().Background(accentColor).Render(" ")
	}
	return input
}

func wrapHard(text string, width int) string {
	runes := []rune(text)
	lines := make([]string, 0, len(runes)/width+1)
	for len(runes) > width {
		lines = append(lines, string(runes[:width]))
		runes = runes[width:]
	}
	return strings.Join(append(lines, string(runes)), "\n")
}

func apiKeyCursorVisible(spinnerStep int) bool {
	return (spinnerStep/5)%2 == 0
}

func (m Model) renderError(width int, err error) string {
	title := tuiErrorStyle.Render("Couldn’t load usage")
	body := tuiMutedStyle.Render(ansi.Truncate(err.Error(), max(16, width-8), "…"))
	return "\n" + tuiBorderStyle.Width(dialogWidth(width)).Render(title+"\n"+body+"\n\nPress r to try again.")
}

func (m Model) renderRefreshWarning(width int, err error) string {
	message := "Refresh failed · " + ansi.Truncate(err.Error(), max(8, width-22), "…") + " · showing last update"
	return "\n" + tuiErrorStyle.Render(ansi.Truncate(message, width, "…"))
}

func (m Model) renderUsageTab(width, height int) string {
	if len(m.rows) == 0 {
		body := "Press a to choose a provider."
		if m.notice != "" {
			body += "\n\n" + m.notice
		}
		return m.renderEmpty(width, "No accounts yet", body)
	}
	accountList := m.renderAccountList(width, m.usageListHeight(width, height))
	below := ""
	if m.editingName {
		below = m.renderNameEditor(width)
	} else if m.notice != "" {
		below = noticeStyle(m.notice).Render(ansi.Truncate(m.notice, width, "…"))
	}
	if below == "" {
		return accountList
	}
	// On a short terminal the list gives way to what the user is doing.
	room := m.bodyHeight(width, height) - lipgloss.Height(below) - 1
	if room < 1 {
		return below
	}
	return clipLines(strings.TrimRight(accountList, "\n"), room) + "\n\n" + below
}

func (m Model) usageListHeight(width, height int) int {
	if m.editingName {
		return max(1, height-1-lipgloss.Height(m.renderNameEditor(width)))
	}
	if m.notice != "" {
		return max(1, height-2)
	}
	return height
}

func (m Model) renderNameEditor(width int) string {
	runes := []rune(m.nameInput)
	pos := max(0, min(len(runes), m.nameCursor))
	body := tuiAccentStyle.Render("> ") + string(runes[:pos]) + "█" + string(runes[pos:])
	gap := "\n\n"
	if m.height > 0 && m.bodyHeight(width, m.height-2) < 9 {
		gap = "\n"
	}
	if m.notice != "" {
		body += gap + noticeStyle(m.notice).Render(ansi.Truncate(m.notice, max(8, width-6), "…"))
	}
	return tuiBorderStyle.Width(dialogWidth(width)).Render(tuiTitleStyle.Render("Rename account") + gap + body + gap + tuiMutedStyle.Render("Enter save · Esc cancel"))
}

func (m Model) renderEmpty(width int, title, body string) string {
	return "\n" + tuiBorderStyle.Width(dialogWidth(width)).Render(tuiTitleStyle.Render(title)+"\n"+tuiMutedStyle.Render(body))
}

func (m Model) renderAccountList(width, height int) string {
	if grid, ok := m.gridView(width, height); ok {
		return strings.Join(grid.lines, "\n")
	}
	if width >= tuiWideAt {
		return m.renderWideList(width, height)
	}
	return m.renderCompactList(width, height)
}

func (m Model) renderWideList(width, height int) string {
	m = m.fitUsageRows(width, height)
	nameWidth := min(22, max(16, width/7))
	// The credit column fits a count plus its expiry countdown ("12 13d23h").
	providerWidth, planWidth, creditWidth := 11, 10, 10
	usageWidth := max(12, (width-nameWidth-providerWidth-planWidth-creditWidth-8)/3)
	headerStyle := lipgloss.NewStyle().Foreground(mutedColor).Bold(true)
	header := "  " + cell(headerStyle.Render("ACCOUNT"), nameWidth) + " " +
		cell(headerStyle.Render("PROVIDER"), providerWidth) + " " + cell(headerStyle.Render("PLAN"), planWidth) + " "
	for index := range usage.Slots {
		header += cell(headerStyle.Render(usage.ColumnLabels[index]), usageWidth) + " "
	}
	header += cell(headerStyle.Render("RESETS"), creditWidth)

	start, end := m.usageVisibleRange(width, height)
	hint := start > 0 || end < len(m.rows)
	lines := []string{"", header, ""}
	if !m.usageListSpaced(width, height) {
		lines = []string{header}
	}
	for i := start; i < end; i++ {
		grouped := usage.HasMetricGroups(m.rows[i])
		parts := usage.MetricRows(m.rows[i])
		if grouped {
			row := m.rows[i]
			marker, nameStyle := "  ", lipgloss.NewStyle().Foreground(textColor)
			if i == m.cursor {
				marker, nameStyle = selectedRowVisual(m.tabRowFocused)
			}
			name := row.Name
			if row.Stale || row.ResetsStale {
				name += " (Stale)"
			}
			lines = append(lines, marker+cell(nameStyle.Render(name), nameWidth)+" "+cell(tuiMutedStyle.Render(row.Provider), providerWidth)+" "+cell(tuiMutedStyle.Render(row.Plan), planWidth))
		}
		for groupIndex, row := range parts {
			marker, nameStyle := "  ", lipgloss.NewStyle().Foreground(textColor)
			if i == m.cursor && !grouped {
				marker, nameStyle = selectedRowVisual(m.tabRowFocused)
			}
			name := row.Name
			if grouped {
				name = usage.MetricGroupName(row)
				row = usage.MetricGroupValues(row)
				row.Provider, row.Plan = "", ""
			} else if groupIndex > 0 {
				marker, name, row.Provider, row.Plan = "  ", "", "", ""
			}
			if !grouped && (row.Stale || row.ResetsStale) {
				name = ansi.Truncate(name, max(1, nameWidth-8), "…") + " " + lipgloss.NewStyle().Foreground(amberColor).Render("(Stale)")
			}
			includeReset := m.settings.CompactMode
			slots := usage.Slots
			session := m.renderUsageSlot(row, slots[0], usageWidth, includeReset)
			weekly := m.renderUsageSlot(row, slots[1], usageWidth, includeReset)
			monthly := m.renderUsageSlot(row, slots[2], usageWidth, includeReset)
			resets := m.renderResetSlot(row, includeReset)
			nameText := nameStyle.Render(name)
			if grouped {
				nameText = m.renderMetricGroupName(name, groupIndex == len(parts)-1)
			}
			line := marker + cell(nameText, nameWidth) + " " +
				cell(tuiMutedStyle.Render(row.Provider), providerWidth) + " " + cell(tuiMutedStyle.Render(row.Plan), planWidth) + " " +
				cell(session, usageWidth) + " " + cell(weekly, usageWidth) + " " + cell(monthly, usageWidth) + " " + cell(resets, creditWidth)
			lines = append(lines, line)
			if !m.settings.CompactMode {
				now := time.Now()
				subtitle := "  " + cell("", nameWidth) + " " + cell("", providerWidth) + " " + cell("", planWidth) + " " +
					cell(usage.ResetSubtitleTextFit(row, slots[0], now, usageWidth), usageWidth) + " " +
					cell(usage.ResetSubtitleTextFit(row, slots[1], now, usageWidth), usageWidth) + " " +
					cell(usage.ResetSubtitleTextFit(row, slots[2], now, usageWidth), usageWidth) + " "
				// The last column may use the rest of the line; drop the date when it does not fit.
				lines = append(lines, tuiMutedStyle.Render(subtitle+usage.CreditExpirySubtitle(row, now, width-lipgloss.Width(subtitle))))
			}
		}
	}
	if hint {
		// An account with many limits can still be too tall; the hint stays.
		lines = lines[:min(len(lines), max(1, m.bodyHeight(width, height)-1))]
		lines = append(lines, tuiMutedStyle.Render(fmt.Sprintf("  showing %d–%d of %d", start+1, end, len(m.rows))))
	}
	return strings.Join(lines, "\n")
}

func (m Model) renderCompactList(width, height int) string {
	start, end := m.usageVisibleRange(width, height)
	lines := []string{""}
	for i := start; i < end; i++ {
		row := m.rows[i]
		marker, nameStyle := "  ", lipgloss.NewStyle().Foreground(textColor)
		if i == m.cursor {
			marker, nameStyle = selectedRowVisual(m.tabRowFocused)
		}
		metaText := strings.ToUpper(row.Provider) + " · " + strings.ToUpper(row.Plan)
		if row.Stale || row.ResetsStale {
			metaText += " · STALE"
		}
		metaText = ansi.Truncate(metaText, max(1, width-2-4), "…")
		meta := tuiMutedStyle.Render(metaText)
		visibleName := ansi.Truncate(row.Name, max(1, width-2-lipgloss.Width(meta)), "…")
		gap := max(0, width-2-lipgloss.Width(visibleName)-lipgloss.Width(meta))
		lines = append(lines, marker+nameStyle.Render(visibleName)+strings.Repeat(" ", gap)+meta)
		if usage.HasMetricGroups(row) {
			lines = append(lines, m.renderCompactGroups(row, width)...)
			continue
		}
		for _, part := range usage.MetricRows(row) {
			for _, slot := range usage.Slots {
				lines = append(lines, m.renderCompactSlot(part, slot, width))
			}
		}
		lines = append(lines, ansi.Truncate("  "+tuiMutedStyle.Render("RESETS  ")+m.renderResetSlot(row, true), width, "…"))
		if !m.settings.CompactMode {
			now := time.Now()
			parts := make([]string, 0, 3)
			for _, slot := range usage.Slots {
				if text := usage.ResetSubtitleText(row, slot, now); text != "" {
					parts = append(parts, usage.SlotLabel(row, slot)+" "+text)
				}
			}
			if text := usage.CreditExpirySubtitle(row, now, width); text != "" {
				parts = append(parts, "RESETS "+text)
			}
			if len(parts) > 0 {
				lines = append(lines, "  "+tuiMutedStyle.Render(ansi.Truncate(strings.Join(parts, " · "), max(2, width-2), "…")))
			} else {
				lines = append(lines, "")
			}
		}
	}
	return strings.Join(lines, "\n")
}

func (m Model) renderUsageSlot(row usage.Row, slot providers.MetricSlot, width int, includeReset bool) string {
	metric, ok := usage.MetricForSlot(row, slot)
	if ok && metric.IsScoped() && !row.AuthRequired {
		// Scoped limits borrow the column: the marker says so, and the scope
		// name is shown on the line below.
		marker := m.scopedMarker()
		inner := max(1, width-lipgloss.Width(marker)-1)
		if metric.Kind == providers.Percentage {
			blocked := usage.IsSlotBlockedByLongerWindow(row, slot)
			return marker + " " + renderUsageBar(metric.Used, inner, m.showRemaining(), row.Loading, false, row.Stale, m.settings, metric.ResetAt, time.Now(), includeReset, blocked)
		}
		text := usage.MetricText(metric, time.Now())
		if row.Loading && metric.Text == "" {
			text = "loading…"
		}
		return marker + " " + tuiMutedStyle.Render(ansi.Truncate(text, inner, "…"))
	}
	if ok && metric.Kind == providers.Percentage {
		blocked := usage.IsSlotBlockedByLongerWindow(row, slot)
		return renderUsageBar(metric.Used, width, m.showRemaining(), row.Loading, false, row.Stale, m.settings, metric.ResetAt, time.Now(), includeReset, blocked)
	}
	text := usage.SlotText(row, slot, time.Now())
	if row.AuthRequired && slot == providers.SessionSlot {
		return tuiErrorStyle.Render(ansi.Truncate(text, width, "…"))
	}
	return tuiMutedStyle.Render(ansi.Truncate(text, width, "…"))
}

// scopedMarker renders the scoped-limit glyph in the active theme.
func (m Model) scopedMarker() string {
	style := lipgloss.NewStyle().Foreground(scopedColor).Bold(true)
	if m.settings.ColorTheme == "monochrome" {
		style = lipgloss.NewStyle().Foreground(textColor).Bold(true)
	}
	return style.Render(usage.ScopedMarker)
}

func (m Model) renderMetricGroupName(name string, last bool) string {
	prefix := "├ "
	if last {
		prefix = "└ "
	}
	return tuiMutedStyle.Render(prefix) + m.scopedMarker() + " " + lipgloss.NewStyle().Foreground(textColor).Render(name)
}

// renderCompactGroups keeps every family and window visible without repeating
// account metadata or rendering unsupported monthly/session placeholders.
func (m Model) renderCompactGroups(row usage.Row, width int) []string {
	slots := usage.MetricGroupSlots(row)
	if len(slots) == 0 {
		return nil
	}
	labelWidth := min(18, max(10, width/3))
	valueWidth := max(3, (width-2-labelWidth-len(slots))/len(slots))
	mode := " LEFT"
	if !m.showRemaining() {
		mode = " USED"
	}
	header := "  " + cell("", labelWidth) + " "
	for _, slot := range slots {
		name := strings.ToUpper(string(slot))
		if slot == providers.SessionSlot {
			name = "5H"
		}
		header += cell(tuiMutedStyle.Render(name+mode), valueWidth) + " "
	}
	lines := []string{strings.TrimRight(header, " ")}
	parts := usage.MetricRows(row)
	for index, part := range parts {
		name := m.renderMetricGroupName(usage.MetricGroupName(part), index == len(parts)-1)
		line := "  " + cell(name, labelWidth) + " "
		values := usage.MetricGroupValues(part)
		for _, slot := range slots {
			line += cell(m.renderUsageSlot(values, slot, valueWidth, true), valueWidth) + " "
		}
		lines = append(lines, strings.TrimRight(line, " "))
	}
	return lines
}

func (m Model) renderCompactSlot(row usage.Row, slot providers.MetricSlot, width int) string {
	labelText := usage.SlotLabel(row, slot)
	labelWidth := min(max(8, len(labelText)), max(3, width-13))
	label := tuiMutedStyle.Render(cell(labelText, labelWidth))
	valueWidth := min(30, max(3, width-2-labelWidth-2))
	return "  " + label + "  " + m.renderUsageSlot(row, slot, valueWidth, true)
}

// renderResetSlot shows the available reset-credit count and, when
// includeExpiry is set, the countdown to the earliest expiry, the way usage
// bars show their reset countdown in compact rows.
func (m Model) renderResetSlot(row usage.Row, includeExpiry bool) string {
	if !row.SupportsResetCredits {
		return tuiMutedStyle.Render("-")
	}
	count := renderCreditCount(usage.ResetSlotText(row), row.ResetsStale, m.settings.ColorTheme)
	if includeExpiry && m.settings.ResetVisible() {
		if countdown := usage.ResetCountdownText(row.ResetCreditsExpireAt, time.Now()); countdown != "" {
			return count + " " + tuiMutedStyle.Render(countdown)
		}
	}
	return count
}

func (m Model) renderResetsTab(width, height int) string {
	if len(m.resetAccounts()) == 0 {
		return m.renderEmpty(width, "No reset-capable accounts", "Banked resets are available only for providers that support them.")
	}
	sidebarWidth := max(3, min(24, width/3))
	mainWidth := max(4, width-sidebarWidth-2)
	room := m.resetPaneHeight(width, height)
	sidebarLines, _ := m.renderResetSidebar(sidebarWidth, room)
	mainLines, _ := m.renderResetMain(mainWidth, room)
	sidebar := lipgloss.NewStyle().Width(sidebarWidth).MaxWidth(sidebarWidth).Render(strings.Join(sidebarLines, "\n"))
	main := lipgloss.NewStyle().Width(mainWidth).MaxWidth(mainWidth).Render(strings.Join(mainLines, "\n"))
	paneHeight := max(lipgloss.Height(sidebar), lipgloss.Height(main))
	divider := lipgloss.NewStyle().Foreground(borderColor).Render(strings.TrimSuffix(strings.Repeat("│\n", paneHeight), "\n"))
	return "\n" + lipgloss.JoinHorizontal(lipgloss.Top, sidebar, divider, " ", main)
}

// resetPaneHeight is the room for the two columns, below a blank line.
func (m Model) resetPaneHeight(width, height int) int {
	return max(1, m.bodyHeight(width, height)-1)
}

// renderResetSidebar lists the accounts around the selected one. For each line
// it also returns which account is there, or -1.
func (m Model) renderResetSidebar(width, room int) ([]string, []int) {
	accounts := m.resetAccounts()
	lines := []string{tuiTitleStyle.Render("Accounts"), ""}
	if room < 4 {
		lines = nil
	}
	shown := slices.Repeat([]int{-1}, len(lines))
	stride := 1
	if !m.settings.CompactMode {
		stride = 3
	}
	// The last account does not need the blank line below it.
	maxRows := max(1, (room-len(lines)+stride/3)/stride)
	start, end := visibleRange(len(accounts), m.cursor, maxRows)
	for i := start; i < end; i++ {
		account := accounts[i]
		marker, nameStyle := "  ", lipgloss.NewStyle().Foreground(textColor)
		if i == m.cursor {
			marker, nameStyle = selectedRowVisual(m.tabRowFocused || m.resetRowsFocused)
		}
		if m.settings.CompactMode {
			line := marker + nameStyle.Render(account.Name) + tuiMutedStyle.Render(" · "+usage.ProviderName(account.Provider))
			lines, shown = append(lines, ansi.Truncate(line, width, "…")), append(shown, i)
			continue
		}
		lines = append(lines, ansi.Truncate(marker+nameStyle.Render(account.Name), width, "…"),
			tuiMutedStyle.Render(ansi.Truncate("  "+usage.ProviderName(account.Provider), width, "…")), "")
		shown = append(shown, i, i, i)
	}
	count := min(len(lines), room)
	return lines[:count], shown[:count]
}

// renderResetMain shows the resets of one account. For each line it also
// returns which reset is there, or -1.
func (m Model) renderResetMain(width, room int) ([]string, []int) {
	lines, shown := m.resetMainLines(width, room)
	for len(shown) < len(lines) {
		shown = append(shown, -1)
	}
	count := min(len(lines), room)
	return lines[:count], shown[:count]
}

func (m Model) resetMainLines(width, room int) ([]string, []int) {
	account, ok := m.resetAccount()
	if !ok {
		account, _ = m.selectedAccount()
	}
	lines := []string{tuiTitleStyle.Render(ansi.Truncate(account.Name, width, "…")), tuiMutedStyle.Render(ansi.Truncate(usage.ProviderName(account.Provider), width, "…")), ""}
	if m.resetLoading && m.resetPayload == nil {
		lines = append(lines, ansi.Truncate(tuiAccentStyle.Render(spinnerFrame(m.spinnerStep))+"  Loading banked resets…", width, "…"))
		return lines, nil
	}
	if m.resetLoading {
		lines = append(lines, ansi.Truncate(tuiAccentStyle.Render(spinnerFrame(m.spinnerStep))+"  Refreshing cached resets…", width, "…"), "")
	}
	if m.resetErr != nil && m.resetPayload == nil {
		lines = append(lines, ansi.Truncate(tuiErrorStyle.Render("Couldn’t load banked resets"), width, "…"), tuiMutedStyle.Render(ansi.Truncate(m.resetErr.Error(), width, "…")))
		return lines, nil
	}
	if m.resetErr != nil {
		lines = append(lines, ansi.Truncate(tuiErrorStyle.Render("Refresh failed · showing cache"), width, "…"), "")
	}
	if m.resetPayload == nil {
		lines = append(lines, tuiMutedStyle.Render(ansi.Truncate("No cached resets.", width, "…")), tuiMutedStyle.Render(ansi.Truncate("Press Enter or → to load.", width, "…")))
		return lines, nil
	}
	availableColor := semanticPaletteFor(m.settings.ColorTheme).good
	if m.resetPayload.AvailableCount == 0 {
		availableColor = semanticPaletteFor(m.settings.ColorTheme).bad
	}
	available := lipgloss.NewStyle().Bold(true).Foreground(availableColor).Render(fmt.Sprintf("%d available", m.resetPayload.AvailableCount))
	earned := ""
	if !m.resetPayload.TotalEarnedUnknown {
		earned = tuiMutedStyle.Render(fmt.Sprintf(" · %d earned", m.resetPayload.TotalEarnedCount))
	}
	lines = append(lines, ansi.Truncate(available+earned, width, "…"), "")
	credits := m.resetPayload.Credits
	if m.notice != "" {
		room-- // The question whether to claim a reset has to stay visible.
	}
	// On a short terminal the chosen reset matters more than what is above it.
	if room-len(lines) < 2 {
		lines = slices.DeleteFunc(lines, func(line string) bool { return line == "" })
		lines = lines[min(len(lines), max(0, len(lines)+2-room)):]
	}
	shown := slices.Repeat([]int{-1}, len(lines))
	maxRows := max(1, (room-len(lines)+1)/3)
	start, end := visibleRange(len(credits), m.creditCursor, maxRows)
	for i := start; i < end; i++ {
		credit := credits[i]
		marker, titleStyle := "  ", lipgloss.NewStyle().Foreground(textColor)
		if i == m.creditCursor {
			marker, titleStyle = selectedRowVisual(m.tabRowFocused || !m.resetRowsFocused)
		}
		status := colorizeResetStatus(usage.ValueOrUnknown(credit.Status), m.settings.ColorTheme)
		title := usage.ValueOrDashString(credit.Title)
		lines = append(lines, ansi.Truncate(marker+titleStyle.Render(title)+"  "+status, width, "…"))
		timing := "  gained " + usage.ResetCreditTimeText(credit.GrantedAt, time.Now(), false) + " · expires " + usage.ResetCreditTimeText(credit.ExpiresAt, time.Now(), true)
		lines = append(lines, tuiMutedStyle.Render(ansi.Truncate(timing, width-2, "…")), "")
		shown = append(shown, i, i, i)
	}
	if len(credits) == 0 {
		lines = append(lines, ansi.Truncate(tuiMutedStyle.Render("No banked resets found."), width, "…"))
	}
	if m.notice != "" {
		lines = lines[:min(len(lines), max(0, room))]
		shown = shown[:min(len(shown), len(lines))]
		lines = append(lines, noticeStyle(m.notice).Render(ansi.Truncate(m.notice, width, "…")))
	}
	return lines, shown
}

func (m Model) resetAccount() (storage.Account, bool) {
	for _, account := range m.resetAccounts() {
		if account.ID == m.resetAccountID {
			return account, true
		}
	}
	return storage.Account{}, false
}

func (m *Model) showFocusedResetCache() bool {
	account, ok := m.selectedAccount()
	if !ok {
		return false
	}
	m.resetAccountID = account.ID
	m.resetPayload = m.resetCache[account.ID]
	m.resetErr = nil
	m.resetLoading = false
	m.creditCursor = 0
	m.consumeArmed, m.notice = "", ""
	if m.resetPayload != nil {
		usage.SortResetCredits(m.resetPayload.Credits)
	}
	return m.resetPayload != nil
}

type settingsItem struct {
	label, value, description string
}

func (m Model) settingsItems() []settingsItem {
	display := "Used"
	if m.showRemaining() {
		display = "Remaining"
	}
	return []settingsItem{
		{"Usage bars", display, "Choose which side of each limit the bars represent."},
		{"Bar fill", sideText(m.settings.BarFill), "Choose which side of the track contains the filled bar."},
		{"Bar layout", barOrderText(m.settings.BarOrder), "Choose the order of percent, bar, and reset countdown in the list."},
		{"Show percent", onOffText(m.settings.PercentVisible()), "Show the percentage next to each bar."},
		{"Show reset", onOffText(m.settings.ResetVisible()), "Show the reset countdown next to each bar."},
		{"Show bar", onOffText(m.settings.BarVisible()), "Show the usage bar itself in the list."},
		{"Color palette", colorThemeText(m.settings.ColorTheme), colorThemeDescription(m.settings.ColorTheme)},
		{"Auto-refresh", refreshIntervalText(m.settings.AutoRefreshSeconds), "Refresh usage automatically after the selected interval."},
		{"Compact mode", onOffText(m.settings.CompactMode), "Hide reset times shown under each account's bars in the list."},
		{"Tiles view", onOffText(m.settings.LabTiles), "Each account is a tile that fills with its 5-hour limit. Press v on the Usage tab to switch."},
		{"Cards view", onOffText(m.settings.LabCards), "One box per provider with a row per account. Press v on the Usage tab to switch."},
	}
}

type settingsValueLayout struct {
	label, value string
}

func settingsValueLayoutFor(label, value string, width int) settingsValueLayout {
	valueMax := max(1, width-2-lipgloss.Width(label))
	if valueMax < 4 {
		label = ansi.Truncate(label, max(1, width-6), "…")
		valueMax = max(1, width-2-lipgloss.Width(label))
	}
	return settingsValueLayout{label: label, value: ansi.Truncate("‹ "+value+" ›", valueMax, "…")}
}

// settingsRowHeight is a setting and its description, below the heading when it
// starts the lab category. A blank line sets the heading apart from the
// settings above it.
func settingsRowHeight(index, start int) int {
	switch {
	case index != tuiLabStart:
		return 2
	case index == start:
		return 3
	default:
		return 4
	}
}

// settingsVisibleRange picks the settings around the cursor that fit.
func (m Model) settingsVisibleRange(height int) (int, int) {
	fits := func(start, end int) bool {
		if start < 0 || end > tuiSettingsRows {
			return false
		}
		used := 0
		for index := start; index < end; index++ {
			used += settingsRowHeight(index, start)
		}
		return used <= height-8
	}
	start, end := m.settingsCursor, m.settingsCursor+1
	for grown := true; grown; {
		grown = false
		if fits(start, end+1) {
			end, grown = end+1, true
		}
		if fits(start-1, end) {
			start, grown = start-1, true
		}
	}
	return start, end
}

// settingsRowAt maps a line of the settings list to a setting.
func (m Model) settingsRowAt(line int) (int, bool) {
	start, end := m.settingsVisibleRange(max(1, m.height-2))
	for index := start; index < end; index++ {
		height := settingsRowHeight(index, start)
		if line < height {
			return index, line >= height-2 // Not on the category heading.
		}
		line -= height
	}
	return 0, false
}

func (m Model) renderSettingsTab(width, height int) string {
	items := m.settingsItems()
	start, end := m.settingsVisibleRange(height)
	lines := []string{""}
	for i := start; i < end; i++ {
		item := items[i]
		if i == tuiLabStart {
			if i > start {
				lines = append(lines, "")
			}
			lines = append(lines, "  "+tuiMutedStyle.Bold(true).Render("LAB")+tuiMutedStyle.Render("  Experimental and off by default. May change or go away."))
		}
		marker, labelStyle := "  ", lipgloss.NewStyle().Foreground(textColor).Bold(true)
		if i == m.settingsCursor {
			marker, labelStyle = selectedRowVisual(m.tabRowFocused)
		}
		layout := settingsValueLayoutFor(item.label, item.value, width)
		value := tuiAccentStyle.Render(layout.value)
		gap := max(0, width-2-lipgloss.Width(layout.label)-lipgloss.Width(value))
		lines = append(lines, marker+labelStyle.Render(layout.label)+strings.Repeat(" ", gap)+value)
		lines = append(lines, "  "+tuiMutedStyle.Render(ansi.Truncate(item.description, max(1, width-2), "…")))
	}
	if start > 0 || end < len(items) {
		lines = append(lines, ansi.Truncate(tuiMutedStyle.Render("  showing "+strconv.Itoa(start+1)+"–"+strconv.Itoa(end)+" of "+strconv.Itoa(len(items))), width, "…"))
	}
	if m.notice != "" {
		lines = append(lines, noticeStyle(m.notice).Render(m.notice))
	}
	return strings.Join(lines, "\n")
}

func (m Model) renderHelp(width int) string {
	key := lipgloss.NewStyle().Foreground(accentColor).Bold(true).Width(18)
	rows := []string{
		key.Render("tab") + "Focus the tab row",
		key.Render("←/→") + "Switch the focused tab",
		key.Render("↑/k  ↓/j") + "Move selection, or scroll tiles and cards",
		key.Render("enter") + "Select or activate",
		key.Render("a") + "Add an account (list only)",
		key.Render("x") + "Reauthenticate selected account (list only)",
		key.Render("e") + "Rename selected account (list only)",
		key.Render("d") + "Remove selected account (list only)",
		key.Render("v") + "Switch between the list and the lab views turned on in Settings",
		key.Render("r") + "Refresh every account now",
		key.Render("? / esc") + "Close this help",
		key.Render("q") + "Quit",
		"",
		lipgloss.NewStyle().Width(18).Render(m.scopedMarker()) + "Provider-specific limit shown in a shared column; its name is below",
	}
	title := tuiTitleStyle.Render("Keyboard shortcuts")
	return "\n" + tuiBorderStyle.Width(dialogWidth(width)).Render(title+"\n\n"+strings.Join(rows, "\n"))
}

func (m Model) renderFooter(width int) string {
	if m.authActive {
		message := "complete sign in in your browser   esc cancel"
		switch {
		case m.authSelectingProvider:
			message = "↑/↓ choose provider   enter select   esc cancel"
		case m.authProviderUsesAPIKey():
			message = "type or paste API key   enter save   esc cancel"
		case m.authProviderUsesCode():
			message = "paste authorization code   enter sign in   ctrl+y copy link   esc cancel"
		case m.authLink != "":
			message = "complete sign in in your browser   ctrl+y copy link   esc cancel"
		}
		return "\n" + tuiMutedStyle.Render(ansi.Truncate(message, width, "…"))
	}
	help := "↑/↓ navigate   q quit   tab focuses tabs   r refresh   ? help"
	switch m.tab {
	case resetsTab:
		if m.resetRowsFocused {
			help = "↑/↓ reset   q quit   enter claim/confirm   ← usage   tab tabs"
		} else {
			help = "↑/↓ account   q quit   enter/→ open   tab focuses tabs   ? help"
		}
	case usageTab:
		help = "↑/↓ navigate   q quit   a add   x reauth   e rename   d remove   r refresh   ? help"
		if len(m.settings.AvailableLayouts()) > 1 {
			help = strings.Replace(help, "r refresh", "v view   r refresh", 1)
		}
		if _, ok := m.usageGrid(); ok {
			help = "v view   r refresh   ? help"
		}
	case settingsTab:
		help = "↑/↓ setting   q quit   ←/→ change   tab focuses tabs   ? help"
	}
	if m.tabRowFocused {
		help = "←/→ switch tab   q quit   ↑/↓ resume + move   tab resume content   ? help"
	}
	if m.showHelp {
		help = "? or esc close help   q quit"
	}
	return "\n" + tuiMutedStyle.Render(ansi.Truncate(help, width, "…"))
}

func (m Model) showRemaining() bool { return m.settings.UsageDisplay == "remaining" }

func selectedRowVisual(tabFocused bool) (string, lipgloss.Style) {
	color := lipgloss.TerminalColor(accentColor)
	if tabFocused {
		color = mutedColor
	}
	markerStyle := lipgloss.NewStyle().Foreground(color).Bold(true)
	return markerStyle.Render("› "), lipgloss.NewStyle().Foreground(color).Bold(true)
}

func nextBarOrder(order string, direction int) string {
	if direction < 0 {
		direction = len(storage.BarOrders) - 1
	}
	index := 0
	for i, candidate := range storage.BarOrders {
		if candidate == order {
			index = i
			break
		}
	}
	return storage.BarOrders[(index+direction)%len(storage.BarOrders)]
}

func barOrderText(order string) string {
	if !storage.ValidBarOrder(order) {
		order = "bar_percent_reset"
	}
	return strings.ReplaceAll(order, "_", " ")
}

func barOrderTokens(order string) []string {
	if !storage.ValidBarOrder(order) {
		order = "bar_percent_reset"
	}
	return strings.Split(order, "_")
}

func barOrderStartsWithPercent(order string) bool {
	if !storage.ValidBarOrder(order) {
		order = "bar_percent_reset"
	}
	return strings.HasPrefix(order, "percent")
}

func renderUsageBar(used *float64, width int, showRemaining, loading, authRequired, stale bool, settings storage.Settings, resetAt *int64, now time.Time, includeReset bool, blocked ...bool) string {
	isBlocked := len(blocked) > 0 && blocked[0]
	if loading {
		skeleton := strings.Repeat("·", max(0, width-5))
		if barOrderStartsWithPercent(settings.BarOrder) {
			return tuiMutedStyle.Render("…  " + skeleton)
		}
		return tuiMutedStyle.Render(skeleton + "  …")
	}
	if authRequired {
		return tuiErrorStyle.Render(cell("sign in required", width))
	}
	if used == nil {
		return tuiMutedStyle.Render(cell("-", width))
	}
	usedValue := usage.PercentValue(*used)
	displayValue := usedValue
	if showRemaining {
		displayValue = 100 - usedValue
	}
	percentage := fmt.Sprintf("%.0f%%", displayValue)
	barColor := usageLipglossColor(usedValue, settings.ColorTheme)
	if stale {
		barColor = semanticPaletteFor(settings.ColorTheme).warning
	}
	if isBlocked {
		barColor = blockedColor
	}
	barStyle := lipgloss.NewStyle().Foreground(barColor)
	if isBlocked {
		barStyle = barStyle.Strikethrough(true).Faint(true)
	}

	var percentText, resetText string
	if settings.PercentVisible() {
		percentText = percentage
	}
	if includeReset && settings.ResetVisible() {
		resetText = usage.ResetCountdownText(resetAt, now)
	}

	order := barOrderTokens(settings.BarOrder)
	staticWidth := 0
	staticCount := 0
	renderBar := settings.BarVisible()
	for _, token := range order {
		switch token {
		case "percent":
			if percentText != "" {
				staticWidth += lipgloss.Width(percentText)
				staticCount++
			}
		case "reset":
			if resetText != "" {
				staticWidth += lipgloss.Width(resetText)
				staticCount++
			}
		}
	}
	segmentCount := staticCount
	if renderBar {
		segmentCount++
	}
	trackWidth := width - staticWidth - max(0, segmentCount-1)

	parts := make([]string, 0, segmentCount)
	for _, token := range order {
		switch token {
		case "percent":
			if percentText != "" {
				parts = append(parts, barStyle.Render(percentText))
			}
		case "reset":
			if resetText != "" {
				if isBlocked {
					parts = append(parts, lipgloss.NewStyle().Foreground(blockedColor).Strikethrough(true).Faint(true).Render(resetText))
				} else {
					parts = append(parts, tuiMutedStyle.Render(resetText))
				}
			}
		case "bar":
			if renderBar {
				parts = append(parts, renderBarTrack(displayValue, max(0, trackWidth), settings.BarFill, barStyle))
			}
		}
	}
	nonEmpty := parts[:0]
	for _, part := range parts {
		if part != "" {
			nonEmpty = append(nonEmpty, part)
		}
	}
	return strings.Join(nonEmpty, " ")
}

func renderBarTrack(displayValue float64, trackWidth int, barFill string, barStyle lipgloss.Style) string {
	if trackWidth == 0 {
		return ""
	}
	filled := filledCells(displayValue, trackWidth)
	trackStyle := lipgloss.NewStyle().Foreground(dimTrackColor)
	if barStyle.GetStrikethrough() {
		trackStyle = lipgloss.NewStyle().Foreground(blockedColor).Strikethrough(true).Faint(true)
	}
	filledBar := barStyle.Render(strings.Repeat("━", filled))
	emptyTrack := trackStyle.Render(strings.Repeat("─", trackWidth-filled))
	if barFill == "right" {
		return emptyTrack + filledBar
	}
	return filledBar + emptyTrack
}

// filledCells is how much of a width a percentage fills: at least one cell for
// anything above zero.
func filledCells(percent float64, width int) int {
	filled := int((percent/100)*float64(width) + 0.5)
	if percent > 0 && filled == 0 {
		filled = 1
	}
	return min(filled, width)
}

type semanticPalette struct {
	good    lipgloss.TerminalColor
	warning lipgloss.TerminalColor
	bad     lipgloss.TerminalColor
}

func semanticPaletteFor(theme string) semanticPalette {
	switch theme {
	case "colorblind":
		return semanticPalette{good: blueColor, warning: orangeColor, bad: magentaColor}
	case "monochrome":
		return semanticPalette{good: accentColor, warning: accentColor, bad: accentColor}
	default:
		return semanticPalette{good: greenColor, warning: amberColor, bad: redColor}
	}
}

func usageLipglossColor(used float64, theme string) lipgloss.TerminalColor {
	return semanticPaletteFor(theme).forUsage(used)
}

func (palette semanticPalette) forUsage(used float64) lipgloss.TerminalColor {
	switch {
	case used >= 65:
		return palette.bad
	case used >= 50:
		return palette.warning
	default:
		return palette.good
	}
}

func renderCreditCount(summary string, stale bool, theme string) string {
	palette := semanticPaletteFor(theme)
	countText, _, _ := strings.Cut(summary, ",")
	count, err := strconv.Atoi(strings.TrimSpace(countText))
	if err != nil {
		if summary == "unavailable" {
			return lipgloss.NewStyle().Foreground(palette.bad).Render(summary)
		}
		return tuiMutedStyle.Render(summary)
	}
	style := lipgloss.NewStyle().Foreground(palette.good).Bold(true)
	if stale {
		style = style.Foreground(palette.warning)
	}
	if count == 0 {
		style = style.Foreground(palette.bad)
	}
	return style.Render(strconv.Itoa(count))
}

func colorizeResetStatus(status, theme string) string {
	palette := semanticPaletteFor(theme)
	color := palette.bad
	if status == "available" {
		color = palette.good
	} else if status == "unknown" {
		color = palette.warning
	}
	return lipgloss.NewStyle().Foreground(color).Render(status)
}

func noticeStyle(notice string) lipgloss.Style {
	if strings.Contains(strings.ToLower(notice), "couldn’t") || strings.Contains(strings.ToLower(notice), "failed") || strings.Contains(strings.ToLower(notice), "again") {
		return tuiErrorStyle
	}
	return tuiAccentStyle
}

func refreshIntervalText(seconds int) string {
	switch seconds {
	case 0:
		return "Off"
	case 30:
		return "30 seconds"
	case 60:
		return "1 minute"
	case 300:
		return "5 minutes"
	case 900:
		return "15 minutes"
	default:
		return fmt.Sprintf("%d seconds", seconds)
	}
}

func sideText(side string) string {
	if side == "left" {
		return "Left"
	}
	return "Right"
}

func colorThemeText(theme string) string {
	switch theme {
	case "colorblind":
		return "Colorblind"
	case "monochrome":
		return "Monochrome"
	default:
		return "Default"
	}
}

func colorThemeDescription(theme string) string {
	switch theme {
	case "colorblind":
		return "Use blue, orange, and magenta for semantic states."
	case "monochrome":
		return "Use the interface accent for every semantic state."
	default:
		return "Use green, amber, and red for semantic states."
	}
}

func onOffText(enabled bool) string {
	if enabled {
		return "On"
	}
	return "Off"
}

func spinnerFrame(step int) string {
	frames := []string{"◜", "◠", "◝", "◞", "◡", "◟"}
	return frames[step%len(frames)]
}

func cell(value string, width int) string {
	return lipgloss.NewStyle().Width(width).MaxWidth(width).Render(ansi.Truncate(value, width, "…"))
}

func visibleRange(total, cursor, capacity int) (int, int) {
	if total <= capacity {
		return 0, total
	}
	start := cursor - capacity/2
	start = max(0, min(start, total-capacity))
	return start, start + capacity
}

func (m Model) startCursorAuthentication() (tea.Model, tea.Cmd) {
	session, err := cursorapi.BeginLogin(time.Now())
	if err != nil {
		m.authErr = err
		return m, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.authCancel, m.authCursorSession, m.authLoading = cancel, &session, true
	openLink := m.showAuthLink(session.LoginURL)
	client, version, name := m.client, m.authVersion, ""
	if m.authReauthID != "" {
		if index, err := storage.FindAccount(m.accounts, m.authReauthID); err == nil {
			name = m.accounts[index].Name
		}
	}
	return m, tea.Batch(openLink, func() tea.Msg {
		account, err := login.WaitForCursor(ctx, client, session, name)
		return authCompletedMsg{account: account, err: err, version: version}
	})
}

func (m Model) usageRowHeight(row usage.Row, wide bool) int {
	groups := len(usage.MetricRows(row))
	if usage.HasMetricGroups(row) {
		if !wide {
			return 2 + groups
		}
		if m.settings.CompactMode {
			return 1 + groups
		}
		return 1 + groups*2
	}

	if wide {
		if m.settings.CompactMode {
			return groups
		}
		return groups * 2
	}
	height := 2 + groups*3
	if !m.settings.CompactMode {
		height++
	}
	return height
}

// usageListSpaced reports whether there is room for blank lines around the
// column headings, next to at least one account and the scroll hint.
func (m Model) usageListSpaced(width, height int) bool {
	return m.bodyHeight(width, height) >= 5
}

// usageRowBudget is how many lines are left for accounts, without the hint
// that is shown when some of them do not fit.
func (m Model) usageRowBudget(width, height int) int {
	budget := m.bodyHeight(width, height) - 1
	if width >= tuiWideAt && m.usageListSpaced(width, height) {
		budget -= 2 // The blank lines around the column headings.
	}
	return max(1, budget)
}

// fitUsageRows switches to compact rows, with the reset times next to the bars,
// when the terminal is too short for the tallest account.
func (m Model) fitUsageRows(width, height int) Model {
	budget := m.usageRowBudget(width, height)
	if len(m.rows) > 1 {
		budget = max(1, budget-1)
	}
	for _, row := range m.rows {
		if m.usageRowHeight(row, true) > budget {
			m.settings.CompactMode = true
			break
		}
	}
	return m
}

func (m Model) usageVisibleRange(width, height int) (int, int) {
	if len(m.rows) == 0 {
		return 0, 0
	}
	wide := width >= tuiWideAt
	budget := m.usageRowBudget(width, height)
	if wide {
		totalHeight := 0
		for _, row := range m.rows {
			totalHeight += m.usageRowHeight(row, wide)
		}
		if totalHeight > budget {
			budget = max(1, budget-1)
		}
	}
	selected := max(0, min(m.cursor, len(m.rows)-1))
	start, end := selected, selected+1
	used := m.usageRowHeight(m.rows[selected], wide)
	for start > 0 && used+m.usageRowHeight(m.rows[start-1], wide) <= budget {
		start--
		used += m.usageRowHeight(m.rows[start], wide)
	}
	for end < len(m.rows) && used+m.usageRowHeight(m.rows[end], wide) <= budget {
		used += m.usageRowHeight(m.rows[end], wide)
		end++
	}
	return start, end
}
