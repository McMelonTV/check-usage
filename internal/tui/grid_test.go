package tui

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/McMelonTV/check-usage/internal/providers"
	"github.com/McMelonTV/check-usage/internal/storage"
	"github.com/McMelonTV/check-usage/internal/usage"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func gridMetric(slot providers.MetricSlot, left float64, resetIn time.Duration, scope string) providers.Metric {
	used, resetAt := 100-left, time.Now().Add(resetIn+30*time.Second).Unix()
	return providers.Metric{Kind: providers.Percentage, Slot: slot, Used: &used, ResetAt: &resetAt, Scope: scope}
}

func gridRow(name, provider string, metrics ...providers.Metric) usage.Row {
	row := usage.BaseRow(storage.Account{ID: name, Name: name, Provider: provider})
	row.Metrics = metrics
	return row
}

// gridTestModel has every kind of account the grid must place.
func gridTestModel(layout string) Model {
	const day = 24 * time.Hour
	session, weekly, monthly := providers.SessionSlot, providers.WeeklySlot, providers.MonthlySlot
	signedOut := gridRow("Codex a-very-long-workspace-name", providers.Codex)
	signedOut.AuthRequired = true
	loading := gridRow("Fireworks 日本語アカウント", providers.Fireworks)
	loading.Loading = true
	stale := gridRow("Codex Old", providers.Codex, gridMetric(session, 90, 3*time.Hour, ""), gridMetric(weekly, 40, 3*day, ""))
	stale.Stale = true
	banked := gridRow("Claude Max", providers.Claude, gridMetric(session, 63, 200*time.Minute, ""), gridMetric(weekly, 41, 3*day, ""), gridMetric(monthly, 22, 3*day, "Fable weekly"))
	banked.ResetCredits = "2, exp. 3d"
	m := Model{
		width: 110, height: 60, initialized: true, settings: storage.DefaultSettings(),
		rows: []usage.Row{
			gridRow("Antigravity", providers.Antigravity, gridMetric(session, 0, 54*time.Minute, "Gemini"), gridMetric(weekly, 54, 6*day, "Gemini"), gridMetric(session, 100, 0, "Claude/GPT"), gridMetric(weekly, 100, 0, "Claude/GPT")),
			gridRow("Work", providers.Antigravity, gridMetric(session, 45, 2*time.Hour, "Gemini"), gridMetric(weekly, 5, day, "Gemini")),
			gridRow("Claude", providers.Claude, gridMetric(session, 100, 0, ""), gridMetric(weekly, 0, 14*time.Hour, "")),
			gridRow("Claude A", providers.Claude, gridMetric(session, 0, 92*time.Minute, ""), gridMetric(weekly, 20, 5*day, "")),
			banked,
			gridRow("Codex Team", providers.Codex, gridMetric(session, 48, 268*time.Minute, ""), gridMetric(weekly, 77, 6*day, "")),
			stale,
			signedOut,
			gridRow("Cursor", providers.Cursor, gridMetric(monthly, 16, 12*day, "Cursor models"), gridMetric(monthly, 0, 12*day, "Other models")),
			gridRow("DeepSeek", providers.DeepSeek, providers.Metric{Kind: providers.Text, Slot: session, Text: "$12.40"}),
			loading,
			gridRow("OpenCode", providers.OpenCodeGo, gridMetric(session, 66, 2*time.Hour, ""), gridMetric(weekly, 35, 4*day, ""), gridMetric(monthly, 80, 20*day, "")),
			gridRow("Vercel Token Pass", providers.Vercel, providers.Metric{Kind: providers.Percentage, Slot: session}),
		},
	}
	for _, row := range m.rows {
		m.accounts = append(m.accounts, storage.Account{ID: row.ID, Name: row.Name, Provider: row.ProviderID})
	}
	m.settings.UsageLayout, m.settings.UsageDisplay = layout, "remaining"
	m.settings.LabTiles, m.settings.LabCards = true, true
	return m
}

func gridText(t *testing.T, m Model) string {
	t.Helper()
	if _, ok := m.usageGrid(); !ok {
		t.Fatalf("grid is not shown at %dx%d", m.width, m.height)
	}
	return ansi.Strip(m.View())
}

