// Package ui implements Sweep entirely with mygo native views.
package ui

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/amlun/sweep/internal/apps"
	"github.com/amlun/sweep/internal/i18n"
	"github.com/amlun/sweep/internal/journal"
	"github.com/amlun/sweep/internal/rules"
	"github.com/amlun/sweep/internal/scan"
	"github.com/amlun/sweep/internal/settings"
	"github.com/amlun/sweep/internal/startup"
	"github.com/amlun/sweep/internal/system"
	"github.com/egoist/mygo"
	native "github.com/egoist/mygo/ui"
)

type page string

const (
	homePage     page = "home"
	settingsPage page = "settings"
	statusPage   page = "status"
)

type destination struct {
	id                         page
	title, description, symbol string
}

var destinations = []destination{
	{homePage, "概览", "", "overview"},
	{page(scan.Smart), "日常清理", "", "smart-clean"},
	{page(scan.Deep), "空间整理", "", "deep-clean"},
	{page(scan.AI), "AI 与开发", "", "code"},
	{page(scan.Applications), "应用管理", "", "apps"},
	{page(scan.Large), "大型文件", "", "large"},
	{page(scan.Old), "陈旧文件", "", "clock"},
	{page(scan.Duplicates), "重复文件", "", "copy"},
	{page(scan.Space), "空间分析", "", "space"},
	{page(scan.Trash), "废纸篓", "", "trash"},
	{page(scan.Startup), "启动项目", "", "launch"},
	{statusPage, "状态监控", "", "activity"},
	{settingsPage, "设置", "", "settings"},
}

type pageData struct {
	scope, query, category string
	result                 scan.Result
	scanned, stale         bool
	visible                []int
	selected               []bool
	count                  int
	bytes                  int64
	selectable             int
	hiddenSelected         int
	list                   native.ListState
	startupRows            []startupRow
	cached                 bool
	scannedAt              time.Time
	scopeRoot              string
	cleanup                cleanupReview
	space                  spaceReview
	ai                     aiReview
	spaceDetailsMissing    bool
	searchSource           *scan.Entry
	searchText             []string
}

func (d *pageData) needsRescan() bool {
	return d.result.Canceled || d.stale
}

type app struct {
	startupItems      map[string]startup.Item
	startupStop       context.CancelFunc
	startupEpoch      uint64
	startupPending    bool
	win               *mygo.Window
	home, configPath  string
	config            settings.Config
	page              page
	pages             map[page]*pageData
	busy              bool
	choosingDirectory bool
	confirmation      *confirmationPanel
	retention         *retentionPrompt
	// recycleItems is an execution boundary for synthetic confirmation tests.
	recycleItems func(context.Context, []scan.Entry) scan.RecycleReport
	// directoryDialog is nil in the app; tests can hold the native picker open.
	directoryDialog func(mygo.OpenDialogOptions, func([]string, error))
	// saveDialog is nil in the app; tests can hold the feedback export panel open.
	saveDialog       func(mygo.SaveDialogOptions, func(string, error))
	cancel           context.CancelFunc
	progress         scan.Progress
	message          string
	disk             system.Disk
	diskError        string
	diskLogged       string
	palette          palette
	theme            *native.Theme
	themeDark        bool
	themeVibrant     bool
	themePreferences native.Preferences
	appCachePath     string
	appLoading       bool
	appChanged       bool
	appRunning       map[string]bool
	appRunningEpoch  uint64
	appRunningStop   context.CancelFunc
	iconCache        map[string]*appIcon
	iconQueue        chan iconJob
	iconClock        uint64
	iconStop         context.CancelFunc
	uninstall        *uninstallState
	operation        *operationReview
	spaceCache       map[string]spaceMeasurement
	spaceSnapshot    *spaceMeasurement
	spaceReplaceRoot bool
	// spaceUnreadable is the scope whose last finished refresh was set aside
	// only for unreadable items; a second such refresh is adopted.
	spaceUnreadable  string
	monitor          system.Status
	monitorHistory   monitorTimeline
	monitorProcesses native.ListState
	monitorPaused    bool
	monitorStop      context.CancelFunc
	monitorEpoch     uint64
	monitorVisible   bool
	monitorLogged    string
	logs             *journal.Logger
	version          string
	protectedList    native.ListState
	projectList      native.ListState
	settingsJump     string
	settingsGroupRow int
	aiStorageTool    string
	configProblem    string
	ruleSnapshot     rules.Snapshot
	ruleStore        *rules.Store
	ruleURL          string
	ruleLoading      bool
	ruleProblem      string
	ruleCandidate    *rules.Update
	software         softwareUpdateState
}

