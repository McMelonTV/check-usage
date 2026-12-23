package cli

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestRefreshPeriodically(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var calls atomic.Int32
		go refreshPeriodically(ctx, time.Hour, func(context.Context) { calls.Add(1) })
		synctest.Wait()
		if got := calls.Load(); got != 1 {
			t.Fatalf("calls at start = %d, want 1", got)
		}
		time.Sleep(2*time.Hour + time.Minute)
		synctest.Wait()
		if got := calls.Load(); got != 3 {
			t.Fatalf("calls after two hours = %d, want 3", got)
		}
		cancel()
		time.Sleep(3 * time.Hour)
		synctest.Wait()
		if got := calls.Load(); got != 3 {
			t.Fatalf("calls after stopping = %d, want 3", got)
		}
	})
}

func TestRefreshPeriodicallyFinishesRunningRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var refreshErr error
		done := make(chan struct{})
		go func() {
			defer close(done)
			refreshPeriodically(ctx, time.Hour, func(ctx context.Context) {
				time.Sleep(time.Second)
				refreshErr = ctx.Err()
			})
		}()
		synctest.Wait()
		cancel()
		<-done
		if refreshErr != nil {
			t.Fatalf("stopping cancelled a running refresh: %v", refreshErr)
		}
	})
}