func TestGridFitsTerminal(t *testing.T) {
	for _, layout := range []string{storage.LayoutTiles, storage.LayoutCards} {
		for _, state := range []string{"normal", "notice", "warning"} {
			for _, width := range []int{102, 124, 200} {
				for height := tuiMinHeight; height <= 60; height += 4 {
					m := gridTestModel(layout)
					m.width, m.height = width, height
					switch state {
					case "notice":
						m.notice = "Account refreshed"
					case "warning":
						m.err = errors.New("offline")
					}
					grid, ok := m.usageGrid()
					if !ok {
						continue // The list is shown instead.
					}
					for _, scroll := range []int{0, grid.maxScroll} {
						m.gridScroll = scroll
						view := ansi.Strip(m.View())
						name := fmt.Sprintf("%s %s %dx%d scroll %d", layout, state, width, height, scroll)
						if got := lipgloss.Height(view); got > height {
							t.Fatalf("%s: view height = %d:\n%s", name, got, view)
						}
						for _, line := range strings.Split(view, "\n") {
							if got := lipgloss.Width(line); got > width {
								t.Fatalf("%s: line width = %d:\n%s", name, got, line)
							}
						}
					}
				}
			}
		}
	}
}

func TestGridScrollReachesEveryAccount(t *testing.T) {
	for layout, names := range map[string][]string{
		storage.LayoutTiles: {"Gemini", "Max", "Team", "Cursor models", "DeepSeek", "Token Pass"},
		storage.LayoutCards: {"Gemini", "Max", "Team", "Cursor models", "DeepSeek", "Token Pass"},
	} {
		m := gridTestModel(layout)
		m.height = 20
		if view := gridText(t, m); !strings.Contains(view, "↑/↓ to scroll") {
			t.Fatalf("%s: test needs a grid that scrolls:\n%s", layout, view)
		}
		seen := gridText(t, m)
		for range 100 {
			before := m.gridScroll
			updated, _ := m.Update(tea.MouseMsg{Button: tea.MouseButtonWheelDown})
			if m = updated.(Model); m.gridScroll == before {
				break
			}
			seen += gridText(t, m)
		}
		for _, name := range names {
			if !strings.Contains(seen, name) {
				t.Errorf("%s: scrolling never shows %s", layout, name)
			}
		}
		// One key press leaves the end, however far down was pressed.
		end := m.gridScroll
		updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyUp})
		if got := updated.(Model).gridScroll; got != end-1 {
			t.Errorf("%s: up moves from %d to %d", layout, end, got)
		}
	}
}

