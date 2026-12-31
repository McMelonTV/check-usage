package storage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSettingsUseSeparateFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accounts.json")
	settings := Settings{UsageDisplay: "remaining", BarFill: "right", BarOrder: "percent_bar_reset", ShowBar: new(true), ShowPercent: new(true), ShowReset: new(false), ColorTheme: "colorblind", AutoRefreshSeconds: 0, CompactMode: true, UsageLayout: LayoutTiles, LabTiles: true}
	if err := SaveSettings(path, settings); err != nil {
		t.Fatalf("saveSettings() error = %v", err)
	}
	loaded, err := LoadSettings(path)
	if err != nil {
		t.Fatalf("loadSettings() error = %v", err)
	}
	if loaded.UsageDisplay != "remaining" || loaded.BarFill != "right" || loaded.BarOrder != "percent_bar_reset" || !loaded.BarVisible() || !loaded.PercentVisible() || loaded.ResetVisible() || loaded.ColorTheme != "colorblind" || loaded.AutoRefreshSeconds != 0 || !loaded.CompactMode || loaded.UsageLayout != LayoutTiles || !loaded.LabTiles || loaded.LabCards {
		t.Fatalf("settings did not round-trip: %#v", loaded)
	}
	if settingsPath(path) == path || filepath.Base(settingsPath(path)) != "settings.json" {
		t.Fatalf("settings path = %q", settingsPath(path))
	}
}

func TestLabLayoutNeedsOptIn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accounts.json")
	for _, tt := range []struct {
		content, want string
	}{
		{`{}`, LayoutList},
		{`{"usage_layout":"tiles"}`, LayoutList},
		{`{"usage_layout":"tiles","lab_cards":true}`, LayoutList},
		{`{"usage_layout":"cards","lab_cards":true}`, LayoutCards},
		{`{"usage_layout":"unknown","lab_tiles":true}`, LayoutList},
	} {
		if err := os.WriteFile(settingsPath(path), []byte(tt.content), 0o600); err != nil {
			t.Fatal(err)
		}
		if settings, err := LoadSettings(path); err != nil || settings.UsageLayout != tt.want {
			t.Errorf("%s loads as %q, %v, want %q", tt.content, settings.UsageLayout, err, tt.want)
		}
	}
}

func TestAccountsFileDoesNotContainSettingsOrCache(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "accounts.json")
	store, err := parseAccounts([]byte(`{"accounts":[],"settings":{"usage_display":"remaining"},"usage_cache":{"one":{"fetched_at":123}}}`))
	if err != nil {
		t.Fatalf("parseAccounts() error = %v", err)
	}
	if err := SaveAccounts(path, store); err != nil {
		t.Fatalf("saveAccounts() error = %v", err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if strings.Contains(string(content), "settings") || strings.Contains(string(content), "usage_cache") {
		t.Fatalf("accounts file contains unrelated persistence data: %s", content)
	}
	settings, err := LoadSettings(path)
	if err != nil || settings.UsageDisplay != "used" {
		t.Fatalf("embedded settings were read: %#v, error = %v", settings, err)
	}
	if _, ok, err := LoadAccountCache("one"); err != nil || ok {
		t.Fatalf("embedded cache was read: ok = %v, error = %v", ok, err)
	}
}
