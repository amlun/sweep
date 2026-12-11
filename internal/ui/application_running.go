package ui

import (
	"context"

	"github.com/amlun/sweep/internal/apps"
	"github.com/amlun/sweep/internal/scan"
	native "github.com/egoist/mygo/ui"
)

func (a *app) applicationRunningDot(c *native.Context, path string) {
	// Reserve the slot whether or not the app is running so names stay aligned.
	native.Box(c).Size(7, 7).Shrink(0).Children(func() {
		if a.appRunning[path] {
			native.Box(c).Size(7, 7).Radius(3.5).Background(a.palette.green)
		}
	})
}

func (a *app) stopApplicationRunning() {
	a.appRunningEpoch++
	if a.appRunningStop != nil {
		a.appRunningStop()
		a.appRunningStop = nil
	}
}

// Refresh only at navigation/data boundaries, never during row rendering.
// UI-owned state is copied before the worker starts and published through post.
func (a *app) refreshApplicationRunning() {
	a.stopApplicationRunning()
	if a.win == nil || a.page != page(scan.Applications) {
		return
	}
	var paths []string
	if a.uninstall != nil {
		for _, group := range a.uninstall.plan.Groups {
			paths = append(paths, group.Application.Path)
		}
	} else if d := a.pages[page(scan.Applications)]; d != nil {
		for _, entry := range d.result.Entries {
			paths = append(paths, entry.Path)
		}
	}
	if len(paths) == 0 {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.appRunningStop = cancel
	epoch := a.appRunningEpoch
	go func() {
		defer cancel()
		running := apps.RunningApplications(ctx, paths)
		a.post(func() {
			if epoch != a.appRunningEpoch {
				return
			}
			a.appRunning = running
			a.appRunningStop = nil
		})
	}()
}

func confirmedRunningApplications(ctx context.Context, paths []string, probe func(context.Context, string) (bool, error)) map[string]bool {
	running := make(map[string]bool)
	seen := make(map[string]bool, len(paths))
	for _, path := range paths {
		if ctx.Err() != nil {
			break
		}
		if path == "" || seen[path] {
			continue
		}
		seen[path] = true
		active, err := probe(ctx, path)
		if err == nil && active && ctx.Err() == nil {
			running[path] = true
		}
	}
	return running
}