func newApp(home string) *app {
	a := &app{home: home, page: homePage, config: settings.Defaults(), pages: make(map[page]*pageData), iconCache: make(map[string]*appIcon), iconQueue: make(chan iconJob, 32), spaceCache: make(map[string]spaceMeasurement)}
	for _, d := range destinations {
		a.pages[d.id] = &pageData{scope: filepath.Join(home, "Downloads")}
	}
	a.pages[page(scan.Space)].scope = home
	a.pages[page(scan.Space)].scopeRoot = home
	a.pages[page(scan.AI)].ai.enabled = true
	a.ruleSnapshot.Set, _ = rules.Builtin()
	a.ruleSnapshot.Summary = "随应用提供的内置规则"
	return a
}

// Run opens the native desktop window and exits when it is closed.
func Run() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	a := newApp(home)
	a.openLogs()
	a.version = mygo.App.Version()
	a.configPath, err = settings.Path()
	if err != nil {
		a.logError("settings.path", err)
		return err
	}
	a.config, err = settings.Load(a.configPath)
	if err != nil {
		a.configProblem = err.Error()
	}
	mygo.App.SetLanguages(appLanguages()...)
	mygo.App.SetName("Sweep")
	i18n.SyncFromLocale(mygo.App.Locale())
	a.noteStartup()
	mygo.Theme.SetSource(mygo.ThemeSource(a.config.Appearance))
	if !mygo.App.RequestSingleInstanceLock() {
		return nil
	}
	mygo.App.WhenReady(func() {
		a.win = mygo.NewWindow(mygo.WindowOptions{
			Title: "Sweep", Width: 1120, Height: 760, MinWidth: 960, MinHeight: 680,
			TitleBarStyle: mygo.TitleBarHidden, TitleBarHeight: 48,
			TrafficLightPosition: &mygo.Point{X: 20, Y: 18},
			Vibrancy:             mygo.VibrancyGlass,
			BackgroundColor:      "light-dark(#f1f4f8, #171e29)",
			Content:              native.View(a.view),
		})
		mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
			{Role: mygo.RoleAppMenu}, {Role: mygo.RoleEditMenu}, {Role: mygo.RoleWindowMenu},
		}))
		iconContext, stopIcons := context.WithCancel(context.Background())
		a.iconStop = stopIcons
		go a.loadIcons(iconContext)
		a.win.OnClose(func(*mygo.CloseEvent) {
			a.stopApplicationRunning()
			a.stopSoftwareUpdates()
			a.stopStartup()
			a.stopMonitor()
			if a.cancel != nil {
				a.cancel()
			}
			stopIcons()
		})
		a.monitorVisible = true
		a.win.OnHide(func() { a.monitorVisible = false; a.stopMonitor() })
		a.win.OnMinimize(func() { a.monitorVisible = false; a.stopMonitor() })
		a.win.OnShow(func() { a.monitorVisible = !a.win.IsMinimized(); a.syncMonitor() })
		a.win.OnRestore(func() { a.monitorVisible = a.win.IsVisible(); a.syncMonitor() })
		a.refreshDisk()
		a.loadApplicationIndex()
		a.loadRuleStore()
		a.startSoftwareUpdates()
	})
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		a.stopApplicationRunning()
		a.stopSoftwareUpdates()
		a.stopStartup()
		a.stopMonitor()
		if a.cancel != nil {
			a.cancel()
		}
		if a.iconStop != nil {
			a.iconStop()
		}
	})
	mygo.App.OnSecondInstance(func([]string, string) {
		if a.win != nil {
			a.win.Show()
			a.win.Focus()
		}
	})
	return mygo.App.Run()
}

