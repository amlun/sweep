package ui

import (
	"context"
	"time"

	"github.com/amlun/sweep/internal/apps"
	"github.com/amlun/sweep/internal/scan"
	"github.com/amlun/sweep/internal/startup"
)

func (a *app) stopStartup() {
	if a.startupStop != nil {
		a.startupStop()
		a.startupStop = nil
	}
	a.startupEpoch++
}
func (a *app) refreshStartup() {
	a.stopStartup()
	a.startupItems = nil
	paths := make([]string, 0, len(a.pages[page(scan.Startup)].result.Entries))
	for _, e := range a.pages[page(scan.Startup)].result.Entries {
		paths = append(paths, e.Path)
	}
	if len(paths) == 0 {
		return
	}
	epoch, home := a.startupEpoch, a.home
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	a.startupStop = cancel
	go func() {
		defer cancel()
		index := apps.StartupIconIndex(ctx, home)
		items := startup.Inspect(ctx, home, paths, index)
		a.post(func() {
			if epoch == a.startupEpoch {
				a.startupItems = items
			}
		})
	}()
}
func (a *app) toggleStartup(path string, on bool) {
	item, ok := a.startupItems[path]
	if !ok || !item.Known || !item.Mutable || a.startupPending || a.busy || a.choosingDirectory {
		return
	}
	a.startupPending = true
	epoch, home := a.startupEpoch, a.home
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	// One mutation at a time; cancel outstanding work on close or before rescan.
	a.startupStop = cancel
	go func() {
		defer cancel()
		err := startup.Set(ctx, home, path, item.Label, on)
		fresh := startup.Inspect(ctx, home, []string{path}, nil)[path]
		fresh.AppPath = item.AppPath
		a.post(func() {
			a.startupPending = false
			if epoch != a.startupEpoch {
				return
			}
			a.startupItems[path] = fresh
			if err != nil {
				a.message = "启动项更改失败：" + err.Error()
			}
		})
	}()
}