func TestGridDoesNotManageAccounts(t *testing.T) {
	for _, layout := range []string{storage.LayoutTiles, storage.LayoutCards} {
		m := gridTestModel(layout)
		m.cursor = 5
		view := gridText(t, m)
		for _, hidden := range []string{"navigate", "q quit", "a add", "x reauth", "e rename", "d remove", "›"} {
			if strings.Contains(view, hidden) {
				t.Errorf("%s: shows %q", layout, hidden)
			}
		}
		if !strings.Contains(view, "v view   r refresh   ? help") {
			t.Errorf("%s: footer is missing its keys", layout)
		}
		for _, key := range []string{"a", "x", "e", "d", "d", "up", "down", "left", "right", "end"} {
			updated, cmd := m.updateActiveTab(key)
			got := updated.(Model)
			if cmd != nil || got.cursor != 5 || got.authActive || got.editingName || got.removeArmed != "" || got.notice != "" {
				t.Errorf("%s: %q acts on an account", layout, key)
			}
		}
		for range 2 { // A double click reauthenticates in the list.
			updated, cmd := m.Update(tea.MouseMsg{X: 8, Y: 8, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
			if m = updated.(Model); cmd != nil || m.cursor != 5 || m.authActive {
				t.Errorf("%s: a click acts on an account", layout)
			}
		}
		if _, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")}); cmd == nil {
			t.Errorf("%s: q no longer quits", layout)
		}
	}

	// A pending removal does not follow the user into a grid and back.
	m := gridTestModel(storage.LayoutList)
	m.accountsPath = filepath.Join(t.TempDir(), "accounts.json")
	for _, key := range []string{"d", "v", "v", "v"} {
		updated, _ := m.updateActiveTab(key)
		m = updated.(Model)
	}
	if m.settings.UsageLayout != storage.LayoutList || m.removeArmed != "" || m.notice != "" {
		t.Fatalf("removal still armed after switching: %q, %q", m.removeArmed, m.notice)
	}
}

func TestGridFallsBackToListWhenTooShort(t *testing.T) {
	m := gridTestModel(storage.LayoutTiles)
	m.height = tuiMinHeight
	if _, ok := m.usageGrid(); ok {
		t.Fatal("tiles shown in a terminal too short for them")
	}
	if view := ansi.Strip(m.View()); !strings.Contains(view, "ACCOUNT") {
		t.Fatalf("list not shown instead:\n%s", view)
	}
}

func TestGridShowsEveryLimit(t *testing.T) {
	view := gridText(t, gridTestModel(storage.LayoutTiles))
	for _, want := range []string{
		"5h 48%", "week 77%", // Two limits.
		"week 35%", "month 80%", // Three limits.
		"✦ Fable wk 22%",     // A model limit in a borrowed slot.
		"month 16%",          // Only a long limit.
		"5h -",               // No measurement yet.
		"5h 100%", "blocked", // Held up by the weekly limit.
		"$12.40", "Sign in required", "loading…", "stale", "2 resets",
		"Antigravity · Work",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("tiles are missing %q", want)
		}
	}
	if t.Failed() {
		t.Log(view)
	}

	view = gridText(t, gridTestModel(storage.LayoutCards))
	for _, want := range []string{
		"48%", "4h28m", "77%", "■ 5h", "━ week", "━ month",
		"month ━", "✦ Fable weekly ━", // Further limits name themselves.
		"blocked", "$12.40", "Sign in required", "loading…", "Old     stale",
		"● 1 of 3 ready, 2 resets", "● 2 of 3 ready", "Antigravity · Work",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("cards are missing %q", want)
		}
	}
	if t.Failed() {
		t.Log(view)
	}
}

func TestGridSummary(t *testing.T) {
	view := gridText(t, gridTestModel(storage.LayoutTiles))
	// Not ready: Gemini, Claude, Claude A, the signed-out account, and Other
	// models. Accounts without a measured limit are not counted.
	if !strings.Contains(view, "7 of 12 ready") {
		t.Errorf("wrong ready count:\n%s", view)
	}
	if !strings.Contains(view, "next back  Antigravity Gemini 54m · Claude A 1h32m · Claude 14h") {
		t.Errorf("wrong reset order:\n%s", view)
	}
}

func TestGridFollowsDisplaySettings(t *testing.T) {
	m := gridTestModel(storage.LayoutTiles)
	m.settings.UsageDisplay = "used"
	if view := gridText(t, m); !strings.Contains(view, "5h 52%") || !strings.Contains(view, "week 23%") {
		t.Fatalf("tiles ignore used percentages:\n%s", view)
	}
	m.settings.ShowPercent, m.settings.ShowReset = new(false), new(false)
	if view := gridText(t, m); strings.Contains(view, "52%") || strings.Contains(view, "4h28m") {
		t.Fatalf("tiles show hidden values:\n%s", view)
	}
}

func pressKey(t *testing.T, m Model, key tea.KeyMsg) Model {
	t.Helper()
	updated, cmd := m.Update(key)
	if cmd != nil {
		cmd() // Saves the settings.
	}
	return updated.(Model)
}