func (a *app) post(fn func()) {
	if a.win != nil {
		a.win.Update(func() { fn(); a.win.Invalidate() })
	}
}

func (a *app) refreshDisk() {
	go func() {
		d, err := system.DiskAt(a.home)
		a.post(func() {
			a.disk = d
			a.diskError = ""
			if err != nil {
				a.diskError = err.Error()
				if a.diskError != a.diskLogged {
					a.diskLogged = a.diskError
					a.logError("disk.info", err)
				}
			} else {
				a.diskLogged = ""
			}
		})
	}()
}

func (a *app) navigate(p page) {
	if a.busy || a.choosingDirectory || a.uninstall != nil {
		return
	}
	a.page = p
	if p == page(scan.Applications) {
		a.refreshApplicationRunning()
	} else {
		a.stopApplicationRunning()
	}
	if a.operation != nil {
		a.operation.open = false
	}
	a.message = ""
	a.syncMonitor()
}

func (a *app) start(p page) {
	if a.startupPending || a.busy || a.choosingDirectory || a.ruleLoading || p == page(scan.Applications) && a.appLoading {
		return
	}
	a.page = p
	if p == page(scan.Startup) {
		a.stopStartup()
		a.startupItems = nil
	}
	a.syncMonitor()
	data := a.pages[p]
	a.busy = true
	a.message = ""
	a.progress = scan.Progress{Phase: "准备扫描"}
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	o := a.scanOptions(p, data)
	if p == page(scan.Deep) {
		home := a.home
		o.InstalledBundleIDs = func(ctx context.Context) (map[string]struct{}, error) { return apps.InstalledBundleIDs(ctx, home) }
	}
	if p == page(scan.Space) {
		scope := data.scopeRoot
		a.spaceReplaceRoot = false
		if scope == "" || data.needsSpaceAnalysis() {
			if scope != "" && data.scope != scope {
				a.spaceReplaceRoot = true
			}
			scope = data.scope
		}
		o.Scope = scope // Refresh one consistent root; commit it only after success.
	}
	a.logScanStart(p, o.Scope)
	go func() {
		defer cancel()
		result := scan.Run(ctx, o, func(progress scan.Progress) { a.post(func() { a.progress = progress }) })
		var cacheErr error
		at := time.Now()
		if p == page(scan.Applications) && !result.Canceled {
			apps.Enrich(ctx, result.Entries)
			if ctx.Err() != nil {
				result.Canceled = true
			} else if a.appCachePath != "" && result.Skipped == 0 && !result.Truncated {
				cacheErr = apps.SaveIndex(a.appCachePath, result.Entries, at)
			}
		}
		a.post(func() {
			a.logScan(p, o.Scope, result)
			if cacheErr != nil {
				a.logAppsIndex("save", cacheErr)
			}
			if p == page(scan.Space) && a.acceptSpaceResult(data, result, at) {
				a.busy = false
				a.cancel = nil
				return
			}
			if p == page(scan.Applications) && result.Canceled && data.scanned {
				a.busy = false
				a.cancel = nil
				a.message = "刷新已取消，保留上次结果"
				return
			}
			data.result = result
			data.scanned = true
			data.stale = false
			data.cached = false
			data.scannedAt = at
			data.selected = make([]bool, len(result.Entries))
			data.count = 0
			data.bytes = 0
			data.filter()
			if p == page(scan.Startup) {
				a.refreshStartup()
			}
			a.busy = false
			a.cancel = nil
			a.message = fmt.Sprintf("扫描用时 %.1f 秒 · 检查 %d 个文件", result.Duration.Seconds(), result.Visited)
			if p == page(scan.Applications) {
				a.refreshApplicationRunning()
				a.appChanged = false
				if cacheErr != nil {
					a.message += " · 缓存保存失败：" + cacheErr.Error()
				}
			}
		})
	}()
}

