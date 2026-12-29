package remote

import (
	"testing"

	"github.com/McMelonTV/check-usage/internal/providers"
	"github.com/McMelonTV/check-usage/usageapi"
)

func TestRowsGroupByProviderThenAccountName(t *testing.T) {
	results := []usageapi.UsageResult{
		{Account: usageapi.Account{ID: "claude-b", Name: "Claude B", Provider: providers.Claude}},
		{Account: usageapi.Account{ID: "codex-team", Name: "Codex Team", Provider: providers.Codex}},
		{Account: usageapi.Account{ID: "claude-a", Name: "Claude A", Provider: providers.Claude}},
		{Account: usageapi.Account{ID: "antigravity", Name: "Antigravity", Provider: providers.Antigravity}},
		{Account: usageapi.Account{ID: "codex-plus", Name: "Codex Plus", Provider: providers.Codex}},
		{Account: usageapi.Account{ID: "vercel", Name: "Vercel", Provider: providers.Vercel}},
	}
	rows, accounts := Rows(results)
	want := []string{"Antigravity", "Claude A", "Claude B", "Codex Plus", "Codex Team", "Vercel"}
	for i, name := range want {
		if rows[i].Name != name || accounts[i].Name != name {
			t.Fatalf("entry %d = row %q account %q, want %q", i, rows[i].Name, accounts[i].Name, name)
		}
	}
}