func TestLabViewsAreOptIn(t *testing.T) {
	v := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("v")}
	toggle := tea.KeyMsg{Type: tea.KeyRight}
	const list, tiles, cards = storage.LayoutList, storage.LayoutTiles, storage.LayoutCards

	m := gridTestModel(list)
	m.settings = storage.DefaultSettings()
	m.accountsPath = filepath.Join(t.TempDir(), "accounts.json")
	if m = pressKey(t, m, v); m.settings.UsageLayout != list {
		t.Fatalf("v opened %q with every lab view off", m.settings.UsageLayout)
	}
	if strings.Contains(ansi.Strip(m.View()), "v view") {
		t.Fatal("footer offers v with nothing to switch to")
	}

	// Each view is turned on by itself, and v visits only those.
	for _, step := range []struct {
		setting int
		visits  []string
	}{
		{tuiLabStart + 1, []string{cards, list}},
		{tuiLabStart, []string{tiles, cards, list}},
		{tuiLabStart + 1, []string{tiles, list}},
	} {
		m.tab, m.settingsCursor = settingsTab, step.setting
		m = pressKey(t, m, toggle)
		m.tab = usageTab
		if !strings.Contains(ansi.Strip(m.View()), "v view") {
			t.Fatal("footer does not offer v")
		}
		for _, want := range step.visits {
			if m = pressKey(t, m, v); m.settings.UsageLayout != want {
				t.Fatalf("v opened %q, want %q", m.settings.UsageLayout, want)
			}
			if saved, err := storage.LoadSettings(m.accountsPath); err != nil || saved.UsageLayout != want {
				t.Fatalf("saved layout = %q, %v, want %q", saved.UsageLayout, err, want)
			}
		}
	}

	// Turning off the view in use returns to the list.
	m = pressKey(t, m, v)
	m.tab, m.settingsCursor = settingsTab, tuiLabStart
	if m = pressKey(t, m, toggle); m.settings.LabTiles || m.settings.UsageLayout != list {
		t.Fatalf("after turning tiles off: tiles = %v, layout = %q", m.settings.LabTiles, m.settings.UsageLayout)
	}
}

func TestSettingsCategoryFitsAndMapsMouse(t *testing.T) {
	m := Model{width: 110, initialized: true, tab: settingsTab, settings: storage.DefaultSettings()}
	items := m.settingsItems()
	if len(items) != tuiSettingsRows {
		t.Fatalf("%d settings, but %d are reachable", len(items), tuiSettingsRows)
	}
	for height := tuiMinHeight; height <= 40; height++ {
		m.height = height
		for cursor, selected := range items {
			m.settingsCursor = cursor
			view := ansi.Strip(m.View())
			if got := lipgloss.Height(view); got > height {
				t.Fatalf("height %d, cursor %d: view height = %d:\n%s", height, cursor, got, view)
			}
			if !strings.Contains(view, "› "+selected.label) {
				t.Fatalf("height %d: %q is scrolled away:\n%s", height, selected.label, view)
			}
			if cursor >= tuiLabStart && height >= 24 && !strings.Contains(view, "LAB") {
				t.Fatalf("height %d: %q is shown without its category:\n%s", height, selected.label, view)
			}
			for y, line := range strings.Split(view, "\n") {
				if strings.Contains(line, "LAB") {
					if index, ok := m.settingsRowAt(y - 5); ok {
						t.Fatalf("height %d: the heading acts as setting %d", height, index)
					}
				}
				for want, item := range items {
					if !strings.Contains(line, " "+item.label+"  ") {
						continue
					}
					for _, row := range []int{y, y + 1} { // The setting and its description.
						if index, ok := m.settingsRowAt(row - 5); !ok || index != want {
							t.Fatalf("height %d, cursor %d: %q at line %d maps to %d, %v:\n%s", height, cursor, item.label, row, index, ok, view)
						}
					}
				}
			}
		}
	}
}

