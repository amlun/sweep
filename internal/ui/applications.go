package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/amlun/sweep/internal/apps"
	"github.com/amlun/sweep/internal/i18n"
	"github.com/amlun/sweep/internal/scan"
	"github.com/amlun/sweep/internal/system"
	"github.com/egoist/mygo"
	native "github.com/egoist/mygo/ui"
)

type appIcon struct {
	bitmap  *native.Bitmap
	pending bool
	touched uint64
}
type iconJob struct{ key, path string }
type uninstallState struct {
	plan apps.Plan
	list native.ListState
	rows []uninstallRow
}
type uninstallRow struct {
	group, target int
	heading       bool
}

func (a *app) loadApplicationIndex() {
	path, err := apps.CachePath()
	if err != nil {
		a.logAppsIndex("load", err)
		return
	}
	a.appCachePath = path
	a.appLoading = true
	go func() {
		entries, at, err := apps.LoadIndex(path, a.home)
		a.post(func() {
			a.appLoading = false
			if err != nil {
				if !errors.Is(err, os.ErrNotExist) {
					a.appChanged = true
				}
				a.logAppsIndex("load", err)
				return
			}
			d := a.pages[page(scan.Applications)]
			if d.scanned {
				return
			}
			d.result = scan.Result{Entries: entries}
			d.scanned = true
			d.stale = false
			d.cached = true
			d.scannedAt = at
			d.selected = make([]bool, len(entries))
			d.filter()
			if a.page == page(scan.Applications) {
				a.refreshApplicationRunning()
			}
		})
	}()
}

func (a *app) loadIcons(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case job := <-a.iconQueue:
			if ctx.Err() != nil {
				return
			}
			data, err := mygo.Shell.FileIcon(job.path, 64)
			var bitmap *native.Bitmap
			if err == nil {
				bitmap, _ = native.DecodeBitmap(data)
			}
			if ctx.Err() != nil {
				return
			}
			a.post(func() {
				if icon, ok := a.iconCache[job.key]; ok {
					icon.bitmap = bitmap
					icon.pending = false
				}
			})
		}
	}
}

func (a *app) applicationIcon(c *native.Context, e scan.Entry, size float32) {
	key := fmt.Sprintf("%s:%d", e.Path, e.Modified.UnixNano())
	if bitmap := a.cachedFileIcon(key, e.Path); bitmap != nil {
		native.Image(c, bitmap).Size(size, size).Shrink(0)
		return
	}
	native.Box(c).Size(size, size).Background(a.palette.soft).Radius(size / 4).Center().Children(func() {
		a.icon(c, "apps", size*0.58, a.palette.muted)
	})
}

func applicationSecondary(e scan.Entry, home string) string {
	path := displayPath(e.Path, home)
	if e.Version == "" {
		return path
	}
	return e.Version + " · " + path
}

func uninstallRowTitle(target apps.Target, application bool) string {
	if application {
		if base := filepath.Base(target.Entry.Path); base != "" && base != "." && base != string(filepath.Separator) {
			return base
		}
	}
	if target.Entry.Name != "" {
		return target.Entry.Name
	}
	return filepath.Base(target.Entry.Path)
}

func uninstallRowSecondary(target apps.Target, home string) string {
	path := displayPath(target.Entry.Path, home)
	if target.Entry.Category == "" {
		return path
	}
	return i18n.Text(target.Entry.Category) + " · " + path
}

func applicationVisibleBytes(d *pageData) int64 {
	var bytes int64
	for _, i := range d.visible {
		bytes += d.result.Entries[i].Size
	}
	return bytes
}

func (a *app) applicationToolbar(c *native.Context, d *pageData) {
	p := a.palette
	native.Row(c).FillWidth().Height(76).Gap(20).AlignItems(native.Center).BorderWidth(1, 0, 1, 0).BorderColor(p.border).Children(func() {
		headline, value := i18n.T("applications"), system.Bytes(applicationVisibleBytes(d))
		if d.count > 0 {
			headline, value = i18n.T("cleanup_selected"), system.Bytes(d.bytes)
		}
		native.Column(c).Gap(4).Children(func() {
			native.Text(c, headline).FontSize(11).TextColor(p.muted)
			numericTransition(c, native.Text(c, i18n.Text(value)).FontSize(24).Bold().TextColor(p.accent))
		})
		native.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
			label := i18n.T("d_items_2", len(d.visible))
			if d.count > 0 {
				label = i18n.T("applications") + " " + system.Bytes(applicationVisibleBytes(d)) + " · " + label
			}
			if strings.TrimSpace(d.query) != "" || d.category != "" {
				label += i18n.T("matched_d_items", len(d.visible))
			}
			native.Text(c, i18n.Text(label)).FillWidth().FontSize(11).TextColor(p.muted).MaxLines(2)
		})
		if native.TextInput(c, &d.query).Placeholder(i18n.T("search_name_or_path")).Label(i18n.T("search_scan_results")).Width(184).Height(30).Changed() {
			d.filter()
		}
	})
}

