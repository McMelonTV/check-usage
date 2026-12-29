package providers

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// vercelCreditsURL reports the AI Gateway credits balance and, when the team
// has one, the Vercel Token Pass allowance and its 5-hour window.
const vercelCreditsURL = "https://ai-gateway.vercel.sh/v1/credits"

type vercelCreditsResponse struct {
	TokenPass *vercelTokenPass `json:"token_pass"`
}

type vercelTokenPass struct {
	// Granted is not in the original REST reference sample, but live responses
	// include the monthly pass grant in the same decimal string format.
	Granted   *string         `json:"granted"`
	Remaining *string         `json:"remaining"`
	ResetsAt  *string         `json:"resets_at"`
	Window    *vercelTPWindow `json:"window"`
}

type vercelTPWindow struct {
	Limit     *string `json:"limit"`
	Used      *string `json:"used"`
	StartedAt *string `json:"started_at"`
	ResetsAt  *string `json:"resets_at"`
}

// fetchVercelTokenPass reads a team's Token Pass allowance from its AI Gateway
// API key. Token Pass reports a fixed 5-hour window (20% of the monthly grant)
// plus the monthly allowance; Token Pass Plus has no 5-hour window.
func fetchVercelTokenPass(ctx context.Context, client *http.Client, key, userAgent string) (Usage, error) {
	request, err := providerRequest(ctx, vercelCreditsURL, key, userAgent)
	if err != nil {
		return Usage{}, err
	}
	var payload vercelCreditsResponse
	if err := doJSON(client, request, "Vercel Token Pass credits request", &payload); err != nil {
		return Usage{}, err
	}
	if payload.TokenPass == nil {
		return Usage{}, fmt.Errorf("Vercel account has no active Token Pass")
	}
	pass := payload.TokenPass
	remaining, hasRemaining, err := vercelDecimal(pass.Remaining, "remaining credit")
	if err != nil {
		return Usage{}, err
	}
	if !hasRemaining {
		return Usage{}, fmt.Errorf("Vercel Token Pass remaining credit is unavailable")
	}
	granted, hasGranted, err := vercelDecimal(pass.Granted, "monthly grant")
	if err != nil {
		return Usage{}, err
	}
	if hasGranted && granted <= 0 {
		return Usage{}, fmt.Errorf("Vercel Token Pass monthly grant must be positive")
	}
	monthlyReset, err := vercelResetTime(pass.ResetsAt, "monthly reset time")
	if err != nil {
		return Usage{}, err
	}

	usage := Usage{Plan: "Token Pass"}
	var windowLimit float64
	hasWindowLimit := false
	if pass.Window != nil {
		limit, hasLimit, err := vercelDecimal(pass.Window.Limit, "5-hour window limit")
		if err != nil {
			return Usage{}, err
		}
		if !hasLimit || limit <= 0 {
			return Usage{}, fmt.Errorf("Vercel Token Pass 5-hour window limit is missing or invalid")
		}
		used, hasUsed, err := vercelDecimal(pass.Window.Used, "5-hour window usage")
		if err != nil {
			return Usage{}, err
		}
		if !hasUsed {
			return Usage{}, fmt.Errorf("Vercel Token Pass 5-hour window usage is missing")
		}
		reset, err := vercelResetTime(pass.Window.ResetsAt, "5-hour window reset time")
		if err != nil {
			return Usage{}, err
		}
		percent := clampPercent(used / limit * 100)
		session := Metric{Kind: Percentage, Slot: SessionSlot, Label: "SESSION", Used: &percent, ResetAt: reset}
		usage.Metrics = append(usage.Metrics, session)
		windowLimit, hasWindowLimit = limit, true
	} else if hasGranted {
		// Live Token Pass always includes a window object (idle windows have
		// zero usage and a null reset); a null window with a grant is Plus.
		usage.Plan = "Token Pass Plus"
	}

	monthlyLimit := 0.0
	if hasGranted {
		monthlyLimit = granted
	} else if hasWindowLimit {
		// The documented REST sample omitted granted. The 5-hour window is
		// always 20% of the monthly grant, so derive it when needed.
		monthlyLimit = windowLimit * 5
	}
	if monthlyLimit > 0 {
		percent := clampPercent((monthlyLimit - remaining) / monthlyLimit * 100)
		monthly := Metric{Kind: Percentage, Slot: MonthlySlot, Label: "MONTHLY", Used: &percent, ResetAt: monthlyReset}
		usage.Metrics = append(usage.Metrics, monthly)
	} else if pass.Remaining != nil {
		usage.Metrics = append(usage.Metrics, Metric{
			Kind: Text, Slot: MonthlySlot, Label: "MONTHLY",
			Text: "$" + strings.TrimSpace(*pass.Remaining) + " remaining",
		})
	}
	return usage, nil
}

func vercelDecimal(value *string, name string) (float64, bool, error) {
	if value == nil || strings.TrimSpace(*value) == "" {
		return 0, false, nil
	}
	text := strings.TrimSpace(*value)
	parsed, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
		return 0, false, fmt.Errorf("parse Vercel Token Pass %s %q", name, text)
	}
	return parsed, true, nil
}

func vercelResetTime(value *string, name string) (*int64, error) {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil, nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(*value))
	if err != nil {
		return nil, fmt.Errorf("parse Vercel Token Pass %s: %w", name, err)
	}
	unix := parsed.Unix()
	return &unix, nil
}