// TestGridSurvivesAnyAccount throws random accounts at the grids, including
// combinations no provider has: any mix of windows, pools, balances, and states.
func TestGridSurvivesAnyAccount(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	pick := func(values ...string) string { return values[random.IntN(len(values))] }
	slots := []providers.MetricSlot{providers.SessionSlot, providers.WeeklySlot, providers.MonthlySlot}
	for round := range 150 {
		m := gridTestModel([]string{storage.LayoutTiles, storage.LayoutCards}[round%2])
		m.settings.UsageDisplay = pick("used", "remaining")
		m.settings.BarFill = pick("left", "right")
		m.settings.ColorTheme = pick("default", "colorblind", "monochrome")
		m.settings.ShowPercent, m.settings.ShowReset = new(random.IntN(4) > 0), new(random.IntN(4) > 0)
		m.rows = nil
		for index := range 1 + random.IntN(14) {
			name := fmt.Sprintf("a%02d%s", index, pick("", " team", " 日本語アカウント", " 🚀👩‍💻", " with.a.very.long@address.example"))
			row := gridRow(name, pick(providers.Claude, providers.Codex, providers.Antigravity, providers.Cursor, providers.Vercel, "a custom provider with a long name"))
			for range random.IntN(8) {
				metric := gridMetric(slots[random.IntN(3)], random.Float64()*140-20, time.Duration(random.IntN(1000)-20)*time.Hour, pick("", "", "Fable weekly", "Gemini", "日本語", "An extraordinarily long pool"))
				switch random.IntN(8) {
				case 0:
					metric.Used = nil
				case 1:
					metric.ResetAt = nil
				case 2:
					metric = providers.Metric{Kind: providers.Text, Slot: metric.Slot, Label: pick("", "BALANCE"), Text: pick("$12.40", "1,234,567,890 credits remaining this month")}
				}
				row.Metrics = append(row.Metrics, metric)
			}
			row.Stale, row.Loading, row.AuthRequired = random.IntN(6) == 0, random.IntN(12) == 0, random.IntN(12) == 0
			row.ResetCredits = pick("-", "0", "3, exp. 2d", "128", "unavailable")
			m.rows = append(m.rows, row)
		}
		for _, size := range [][2]int{{102, 24}, {130, 40}, {102, 400}} {
			m.width, m.height = size[0], size[1]
			view := ansi.Strip(m.View())
			if got := lipgloss.Height(view); got > m.height {
				t.Fatalf("round %d: view height = %d, terminal height = %d:\n%s", round, got, m.height, view)
			}
			for _, line := range strings.Split(view, "\n") {
				if got := lipgloss.Width(line); got > m.width {
					t.Fatalf("round %d: line width = %d, terminal width = %d:\n%s", round, got, m.width, line)
				}
			}
			if m.height < 400 {
				continue
			}
			for _, row := range m.rows {
				// Pools stand in for the account, whose name heads them.
				if !strings.Contains(view, row.Name[:3]) {
					t.Fatalf("round %d: account %q is missing:\n%s", round, row.Name, view)
				}
			}
		}
	}
}