// chooseDirectory keeps the picker separate from scan/cleanup activity. Completion
// runs on the UI thread, releasing the guard before starting the chosen action.
func (a *app) chooseDirectory(options mygo.OpenDialogOptions, chosen func(string)) {
	if a.busy || a.choosingDirectory || a.ruleLoading || a.uninstall != nil {
		return
	}
	a.choosingDirectory = true
	options.Parent = a.win
	complete := func(paths []string, err error) {
		a.choosingDirectory = false
		if err != nil {
			a.message = "无法选择目录：" + err.Error()
			a.logError("directory.choose", err)
			return
		}
		if len(paths) > 0 {
			chosen(filepath.Clean(paths[0]))
		}
	}
	if a.directoryDialog != nil {
		a.directoryDialog(options, complete)
		return
	}
	go func() {
		paths, err := mygo.Dialog.Open(options)
		a.post(func() { complete(paths, err) })
	}()
}

func (a *app) chooseScope() {
	p := a.page
	a.chooseDirectory(mygo.OpenDialogOptions{Title: i18n.T("choose_scan_folder"), DefaultPath: a.pages[p].scope, Directory: true}, func(path string) {
		a.pages[p] = &pageData{scope: path, scopeRoot: path}
		a.start(p)
	})
}

func (d *pageData) filter() {
	d.visible = d.visible[:0]
	d.selectable = 0
	d.hiddenSelected = d.count
	query := strings.ToLower(strings.TrimSpace(d.query))
	var source *scan.Entry
	if len(d.result.Entries) > 0 {
		source = &d.result.Entries[0]
	}
	if source != d.searchSource || len(d.searchText) != len(d.result.Entries) {
		d.searchSource = source
		d.searchText = nil
	}
	if query != "" && d.searchText == nil {
		d.searchText = make([]string, len(d.result.Entries))
		for i, e := range d.result.Entries {
			d.searchText[i] = strings.ToLower(e.Name + " " + e.Path + " " + e.Category + " " + e.BundleID + " " + aiSearchText(e))
		}
	}
	for i := range d.result.Entries {
		e := &d.result.Entries[i]
		if d.ai.enabled && !d.aiMatches(*e) {
			continue
		}
		if d.category != "" && e.Category != d.category {
			continue
		}
		if query != "" && !strings.Contains(d.searchText[i], query) {
			continue
		}
		d.visible = append(d.visible, i)
		if e.Removable || e.PolicyKept() || e.ConfirmedHold() {
			d.selectable++
		}
		if i < len(d.selected) && d.selected[i] {
			d.hiddenSelected--
		}
	}
	d.list = native.ListState{}
	d.startupRows = nil
	d.cleanup.dirty = true
	d.space.dirty = true
	d.ai.dirty = true
}

func (d *pageData) recount() {
	d.cleanup.selectionDirty = true
	d.ai.selectionDirty = true
	d.count = 0
	d.bytes = 0
	for i, on := range d.selected {
		if on {
			d.count++
			d.bytes += d.result.Entries[i].Size
		}
	}
	d.hiddenSelected = d.count
	for _, i := range d.visible {
		if i < len(d.selected) && d.selected[i] {
			d.hiddenSelected--
		}
	}
}

func (a *app) recycle() {
	if a.configProblem != "" {
		a.message = "设置读取失败，清理已暂停"
		return
	}
	if a.page == page(scan.Applications) {
		a.prepareUninstall()
		return
	}
	if a.page == page(scan.Trash) {
		a.emptyTrash(false)
		return
	}
	d := a.pages[a.page]
	if a.busy || a.choosingDirectory || d.count == 0 || d.needsRescan() {
		return
	}
	entries := make([]scan.Entry, 0, d.count)
	for i, on := range d.selected {
		if on {
			e := d.result.Entries[i]
			if a.page == page(scan.AI) && !aiCanRecycle(e) {
				continue
			}
			if scan.IsProtected(e.Path, a.config.ProtectedPaths) {
				continue
			}
			entries = append(entries, e)
		}
	}
	if len(entries) == 0 {
		a.message = "所选路径已受保护"
		return
	}
	a.confirmRecycle(d, entries, false)
}

