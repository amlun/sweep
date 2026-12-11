package apps

import (
	"context"
	"errors"
	"testing"
)

func TestRunningApplicationsSharesSnapshotAndBoundaries(t *testing.T) {
	paths := []string{"/Applications/Editor.app", "/Applications/Other.app", "/Applications/Editor.appx", "", "/Applications/Editor.app"}
	calls := 0
	running := runningApplications(context.Background(), paths, func(context.Context) (string, error) {
		calls++
		return " /Applications/Editor.app/Contents/MacOS/Editor\n/Applications/Other.appx/Contents/MacOS/Other", nil
	})
	if calls != 1 || len(running) != 1 || !running[paths[0]] {
		t.Fatalf("%d %v", calls, running)
	}
}

func TestRunningApplicationsFailureAndCancellation(t *testing.T) {
	for _, canceled := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		running := runningApplications(ctx, []string{"/A.app"}, func(context.Context) (string, error) {
			if canceled {
				cancel()
				return "/A.app/Contents/MacOS/A", nil
			}
			return "/A.app/Contents/MacOS/A", errors.New("ps failed")
		})
		cancel()
		if len(running) != 0 {
			t.Fatal(running)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	runningApplications(ctx, []string{"/A.app"}, func(context.Context) (string, error) { t.Fatal("queried after cancellation"); return "", nil })
}
