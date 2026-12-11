package ui

import (
	"context"
	"errors"
	"testing"

	"github.com/amlun/sweep/internal/scan"
)

func TestApplicationRunningOnlyConfirmed(t *testing.T) {
	calls := 0
	running := confirmedRunningApplications(context.Background(), []string{"active", "inactive", "unknown", "active", ""}, func(_ context.Context, path string) (bool, error) {
		calls++
		switch path {
		case "active":
			return true, nil
		case "unknown":
			return true, errors.New("probe failed")
		default:
			return false, nil
		}
	})
	if calls != 3 || len(running) != 1 || !running["active"] || running["inactive"] || running["unknown"] || running["unchecked"] {
		t.Fatalf("calls = %d, confirmed running = %v", calls, running)
	}
}

func TestApplicationRunningCanceledProbe(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	running := confirmedRunningApplications(ctx, []string{"first", "second"}, func(context.Context, string) (bool, error) {
		calls++
		cancel()
		return true, nil
	})
	if calls != 1 || len(running) != 0 {
		t.Fatalf("canceled probe: calls = %d, running = %v", calls, running)
	}
}

func TestApplicationRunningRefreshWithoutWindow(t *testing.T) {
	a := newApp(t.TempDir())
	a.page = page(scan.Applications)
	a.appRunning = map[string]bool{"old": true}
	a.refreshApplicationRunning()
	if a.appRunningStop != nil {
		t.Fatal("headless refresh should not start a worker")
	}
}