func (a *app) confirmRecycle(d *pageData, entries []scan.Entry, single bool) {
	page := a.page
	options := recycleConfirmation(entries)
	a.openConfirmation(options, "等待清理确认", func(ctx context.Context) {
		a.logRecycleStart(page, entries)
		a.post(func() { a.progress = scan.Progress{Phase: "移入废纸篓"} })
		recycle := a.recycleItems
		if recycle == nil {
			recycle = func(ctx context.Context, items []scan.Entry) scan.RecycleReport {
				return scan.Recycle(ctx, items, mygo.Shell.TrashItem)
			}
		}
		report := recycle(ctx, entries)
		a.post(func() {
			a.busy = false
			a.cancel = nil
			a.recycledSelection(d, report, entries, single)
			a.refreshDisk()
		})
	})
}

// recycled refreshes the page in place: moved entries disappear, and the rest
// keep their snapshots because Recycle re-validates each one before moving it.
// Other pages may list the same paths, so they need a new scan.
func (a *app) recycled(d *pageData, report scan.RecycleReport) {
	var reviewed []scan.Entry
	for i, selected := range d.selected {
		if selected && i < len(d.result.Entries) && (a.page != page(scan.AI) || aiCanRecycle(d.result.Entries[i])) && !scan.IsProtected(d.result.Entries[i].Path, a.config.ProtectedPaths) {
			reviewed = append(reviewed, d.result.Entries[i])
		}
	}
	a.recycledSelection(d, report, reviewed, false)
}

func (a *app) recycledSelection(d *pageData, report scan.RecycleReport, reviewed []scan.Entry, single bool) {
	a.logRecycle(a.page, report)
	a.operation = newOperationReview(a.page, "清理结果", "已回收", operationTargets(reviewed), report.Removed, report.Failed, report.Canceled)
	d.dropEntries(report.Removed)
	for id, data := range a.pages {
		if data != d && id != page(scan.Applications) {
			if single && len(report.Removed) > 0 {
				data.deselectRemoved(report.Removed)
			}
			a.invalidatePage(id, single)
		}
	}
	// Vanished or changed snapshots cannot be retried from this list; align the
	// page state with the "重新扫描" outcome so cleanup stays disabled.
	if cleanupNeedsRescan(report.Failed) || (a.page == page(scan.AI) && report.Moved > 0) {
		d.stale = true
		// A row action leaves the other checks visible, even on a stale page.
		if !single {
			clear(d.selected)
			d.recount()
		}
	}
	a.message = recycleOutcome(report.Moved, report.Bytes, report.Failed, report.Canceled)
	if len(report.Failed) > 0 && classifyCleanup(report.Failed[0]) != "canceled" {
		a.message += "：" + report.Failed[0]
	}
}

// directoryCaseInsensitiveProbe reports whether names in dir compare without
// regard to case. Tests replace it to cover both volume kinds.
var directoryCaseInsensitiveProbe = directoryCaseInsensitive

func (d *pageData) deselectRemoved(paths []string) {
	// Compare whole path components, so case-equivalent characters with
	// different UTF-8 lengths still line up. Components that differ only by
	// case match only on a case-insensitive volume: project roots and
	// user-selected scopes can spell the same directory differently there,
	// while a case-sensitive volume can hold both spellings as distinct items.
	removed := removedPathMatcher(paths, directoryCaseInsensitiveProbe)
	changed := false
	for i := range d.result.Entries {
		e := &d.result.Entries[i]
		if !removed(e.Path) {
			continue
		}
		e.Override = false
		if i < len(d.selected) && d.selected[i] {
			d.selected[i] = false
			changed = true
		}
	}
	if changed {
		d.recount()
	}
}

