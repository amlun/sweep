package ui

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/amlun/sweep/internal/i18n"
	"github.com/amlun/sweep/internal/scan"
	native "github.com/egoist/mygo/ui"
)

type spaceMeasurement struct {
	result scan.Result
	at     time.Time
	stale  bool
}

func (d *pageData) needsSpaceAnalysis() bool {
	return d.spaceDetailsMissing || d.result.Truncated && d.scope != d.scopeRoot
}

func (a *app) acceptSpaceResult(d *pageData, result scan.Result, at time.Time) bool {
	replaceRoot := a.spaceReplaceRoot
	a.spaceReplaceRoot = false
	// A finished refresh with unreadable items keeps the last complete result
	// once; repeating it means the items stay unreadable, so it is adopted
	// rather than showing removed content indefinitely.
	unreadableOnly := !result.Canceled && !result.Truncated && result.Skipped > 0
	repeated := unreadableOnly && a.spaceUnreadable == d.scopeRoot
	a.spaceUnreadable = ""
	keptMessage := func(at time.Time, label string) string {
		if unreadableOnly {
			return fmt.Sprintf("本次有 %d 项无法读取，保留 %s 的%s；再次刷新将采用新结果", result.Skipped, at.Format("15:04"), label)
		}
		return "本次扫描未完成，保留 " + at.Format("15:04") + " 的" + label
	}
	if a.spaceSnapshot != nil && a.spaceSnapshot.result.Space != nil && a.spaceSnapshot.result.Space.Root() == d.scopeRoot {
		// A canceled or truncated attempt has no replacement hierarchy. Restore
		// the previous snapshot even when it recorded unreadable children.
		// An explicit new root waits for success before replacing that snapshot.
		failed := result.Space == nil && (result.Canceled || result.Truncated)
		keepComplete := !replaceRoot && !repeated && (result.Canceled || result.Truncated || result.Skipped > 0) && !a.spaceSnapshot.result.Truncated && a.spaceSnapshot.result.Skipped == 0
		if failed || keepComplete {
			a.applySpaceSnapshot(d, true)
			label := "上次结果"
			if a.spaceSnapshot.result.Skipped == 0 && !a.spaceSnapshot.result.Truncated {
				label = "完整结果"
			}
			a.message = keptMessage(a.spaceSnapshot.at, label)
			if unreadableOnly {
				a.spaceUnreadable = d.scopeRoot
			}
			if len(result.Warnings) > 0 {
				a.message += " · " + result.Warnings[0]
			}
			return true
		}
		if result.Space == nil && !replaceRoot {
			// The start directory itself could not be read, so the retained
			// hierarchy no longer describes anything navigation may show.
			a.spaceSnapshot = nil
			clear(a.spaceCache)
		}
	}
	if result.Space != nil {
		// Retain exactly one hierarchy. Directory projections do not hold it,
		// so navigation cannot multiply the snapshot's memory footprint.
		a.spaceSnapshot = &spaceMeasurement{result: result, at: at}
		clear(a.spaceCache)
		d.stale = false
		a.applySpaceSnapshot(d, false)
		return true
	}
	if (result.Canceled || result.Truncated || result.Skipped > 0) && !repeated {
		if old, ok := a.spaceCache[d.scope]; ok {
			d.result = old.result
			d.scanned = true
			d.stale = d.stale || old.stale
			d.cached = true
			d.scannedAt = old.at
			d.selected = make([]bool, len(d.result.Entries))
			d.recount()
			d.filter()
			a.message = keptMessage(old.at, "完整结果")
			if unreadableOnly {
				a.spaceUnreadable = d.scopeRoot
			}
			if len(result.Warnings) > 0 {
				a.message += " · " + result.Warnings[0]
			}
			return true
		}
		return false
	}
	delete(a.spaceCache, d.scope)
	// Only complete measurements may later be restored as "完整结果".
	if len(result.Entries) > 20000 || result.Skipped > 0 || result.Truncated || result.Canceled {
		return false
	}
	count := len(result.Entries)
	for _, item := range a.spaceCache {
		count += len(item.result.Entries)
	}
	for len(a.spaceCache) >= 16 || count > 20000 && len(a.spaceCache) > 0 {
		oldest := ""
		var stamp time.Time
		for path, item := range a.spaceCache {
			if oldest == "" || item.at.Before(stamp) {
				oldest = path
				stamp = item.at
			}
		}
		count -= len(a.spaceCache[oldest].result.Entries)
		delete(a.spaceCache, oldest)
	}
	a.spaceCache[d.scope] = spaceMeasurement{result: result, at: at}
	return false
}

