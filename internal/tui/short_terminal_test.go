package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/McMelonTV/check-usage/internal/providers"
	"github.com/McMelonTV/check-usage/internal/providers/codexapi"
	"github.com/McMelonTV/check-usage/internal/storage"
	"github.com/McMelonTV/check-usage/internal/usage"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func shortTerminalModel(accounts, credits int) Model {
	m := Model{width: 110, initialized: true, settings: storage.DefaultSettings(), resetRowsFocused: true}
	for i := range accounts {
		account := storage.Account{ID: fmt.Sprint(i), Name: fmt.Sprintf("Account %02d", i), Provider: providers.Codex}
		if i%3 == 0 {
			account.Provider = providers.Antigravity
		}
		m.accounts = append(m.accounts, account)
		m.rows = append(m.rows, usage.BaseRow(account))
	}
	m.resetPayload = &codexapi.ResetCreditsPayload{AvailableCount: credits}
	for i := range credits {
		m.resetPayload.Credits = append(m.resetPayload.Credits, codexapi.ResetCreditDetail{
			Status: "available", Title: fmt.Sprintf("Reset %02d", i), GrantedAt: "2026-08-01T12:00:00Z", ExpiresAt: "2026-08-09T12:00:00Z",
		})
	}
	return m
}

func TestTabsKeepHeaderOnShortTerminals(t *testing.T) {
	base := shortTerminalModel(12, 9)
	for height := tuiMinHeight; height <= 40; height++ {
		for _, compact := range []bool{false, true} {
			for _, state := range []string{"normal", "notice", "warning", "reset error", "rename"} {
				for _, tab := range []tuiTab{usageTab, resetsTab, settingsTab} {
					if state == "rename" && tab != usageTab {
						continue
					}
					m := base
					m.height, m.tab, m.settings.CompactMode = height, tab, compact
					switch state {
					case "notice":
						m.notice = "Press Enter again to claim"
					case "warning":
						m.err = errors.New("offline")
					case "reset error":
						m.resetErr = errors.New("offline")
					case "rename":
						m.editingName, m.nameInput = true, "Personal"
					}
					count := len(m.rows)
					if tab == resetsTab {
						count = len(m.resetAccounts())
					}
					for m.cursor = 0; m.cursor < count; m.cursor++ {
						m.creditCursor = m.cursor
						where := fmt.Sprintf("height %d compact %v %s tab %d cursor %d", height, compact, state, tab, m.cursor)
						view := ansi.Strip(m.View())
						if got := lipgloss.Height(view); got > height {
							t.Fatalf("%s: view is %d lines:\n%s", where, got, view)
						}
						for _, want := range []string{"AI USAGE", "Settings", "q quit"} {
							if !strings.Contains(view, want) {
								t.Fatalf("%s: %q is not on screen:\n%s", where, want, view)
							}
						}
						if state == "notice" && tab != settingsTab && !strings.Contains(view, m.notice) {
							t.Fatalf("%s: notice is not on screen:\n%s", where, view)
						}
						if state == "rename" {
							if !strings.Contains(view, "█Personal") || !strings.Contains(view, "Enter save") {
								t.Fatalf("%s: editor is not on screen:\n%s", where, view)
							}
							continue
						}
						// Two lines of warning leave no room for everything on the shortest terminals.
						if state == "warning" && height < 14 {
							continue
						}
						if tab == usageTab && !strings.Contains(view, "› "+m.rows[m.cursor].Name) {
							t.Fatalf("%s: selected account is not on screen:\n%s", where, view)
						}
						if tab == usageTab {
							for y, line := range strings.Split(view, "\n") {
								for i, row := range m.rows {
									if !strings.Contains(line, row.Name) {
										continue
									}
									if got, ok := m.usageMouseRowIndex(y); !ok || got != i {
										t.Fatalf("%s: %s at y=%d maps to (%d, %v)", where, row.Name, y, got, ok)
									}
								}
							}
						}
						if tab == resetsTab && (!strings.Contains(view, "› "+m.resetAccounts()[m.cursor].Name) ||
							!strings.Contains(view, "› "+m.resetPayload.Credits[m.creditCursor].Title)) {
							t.Fatalf("%s: selection is not on screen:\n%s", where, view)
						}
					}
				}
			}
		}
	}
}

// A double click claims a reset, so a click has to select the one it is on.
func TestResetsMouseFollowsScrolling(t *testing.T) {
	m := shortTerminalModel(12, 9)
	m.tab = resetsTab
	for _, height := range []int{12, 14, 18, 24, 40} {
		for _, compact := range []bool{false, true} {
			for _, state := range []string{"normal", "loading", "error", "warning"} {
				m.height, m.settings.CompactMode = height, compact
				m.resetLoading, m.resetErr, m.err = state == "loading", nil, nil
				if state == "error" {
					m.resetErr = errors.New("offline")
				}
				if state == "warning" {
					m.err = errors.New("offline")
				}
				accounts := m.resetAccounts()
				for m.cursor = range accounts {
					m.creditCursor = m.cursor
					for y, line := range strings.Split(ansi.Strip(m.View()), "\n") {
						for i, account := range accounts {
							// The account's own name is also the title of the right column.
							if len(line) > 26 && strings.Contains(line[:26], account.Name) {
								if got, ok := m.mouseResetAccountIndex(y); !ok || got != i {
									t.Fatalf("height %d %s: %s at y=%d maps to (%d, %v)", height, state, account.Name, y, got, ok)
								}
							}
						}
						for i, credit := range m.resetPayload.Credits {
							if strings.Contains(line, credit.Title) {
								if got, ok := m.mouseResetCreditIndex(y); !ok || got != i {
									t.Fatalf("height %d %s: %s at y=%d maps to (%d, %v)", height, state, credit.Title, y, got, ok)
								}
							}
						}
					}
				}
			}
		}
	}
}