func (d *pageData) dropEntries(paths []string) {
	if len(paths) == 0 {
		return
	}
	removed := make(map[string]bool, len(paths))
	for _, path := range paths {
		removed[path] = true
	}
	remaining := 0
	for i := range d.result.Entries {
		if !removed[d.result.Entries[i].Path] {
			remaining++
		}
	}
	if remaining == len(d.result.Entries) {
		return
	}
	// Size storage to the survivors, including zero, so a completed cleanup
	// cannot leave a full scan's Entry array reachable from an empty page.
	kept := make([]scan.Entry, 0, remaining)
	selected := make([]bool, 0, remaining)
	for i, e := range d.result.Entries {
		if removed[e.Path] {
			continue
		}
		kept = append(kept, e)
		selected = append(selected, i < len(d.selected) && d.selected[i])
	}
	d.result.Entries = kept
	d.selected = selected
	if remaining == 0 {
		d.visible = nil
		d.cleanup.groups, d.cleanup.rows = nil, nil
		d.space.tiles, d.space.others = nil, nil
		d.ai.candidates = nil
	}
	d.recount()
	d.filter()
}

func (a *app) markPageStale(p page) {
	a.invalidatePage(p, false)
}

func (a *app) invalidatePage(p page, preserveSelection bool) {
	data, ok := a.pages[p]
	if !ok || p == page(scan.Startup) || p == homePage || p == settingsPage || p == statusPage {
		return
	}
	if p == page(scan.Space) {
		if a.spaceSnapshot != nil {
			a.spaceSnapshot.stale = true
		}
		for path, measurement := range a.spaceCache {
			measurement.stale = true
			a.spaceCache[path] = measurement
		}
	}
	// Space is an expensive read-only measurement: keep the last hierarchy so
	// returning to the page (and drilling down) still works. A soft stale flag
	// invites refresh without forcing another full analysis.
	if !preserveSelection {
		clear(data.selected)
		data.recount()
	}
	if data.scanned {
		data.stale = true
	}
}

func (a *app) markPagesStale(except ...page) {
	for id := range a.pages {
		if slices.Contains(except, id) {
			continue
		}
		a.markPageStale(id)
	}
}

func displayPath(path, home string) string {
	if home == "" || home == string(filepath.Separator) {
		return path
	}
	if path == home {
		return "~"
	}
	if strings.HasPrefix(path, home+string(filepath.Separator)) {
		return "~" + path[len(home):]
	}
	return path
}

func (a *app) scanOptions(p page, data *pageData) scan.Options {
	options := scan.Options{Mode: scan.Mode(p), Home: a.home, Scope: data.scope, MinSize: int64(a.config.MinSizeMB) * 1_000_000, OldDays: a.config.OldDays, CacheDays: a.config.CacheDays, ProtectedPaths: append([]string(nil), a.config.ProtectedPaths...), Rules: a.ruleSnapshot.Set, ProjectRoots: append([]string(nil), a.config.ProjectRoots...), ProjectIdleDays: a.config.ProjectIdleDays}
	if p == page(scan.AI) {
		options.AIPaths = scan.AIEnvironmentPaths()
		for tool, path := range a.config.AIPaths {
			options.AIPaths[tool] = path
		}
	}
	return options
}

func (a *app) saveConfig() {
	if a.configProblem != "" {
		return
	}
	c := a.config
	c.ProtectedPaths = slices.Clone(a.config.ProtectedPaths)
	c.ProjectRoots = slices.Clone(a.config.ProjectRoots)
	c.AIPaths = maps.Clone(a.config.AIPaths)
	path := a.configPath
	if path == "" {
		return
	}
	a.busy = true
	go func() {
		err := settings.Save(path, c)
		a.post(func() {
			a.busy = false
			if err != nil {
				a.message = "保存失败：" + err.Error()
				a.logError("settings.save", err)
			} else {
				a.message = "偏好已保存"
			}
		})
	}()
}

func platformLabel() string {
	if runtime.GOOS == "darwin" {
		return "macOS · " + runtime.GOARCH
	}
	return runtime.GOOS + " · " + runtime.GOARCH
}

// appLanguages lists English first so mygo falls back to English when the
// system language is not one of the catalogs. Other catalog tags follow.
func appLanguages() []string {
	langs := []string{"en"}
	for _, lang := range i18n.Languages() {
		if lang == "en" {
			continue
		}
		if lang == "zh" {
			langs = append(langs, "zh-Hans")
			continue
		}
		langs = append(langs, lang)
	}
	return langs
}