func (a *app) applicationList(c *native.Context, d *pageData) {
	p := a.palette
	if len(d.visible) == 0 {
		native.Column(c).Grow(1).MinHeight(0).FillWidth().Center().Gap(8).Children(func() {
			native.Text(c, i18n.T("no_matching_items")).FontSize(14)
			native.Text(c, i18n.T("adjust_search_to_view_scan_results")).FontSize(12).TextColor(p.muted)
			if native.Button(c, i18n.T("clear_search")).FontSize(12).Height(30).Disabled(a.busy).Clicked() {
				d.query = ""
				d.filter()
			}
		})
		return
	}
	d.list.Key = func(i int) any { return d.result.Entries[d.visible[i]].Path }
	native.List(c, &d.list, len(d.visible), func(row int) {
		a.applicationEntry(c, d, d.visible[row])
	}).Grow(1).MinHeight(0).FillWidth()
}

func (a *app) applicationEntry(c *native.Context, d *pageData, i int) {
	e, p := d.result.Entries[i], a.palette
	native.Row(c).Key("result-row-"+e.Path).FillWidth().MinHeight(44).Padding(4, 12).Gap(12).AlignItems(native.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.border).Transition(colorTransition).Children(func() {
		if e.Removable || e.PolicyKept() || e.ConfirmedHold() {
			if native.Checkbox(c.Key("select-"+e.Path), &d.selected[i], "").Label(i18n.Text("选择 " + e.Name)).Disabled(a.busy || d.needsRescan() || a.retention != nil).Changed() {
				a.notePolicySelection(d, i)
				d.recount()
			}
		} else {
			native.Box(c).Width(16).Shrink(0)
		}
		a.applicationMark(c, e, 24)
		detail := e.Path
		if e.Version != "" {
			detail += "\n" + e.Version
		}
		native.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			native.Text(c, i18n.Text(e.Name)).FillWidth().FontSize(13).MaxLines(1).Tooltip(i18n.Text(detail))
			native.Text(c, applicationSecondary(e, a.home)).FillWidth().FontSize(11).TextColor(p.muted).MaxLines(1).TruncateMiddle().Tooltip(i18n.Text(detail))
		})
		native.Text(c, i18n.Text(system.Bytes(e.Size))).Width(72).Shrink(0).FontSize(12).TextColor(p.muted).TextAlign(native.End)
		a.revealButton(c, "reveal-"+e.Path, e.Path)
	})
}

// cachedFileIcon only touches UI-owned cache state and a bounded, nonblocking
// queue. The single icon worker handles native icon loading and bitmap decode.
// Failed loads remain cached too, avoiding repeated I/O for unavailable apps.
func (a *app) cachedFileIcon(key, path string) *native.Bitmap {
	a.iconClock++
	icon, ok := a.iconCache[key]
	if !ok && a.win != nil {
		if len(a.iconCache) >= 128 {
			oldest := ""
			var at uint64 = ^uint64(0)
			for k, v := range a.iconCache {
				if !v.pending && v.touched < at {
					oldest = k
					at = v.touched
				}
			}
			if oldest != "" {
				delete(a.iconCache, oldest)
			}
		}
		if len(a.iconCache) < 128 {
			icon = &appIcon{pending: true, touched: a.iconClock}
			select {
			case a.iconQueue <- iconJob{key: key, path: path}:
				a.iconCache[key] = icon
			default:
				icon = nil
			}
		}
	}
	if icon != nil {
		icon.touched = a.iconClock
		return icon.bitmap
	}
	return nil
}

