package remoteserver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/McMelonTV/check-usage/internal/nativecli"
	"github.com/McMelonTV/check-usage/internal/providers"
	"github.com/McMelonTV/check-usage/usageapi"
)

type nativeFetch = func(context.Context, string, nativecli.Config) (nativecli.Result, error)

func newQuotaHandler(t *testing.T, now func() time.Time, fetch nativeFetch) *Handler {
	t.Helper()
	dir := t.TempDir()
	service := usageapi.New(usageapi.Config{AccountsFile: filepath.Join(dir, "accounts.json"), CacheDir: filepath.Join(dir, "cache"), MinRefreshInterval: time.Minute, NativeFetch: fetch, Now: now})
	if _, err := service.SaveNativeAccount(usageapi.NativeAccount{Provider: providers.Codex, Name: "Work", Config: nativecli.Config{Driver: "codex"}}); err != nil {
		t.Fatal(err)
	}
	return &Handler{Config: Config{ServerID: "test", StateDir: filepath.Join(dir, "state")}, Service: service}
}

func readQuota(t *testing.T, handler *Handler, now time.Time, wait time.Duration) (quotaAccount, string) {
	t.Helper()
	response := httptest.NewRecorder()
	handler.serveQuota(response, httptest.NewRequest(http.MethodGet, "/v1/quota", nil), now, wait)
	var report quotaReport
	if err := json.Unmarshal(response.Body.Bytes(), &report); err != nil || report.Version != 1 || len(report.Accounts) != 1 {
		t.Fatalf("invalid report: %s", response.Body)
	}
	return report.Accounts[0], response.Body.String()
}

func percent(slot providers.MetricSlot, label, scope string, used float64) providers.Metric {
	reset := int64(1798056600)
	return providers.Metric{Kind: providers.Percentage, Slot: slot, Label: label, Scope: scope, Used: &used, ResetAt: &reset}
}

func TestQuotaReport(t *testing.T) {
	var reads atomic.Int32
	handler := newQuotaHandler(t, time.Now, func(context.Context, string, nativecli.Config) (nativecli.Result, error) {
		reads.Add(1)
		return nativecli.Result{Usage: providers.Usage{Metrics: []providers.Metric{
			percent(providers.SessionSlot, "SESSION", "", 25),
			percent(providers.WeeklySlot, "SPARK WEEKLY", "Spark", 40),
			percent(providers.MonthlySlot, "FABLE", "Fable weekly", 101),
			{Kind: providers.Percentage, Slot: providers.WeeklySlot, Label: "WEEKLY"},
			{Kind: providers.Text, Slot: providers.MonthlySlot, Label: "SPEND", Text: "$3"},
		}}}, nil
	})
	want := []quotaWindow{
		{ID: "session-0", Kind: "session", Label: "Session", UsedPercent: 25, ResetsAt: "2026-12-23T20:10:00Z"},
		{ID: "weekly-1", Kind: "weekly", Label: "Spark weekly", UsedPercent: 40, ResetsAt: "2026-12-23T20:10:00Z"},
		{ID: "monthly-2", Kind: "other", Label: "Fable weekly", UsedPercent: 100, ResetsAt: "2026-12-23T20:10:00Z"},
	}
	for range 2 {
		account, _ := readQuota(t, handler, time.Now(), time.Minute)
		if account.Label != "Work · Codex" || !reflect.DeepEqual(account.Windows, want) {
			t.Fatalf("unexpected account: %#v", account)
		}
	}
	if reads.Load() != 1 {
		t.Fatalf("provider was read %d times within the refresh interval", reads.Load())
	}
	if account, _ := readQuota(t, handler, time.Now().Add(time.Hour), time.Minute); account.Label != "Work · Codex (outdated)" || len(account.Windows) != 3 {
		t.Fatalf("old reading was not marked: %#v", account)
	}
}

func TestQuotaFailureIsVisibleWithoutDiagnostics(t *testing.T) {
	handler := newQuotaHandler(t, time.Now, func(context.Context, string, nativecli.Config) (nativecli.Result, error) {
		return nativecli.Result{}, errors.New("echoed credential-secret")
	})
	account, body := readQuota(t, handler, time.Now(), time.Minute)
	// T3 Code requires the windows array even when it is empty.
	if account.Label != "Work · Codex (unavailable)" || !strings.Contains(body, `"windows":[]`) || strings.Contains(body, "secret") {
		t.Fatalf("unexpected failure report: %s", body)
	}
}

func TestQuotaServesLastReadingDuringSlowRefresh(t *testing.T) {
	var reads atomic.Int32
	var clock atomic.Int64
	clock.Store(time.Now().Unix())
	release, finished := make(chan struct{}), make(chan error, 1)
	handler := newQuotaHandler(t, func() time.Time { return time.Unix(clock.Load(), 0) }, func(ctx context.Context, _ string, _ nativecli.Config) (nativecli.Result, error) {
		used := float64(10)
		if reads.Add(1) > 1 {
			<-release
			finished <- ctx.Err()
			used = 20
		}
		return nativecli.Result{Usage: providers.Usage{Metrics: []providers.Metric{percent(providers.SessionSlot, "SESSION", "", used)}}}, nil
	})
	readQuota(t, handler, time.Now(), time.Minute)
	clock.Add(24 * 60 * 60) // The next read is due.
	account, _ := readQuota(t, handler, time.Now(), 100*time.Millisecond)
	if len(account.Windows) != 1 || account.Windows[0].UsedPercent != 10 {
		t.Fatalf("last reading was not served: %#v", account)
	}
	close(release)
	select {
	case err := <-finished:
		if err != nil {
			t.Fatalf("refresh was cancelled with its request: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no refresh was started")
	}
	// The detached refresh still has to save its reading before cleanup.
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		results, err := handler.Service.Usage(t.Context(), "", false)
		if err == nil && len(results[0].Metrics) == 1 && *results[0].Metrics[0].Used == 20 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the slow reading was not cached")
		}
	}
}

func TestQuotaRequiresDeviceToken(t *testing.T) {
	handler := newQuotaHandler(t, time.Now, func(context.Context, string, nativecli.Config) (nativecli.Result, error) {
		return nativecli.Result{Usage: providers.Usage{Metrics: []providers.Metric{percent(providers.SessionSlot, "SESSION", "", 1)}}}, nil
	})
	device, err := ProvisionLocalDevice(handler.Config, "t3-code", false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		method, token string
		status        int
	}{{"GET", device.Token, 200}, {"GET", "wrong", 401}, {"POST", device.Token, 405}} {
		request := httptest.NewRequest(test.method, "/v1/quota", nil)
		request.Header.Set("Authorization", "Bearer "+test.token)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != test.status {
			t.Errorf("%s: got %d, want %d", test.method, response.Code, test.status)
		}
	}
}
