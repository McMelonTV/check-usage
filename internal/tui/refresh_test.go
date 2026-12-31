package tui

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/McMelonTV/check-usage/internal/providers"
	"github.com/McMelonTV/check-usage/internal/providers/codexapi"
	"github.com/McMelonTV/check-usage/internal/remote"
	"github.com/McMelonTV/check-usage/internal/storage"
	"github.com/McMelonTV/check-usage/internal/usage"
	"github.com/McMelonTV/check-usage/usageapi"
	tea "github.com/charmbracelet/bubbletea"
)

func pressR(t *testing.T, m Model) (Model, tea.Cmd) {
	t.Helper()
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	return updated.(Model), cmd
}

// runLoad runs the dashboard load inside a refresh command, skipping timers.
func runLoad(t *testing.T, cmd tea.Cmd) dashboardLoadedMsg {
	t.Helper()
	if cmd == nil {
		t.Fatal("no refresh started")
	}
	batch, ok := cmd().(tea.BatchMsg)
	if !ok {
		t.Fatal("refresh command is not a batch")
	}
	msg, ok := batch[0]().(dashboardLoadedMsg)
	if !ok {
		t.Fatal("refresh does not load the dashboard first")
	}
	return msg
}

func TestManualRefreshForcesAndReplacesAutomaticOne(t *testing.T) {
	var forces []bool
	m := Model{initialized: true, loader: func(force bool) dashboardLoadedMsg {
		forces = append(forces, force)
		name := "automatic"
		if force {
			name = "forced"
		}
		return dashboardLoadedMsg{rows: []usage.Row{{Name: name}}}
	}}
	updated, cmd := m.Update(autoRefreshTickMsg{})
	m = updated.(Model)
	automatic := runLoad(t, cmd)

	m, cmd = pressR(t, m)
	forced := runLoad(t, cmd)
	if len(forces) != 2 || forces[0] || !forces[1] {
		t.Fatalf("forced = %v, want only the manual refresh", forces)
	}
	if again, cmd := pressR(t, m); cmd != nil || !again.loading {
		t.Fatal("a second press started another forced refresh")
	}
	updated, _ = m.Update(automatic)
	if m = updated.(Model); !m.loading || len(m.rows) != 0 {
		t.Fatal("the replaced automatic refresh ended the manual one")
	}
	updated, _ = m.Update(forced)
	if m = updated.(Model); m.loading || m.forcing || len(m.rows) != 1 || m.rows[0].Name != "forced" {
		t.Fatalf("forced refresh was not applied: %+v", m.rows)
	}
}

func TestManualRefreshWorksFromEveryTabAndTheTabRow(t *testing.T) {
	for tab := range tuiTabCount {
		for _, focused := range []bool{false, true} {
			m := Model{initialized: true, tab: tab, tabRowFocused: focused}
			if m, cmd := pressR(t, m); cmd == nil || !m.forcing {
				t.Errorf("r did nothing on tab %d, tab row focused %v", tab, focused)
			}
		}
	}
}

func TestFailedManualRefreshRestoresResets(t *testing.T) {
	m := Model{
		initialized: true, tab: resetsTab,
		accounts:   []storage.Account{{ID: "one", Name: "One", Provider: providers.Codex}},
		resetCache: map[string]*codexapi.ResetCreditsPayload{"one": {AvailableCount: 2}},
	}
	m, _ = pressR(t, m)
	updated, _ := m.Update(dashboardLoadedMsg{err: errors.New("offline"), version: m.loadVersion})
	if m = updated.(Model); m.resetLoading || m.resetPayload == nil {
		t.Fatalf("resets stayed loading (%v) or lost their cache (%v)", m.resetLoading, m.resetPayload)
	}
}

func TestLoadFinishingDuringRenameDoesNotBlockRefresh(t *testing.T) {
	m := Model{initialized: true, loading: true, forcing: true, editingName: true}
	updated, _ := m.Update(dashboardLoadedMsg{})
	if m = updated.(Model); m.loading || m.forcing || !m.editingName {
		t.Fatal("refresh stayed blocked after a load finished during a rename")
	}
}

func TestRemoteForcedRefresh(t *testing.T) {
	until := time.Now().Add(4 * time.Minute)
	for name, test := range map[string]struct {
		oldServer bool
		notice    string
	}{
		"current server": {false, "Work is rate limited by its provider until " + until.Format("15:04:05")},
		"old server":     {true, "Update the usage server"},
	} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request struct {
					Params map[string]any `json:"params"`
				}
				_ = json.NewDecoder(r.Body).Decode(&request)
				_, force := request.Params["force"]
				w.Header().Set("X-Check-Usage-Server-ID", "server")
				response := usageapi.RPCResponse{JSONRPC: "2.0", ID: json.RawMessage("1")}
				if force && test.oldServer {
					response.Error = &usageapi.RPCError{Code: -32602, Message: "Invalid params", Data: `json: unknown field "force"`}
				} else {
					response.Result = []usageapi.UsageResult{{Account: usageapi.Account{ID: "one", Name: "Work", Provider: "claude"}, Cached: true, RateLimitedUntilMillis: until.UnixMilli()}}
				}
				_ = json.NewEncoder(w).Encode(response)
			}))
			defer server.Close()
			client, err := remote.New(remote.Config{URL: server.URL, Token: "token", ServerID: "server"}, server.Client())
			if err != nil {
				t.Fatal(err)
			}
			m := NewRemoteModel(filepath.Join(t.TempDir(), "client.json"), client)
			if msg := m.loader(false); msg.err != nil || msg.notice != "" {
				t.Fatalf("automatic refresh: notice %q, %v", msg.notice, msg.err)
			}
			m, cmd := pressR(t, m)
			msg := runLoad(t, cmd)
			updated, _ := m.Update(msg)
			m = updated.(Model)
			if msg.err != nil || len(m.rows) != 1 || !strings.Contains(m.notice, test.notice) {
				t.Fatalf("rows %d, notice %q, %v", len(m.rows), m.notice, msg.err)
			}
		})
	}
}

func TestRateLimitNotice(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.Local)
	limited := func(name string, wait time.Duration) usageapi.UsageResult {
		return usageapi.UsageResult{Account: usageapi.Account{Name: name}, RateLimitedUntilMillis: now.Add(wait).UnixMilli()}
	}
	held := usageapi.UsageResult{Account: usageapi.Account{Name: "Claude"}, Cached: true}
	for _, test := range []struct {
		results []usageapi.UsageResult
		want    string
	}{
		{[]usageapi.UsageResult{held}, ""},
		{[]usageapi.UsageResult{held, limited("Codex", 5*time.Minute)}, "Codex is rate limited by its provider until 12:05:00"},
		{[]usageapi.UsageResult{limited("Codex", 5*time.Minute), limited("Cursor", 2*time.Minute)}, "2 accounts are rate limited by their providers, the first until 12:02:00"},
	} {
		if got := rateLimitNotice(test.results, now); got != test.want {
			t.Errorf("notice = %q, want %q", got, test.want)
		}
	}
}