func (a *app) prepareUninstall() {
	if a.configProblem != "" {
		a.message = "设置读取失败，清理已暂停"
		return
	}
	d := a.pages[page(scan.Applications)]
	if a.busy || a.choosingDirectory || a.ruleLoading || a.uninstall != nil || d.count == 0 || d.needsRescan() {
		return
	}
	var selected []scan.Entry
	for i, on := range d.selected {
		if on {
			selected = append(selected, d.result.Entries[i])
		}
	}
	a.busy = true
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	a.progress = scan.Progress{Phase: "检查关联文件"}
	protected := append([]string(nil), a.config.ProtectedPaths...)
	set := a.ruleSnapshot.Set
	go func() {
		defer cancel()
		plan, err := apps.PrepareWithRules(ctx, a.home, selected, set, protected)
		a.post(func() {
			a.busy = false
			a.cancel = nil
			if err != nil {
				a.message = "无法准备卸载：" + err.Error()
				a.logError("uninstall.prepare", err)
				return
			}
			a.logUninstallNotes(plan)
			state := &uninstallState{plan: plan}
			for gi, g := range plan.Groups {
				state.rows = append(state.rows, uninstallRow{group: gi, heading: true})
				for ti := range g.Targets {
					state.rows = append(state.rows, uninstallRow{group: gi, target: ti})
				}
			}
			a.uninstall = state
			a.refreshApplicationRunning()
			a.message = ""
		})
	}()
}

func (a *app) uninstallView(c *native.Context) {
	p := a.palette
	s := a.uninstall
	native.Row(c).FillWidth().AlignItems(native.Center).Children(func() {
		native.Text(c, i18n.T("uninstallapp")).FontSize(24).Bold()
		native.Spacer(c)
		if a.busy && a.cancel != nil {
			if native.Button(c, i18n.T("cancel_task")).Clicked() {
				a.cancel()
			}
		} else if native.Button(c, i18n.T("back")).Disabled(a.busy).Clicked() {
			a.uninstall = nil
			a.refreshApplicationRunning()
		}
	})
	native.Text(c, i18n.T("related_files_move_to_trash_together_personal_data_is_kept_by_de")).FontSize(12).TextColor(p.muted)
	if a.busy {
		native.Progress(c, -1).FillWidth().Height(2)
	}
	native.List(c, &s.list, len(s.rows), func(i int) {
		row := s.rows[i]
		g := &s.plan.Groups[row.group]
		if row.heading {
			native.Column(c).FillWidth().MinHeight(44).Padding(6, 12).Gap(3).Background(p.wash(p.muted)).BorderWidth(0, 0, 1, 0).BorderColor(p.border).Children(func() {
				native.Row(c).FillWidth().Gap(12).AlignItems(native.Center).Children(func() {
					a.applicationMark(c, g.Application, 24)
					native.Text(c, i18n.Text(g.Application.Name)).Grow(1).MinWidth(0).FontSize(13).Bold().MaxLines(1).Tooltip(i18n.Text(g.Application.Name))
				})
				if len(g.Warnings) > 0 {
					warnings := i18n.Text(strings.Join(g.Warnings, "\n"))
					native.Text(c, warnings).FillWidth().FontSize(11).TextColor(p.muted).Tooltip(warnings)
				}
			})
			return
		}
		target := &g.Targets[row.target]
		native.Row(c).FillWidth().MinHeight(44).Padding(4, 12).Gap(12).AlignItems(native.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.border).Children(func() {
			native.Checkbox(c, &target.Selected, "").Label(i18n.Text("卸载选择 " + target.Entry.Path)).Disabled(a.busy || row.target == 0 || target.Protected)
			if row.target == 0 {
				a.applicationMark(c, target.Entry, 20)
			} else {
				symbol := "file"
				if target.Entry.Directory {
					symbol = "folder"
				}
				a.icon(c, symbol, 16, p.categoryColor(target.Entry.Category))
			}
			name := uninstallRowTitle(*target, row.target == 0)
			detail := target.Entry.Path
			if target.Entry.RuleName != "" {
				detail += i18n.T("source") + i18n.Text(target.Entry.RuleName)
			}
			reason := ""
			if target.Protected {
				reason = i18n.T("protected_kept_this_time")
			} else if target.Entry.Note != "" && target.Entry.Note != name && target.Entry.Note != target.Entry.Category {
				reason = target.Entry.Note
			}
			if reason != "" {
				detail += "\n" + reason
			}
			native.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				native.Text(c, i18n.Text(name)).FillWidth().FontSize(13).MaxLines(1).Tooltip(i18n.Text(detail))
				native.Text(c, uninstallRowSecondary(*target, a.home)).FillWidth().FontSize(11).TextColor(p.muted).MaxLines(1).TruncateMiddle().Tooltip(i18n.Text(detail))
			})
			if reason != "" {
				native.Text(c, i18n.Text(reason)).Width(156).Shrink(0).FontSize(11).TextColor(p.muted).MaxLines(1).TextAlign(native.End).Tooltip(i18n.Text(reason))
			}
			native.Text(c, i18n.Text(system.Bytes(target.Entry.Size))).Width(72).Shrink(0).FontSize(12).TextColor(p.muted).TextAlign(native.End)
			a.revealButton(c, "uninstall-reveal-"+target.Entry.Path, target.Entry.Path)
		})
	}).Grow(1).MinHeight(0).FillWidth()
	count := 0
	var bytes int64
	for _, g := range s.plan.Groups {
		for _, t := range g.Targets {
			if t.Selected {
				count++
				bytes += t.Entry.Size
			}
		}
	}
	native.Row(c).FillWidth().Gap(12).AlignItems(native.Center).Children(func() {
		native.Text(c, i18n.Text(i18n.T("d_apps_d_items_s", len(s.plan.Groups), count, system.Bytes(bytes)))).FontSize(12).TextColor(p.muted)
		native.Spacer(c)
		if a.primary(c, i18n.T("confirm_uninstall_2")).Disabled(a.busy).Clicked() {
			a.confirmUninstall()
		}
	})
}