func TestGridHandlesUnusualLimits(t *testing.T) {
	const day = 24 * time.Hour
	session, weekly, monthly := providers.SessionSlot, providers.WeeklySlot, providers.MonthlySlot
	unknown := providers.Metric{Kind: providers.Percentage, Slot: session}
	balance := providers.Metric{Kind: providers.Text, Slot: monthly, Label: "BALANCE", Text: "$12.40"}
	for _, tt := range []struct {
		name         string
		metrics      []providers.Metric
		tiles, cards []string
		known, ready bool
	}{
		{"unknown 5h limit", []providers.Metric{unknown, gridMetric(weekly, 40, day, "")}, []string{"5h -", "week 40%"}, []string{" - ", "40%"}, true, true},
		{"balance and limits", []providers.Metric{balance, gridMetric(session, 66, 2*time.Hour, ""), gridMetric(weekly, 35, day, "")}, []string{"5h 66%", "week 35%", "balance", "$12.40"}, []string{"66%", "35%", "balance $12.40"}, true, true},
		{"balance and week", []providers.Metric{balance, gridMetric(weekly, 35, day, "")}, []string{"$12.40", "week 35%"}, []string{"$12.40", "35%", "━ week"}, true, true},
		{"nearly empty", []providers.Metric{gridMetric(session, 0.4, time.Hour, "")}, []string{"5h <1%"}, []string{"<1%"}, true, true},
		{"empty", []providers.Metric{gridMetric(session, 0, time.Hour, "")}, []string{"5h 0%"}, []string{"0%"}, true, false},
		{"pools only", []providers.Metric{gridMetric(weekly, 0, day, "Fable weekly"), gridMetric(monthly, 71, day, "Opus weekly")}, []string{"✦ Fable wk 0%", "✦ Opus wk 71%"}, []string{"✦ Fable weekly ─", "✦ Opus weekly ━"}, true, true},
		{"empty pools only", []providers.Metric{gridMetric(weekly, 0, day, "Fable weekly")}, []string{"0 of 1 ready"}, []string{"none ready"}, true, false},
		{"pool gone, account fine", []providers.Metric{gridMetric(session, 80, time.Hour, ""), gridMetric(weekly, 0, day, "Fable weekly")}, []string{"5h 80%"}, []string{"80%"}, true, true},
		{"months ahead", []providers.Metric{gridMetric(monthly, 35, 364*day+23*time.Hour, "")}, []string{"364d"}, []string{"35%   364d"}, true, true},
	} {
		for layout, wants := range map[string][]string{storage.LayoutTiles: tt.tiles, storage.LayoutCards: tt.cards} {
			m := gridTestModel(layout)
			m.rows = []usage.Row{gridRow("Claude", providers.Claude, tt.metrics...)}
			view := gridText(t, m)
			for _, want := range wants {
				if !strings.Contains(view, want) {
					t.Errorf("%s: %s are missing %q:\n%s", tt.name, layout, want, view)
				}
			}
			before := fmt.Sprint(m.gridGroups()[0].lanes[0].long)
			lane := m.gridGroups()[0].lanes[0]
			if status := lane.status(); status.known != tt.known || status.ready != tt.ready {
				t.Errorf("%s: status = %+v, want known %v, ready %v", tt.name, status, tt.known, tt.ready)
			}
			if lane.status(); len(fmt.Sprint(lane.long)) != len(before) {
				t.Errorf("%s: reading the status changed the limits", tt.name)
			}
		}
	}

	// An unknown limit must not look like a full one.
	m := gridTestModel(storage.LayoutTiles)
	w := newGridWindow(m.rows[0], unknown)
	if filled, _ := m.blockFill(w, 20, false, false); filled != 0 {
		t.Errorf("unknown limit fills %d cells", filled)
	}
}

func TestCardsNameEveryUncommonLimit(t *testing.T) {
	m := gridTestModel(storage.LayoutCards)
	week, month := gridMetric(providers.WeeklySlot, 55, 48*time.Hour, ""), gridMetric(providers.MonthlySlot, 90, 480*time.Hour, "")
	session := gridMetric(providers.SessionSlot, 80, time.Hour, "")
	m.rows = []usage.Row{
		gridRow("Claude A", providers.Claude, session, week),
		gridRow("Claude B", providers.Claude, session, month),
		gridRow("Claude C", providers.Claude, month),
	}
	view := gridText(t, m)
	// Months are more common here, so only the week is named in its row.
	if !strings.Contains(view, "━ month ") || !strings.Contains(view, "week ━") || strings.Contains(view, "month ━") {
		t.Fatalf("ambiguous limits:\n%s", view)
	}
}

func TestSplitGroupStaysInOrder(t *testing.T) {
	m := gridTestModel(storage.LayoutTiles)
	m.rows = nil
	for _, name := range []string{"Codex"} {
		m.rows = append(m.rows, gridRow(name, providers.Codex, gridMetric(providers.SessionSlot, 50, time.Hour, "")))
	}
	for index := range 6 {
		m.rows = append(m.rows, gridRow(fmt.Sprintf("Claude %d", index), providers.Claude, gridMetric(providers.SessionSlot, 50, time.Hour, "")))
	}
	area := m.tileArea(m.gridGroups(), tuiContentWidth(m.width), time.Now())
	last := map[string]int{}
	for _, hit := range area.hits {
		provider := m.rows[hit.row].Provider
		if hit.row < last[provider] {
			t.Fatalf("%s is shown after a later account", m.rows[hit.row].Name)
		}
		last[provider] = hit.row
	}
}