func (a *app) applySpaceSnapshot(d *pageData, cached bool) {
	snapshot := a.spaceSnapshot
	result, ok := snapshot.result.Space.Directory(d.scope)
	if !ok {
		// Refresh may have removed the selected directory. Show the new root
		// rather than mixing an old child view with refreshed parent totals.
		d.scope = snapshot.result.Space.Root()
		result, _ = snapshot.result.Space.Directory(d.scope)
	}
	d.scopeRoot = snapshot.result.Space.Root()
	d.result, d.scannedAt = result, snapshot.at
	// Invalidation belongs to the measurement, even if choosing a scope has
	// replaced the page that originally displayed it.
	d.stale = d.stale || snapshot.stale
	d.scanned, d.cached, d.spaceDetailsMissing = true, cached, false
	d.selected = make([]bool, len(result.Entries))
	d.recount()
	d.filter()
}

func (a *app) openSpace(path string) {
	if a.busy || a.choosingDirectory || !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return
	}
	d := a.pages[page(scan.Space)]
	if d.scope == scan.KnownLocationsScope {
		for _, e := range d.result.Entries {
			if e.Path == path && e.Directory {
				a.pages[page(scan.Space)] = &pageData{scope: path, scopeRoot: path}
				a.start(page(scan.Space))
				return
			}
		}
		return
	}
	if path != d.scopeRoot && !strings.HasPrefix(path, d.scopeRoot+string(filepath.Separator)) {
		return
	}
	stale := d.stale
	if a.spaceSnapshot != nil && a.spaceSnapshot.result.Space.Root() == d.scopeRoot {
		if result, ok := a.spaceSnapshot.result.Space.Directory(path); ok {
			stale = stale || a.spaceSnapshot.stale
			a.pages[page(scan.Space)] = &pageData{scope: path, scopeRoot: d.scopeRoot, result: result, scanned: true,
				cached: true, scannedAt: a.spaceSnapshot.at, stale: stale, selected: make([]bool, len(result.Entries))}
			a.pages[page(scan.Space)].filter()
			a.message = ""
			return
		}
	}
	a.pages[page(scan.Space)] = &pageData{scope: path, scopeRoot: d.scopeRoot, stale: stale}
	d = a.pages[page(scan.Space)]
	if old, ok := a.spaceCache[path]; ok {
		d.result = old.result
		d.scanned = true
		d.stale = stale || old.stale
		d.cached = true
		d.scannedAt = old.at
		d.selected = make([]bool, len(old.result.Entries))
		d.filter()
		a.message = ""
		return
	}
	// No retained snapshot or cache: analyze this directory instead of waiting
	// for another click. Existing details above return without a new scan.
	d.scanned, d.spaceDetailsMissing = true, true
	a.message = ""
	a.start(page(scan.Space))
}

func (a *app) spaceShortcuts(c *native.Context) {
	native.Row(c).FillWidth().Gap(8).Children(func() {
		if native.Button(c, i18n.T("common_large_items")).FontSize(11).Disabled(a.busy).Clicked() {
			a.pages[page(scan.Space)] = &pageData{scope: scan.KnownLocationsScope, scopeRoot: scan.KnownLocationsScope}
			a.start(page(scan.Space))
		}
		for _, item := range []struct{ label, path string }{{"个人目录", a.home}, {"应用程序", "/Applications"}, {"用户资源库", filepath.Join(a.home, "Library")}} {
			if native.Button(c, i18n.Text(item.label)).FontSize(11).Disabled(a.busy).Clicked() {
				a.pages[page(scan.Space)] = &pageData{scope: item.path, scopeRoot: item.path}
				a.start(page(scan.Space))
			}
		}
	})
}