func (a *app) confirmUninstall() {
	if a.busy || a.choosingDirectory || a.configProblem != "" || a.uninstall == nil {
		return
	}
	plan := snapshotUninstallPlan(a.uninstall.plan)
	options := uninstallConfirmation(plan)
	a.openConfirmation(options, "等待卸载确认", func(ctx context.Context) {
		a.logUninstallStart(len(plan.Groups))
		a.post(func() { a.progress = scan.Progress{Phase: "正在卸载应用"} })
		var movedPaths []string
		outcome := apps.Execute(ctx, plan, func(path string) error {
			err := mygo.Shell.TrashItem(path)
			if err == nil {
				movedPaths = append(movedPaths, path)
			}
			return err
		}, func(path string) (bool, error) {
			return apps.RunningContext(ctx, path)
		})
		// Commit the index from the worker before enabling refresh or another uninstall.
		a.post(func() {
			a.logUninstall(outcome)
			d := a.pages[page(scan.Applications)]
			d.dropEntries(outcome.RemovedApps)
			clear(d.selected)
			d.recount()
			a.markPagesStale(page(scan.Applications))
			a.uninstall = nil
			a.cancel = nil
			a.refreshApplicationRunning()
			message := cleanupOutcome(i18n.T("uninstalled_d_apps_moved_s_to_trash", len(outcome.RemovedApps), system.Bytes(outcome.Bytes)), outcome.Failed, outcome.Canceled)
			if len(outcome.Failed) > 0 {
				message += "：" + outcome.Failed[0]
			}
			entries := append([]scan.Entry(nil), d.result.Entries...)
			at := d.scannedAt
			canSave := a.appCachePath != "" && d.result.Skipped == 0 && !d.result.Truncated
			path := a.appCachePath
			go func() {
				var saveErr error
				if canSave {
					saveErr = apps.SaveIndex(path, entries, at)
				}
				a.post(func() {
					a.busy = false
					a.message = message
					a.operation = newOperationReview(page(scan.Applications), "卸载结果", "已回收", uninstallOperationTargets(plan), movedPaths, outcome.Failed, outcome.Canceled)
					if saveErr != nil {
						a.message += " · 缓存保存失败"
						a.logAppsIndex("save", saveErr)
					}
					a.refreshDisk()
				})
			}()
		})
	})
}

func cacheLabel(d *pageData) string {
	if d.scannedAt.IsZero() {
		return "本机应用"
	}
	prefix := "扫描于 "
	if d.cached {
		prefix = "缓存于 "
	}
	return prefix + d.scannedAt.Format("01-02 15:04")
}