func TestTilesOrderWindowsWithoutGaps(t *testing.T) {
	session := gridMetric(providers.SessionSlot, 33, time.Hour, "")
	week, month := gridMetric(providers.WeeklySlot, 48, 48*time.Hour, ""), gridMetric(providers.MonthlySlot, 90, 480*time.Hour, "")
	pool := gridMetric(providers.MonthlySlot, 22, 48*time.Hour, "Fable weekly")
	for name, tt := range map[string]struct {
		metrics []providers.Metric
		want    []string
	}{
		"in order":     {[]providers.Metric{session, week, month, pool}, []string{"5h 33%", "week 48%", "month 90%", "Fable wk 22%"}},
		"out of order": {[]providers.Metric{pool, month, week, session}, []string{"5h 33%", "week 48%", "month 90%", "Fable wk 22%"}},
		"no week":      {[]providers.Metric{session, month}, []string{"5h 33%", "month 90%"}},
		"only a month": {[]providers.Metric{month}, []string{"Acme", "month 90%"}},
	} {
		m := gridTestModel(storage.LayoutTiles)
		m.rows = []usage.Row{gridRow("Acme", providers.Claude, tt.metrics...)}
		lines, first := strings.Split(gridText(t, m), "\n"), 0
		for i, want := range tt.want {
			at := slices.IndexFunc(lines, func(line string) bool { return strings.Contains(line, want) })
			if i == 0 {
				first = at
			}
			if at < 0 || at != first+2*i {
				t.Errorf("%s: %q is on line %d, want %d", name, want, at, first+2*i)
			}
		}
	}
}

func TestCardDotShowsWhetherAnythingIsReady(t *testing.T) {
	low := gridRow("Claude A", providers.Claude, gridMetric(providers.SessionSlot, 5, time.Hour, ""))
	empty := gridRow("Claude B", providers.Claude, gridMetric(providers.SessionSlot, 0, time.Hour, ""))
	for _, tt := range []struct {
		rows []usage.Row
		want lipgloss.TerminalColor
	}{
		{[]usage.Row{low}, greenColor}, {[]usage.Row{low, empty}, greenColor}, {[]usage.Row{empty}, redColor},
	} {
		m := gridTestModel(storage.LayoutCards)
		m.rows = tt.rows
		width := tuiContentWidth(m.width)
		c := canvas{width: width}
		m.cardArea(m.gridGroups(), width, time.Now()).paint(&c)
		found := false
		for _, cell := range c.rows[0] {
			if cell.text == "●" {
				found = true
				if cell.style.fg != tt.want {
					t.Errorf("%d accounts: dot is %v, want %v", len(tt.rows), cell.style.fg, tt.want)
				}
			}
		}
		if !found {
			t.Error("card has no dot")
		}
	}
}

func TestTilesWithoutSessionTakeNoExtraSpace(t *testing.T) {
	m := gridTestModel(storage.LayoutTiles)
	month := gridRow("Monthly", providers.Claude, gridMetric(providers.MonthlySlot, 90, 480*time.Hour, ""))
	both := gridRow("Both", providers.Claude, gridMetric(providers.SessionSlot, 33, time.Hour, ""), gridMetric(providers.WeeklySlot, 48, 48*time.Hour, ""))
	height := func(rows ...usage.Row) int {
		m.rows = rows
		return m.tileArea(m.gridGroups(), tuiContentWidth(m.width), time.Now()).height
	}
	if got := height(month); got != 4 { // Heading, name, line, caption.
		t.Errorf("a monthly account alone takes %d rows, want 4", got)
	}
	if got, want := height(both, month), height(both); got != want {
		t.Errorf("a monthly account grows its row of tiles from %d to %d", want, got)
	}
	// Next to a tile, its line stays level with the others.
	lines := strings.Split(gridText(t, m), "\n")
	at := slices.IndexFunc(lines, func(line string) bool { return strings.Contains(line, "week 48%") })
	m.rows = []usage.Row{both, month}
	lines = strings.Split(gridText(t, m), "\n")
	if at < 0 || !strings.Contains(lines[at], "month 90%") || !strings.Contains(lines[at-2], "Monthly") {
		t.Errorf("limits are not level:\n%s", strings.Join(lines, "\n"))
	}
}
