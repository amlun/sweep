package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/amlun/sweep/internal/apps"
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

func (a *app) applicationIcon(c *native.Context, e scan.Entry) {
	key := fmt.Sprintf("%s:%d", e.Path, e.Modified.UnixNano())
	if bitmap := a.cachedFileIcon(key, e.Path); bitmap != nil {
		native.Image(c, bitmap).Size(36, 36).Shrink(0)
		return
	}
	native.Box(c).Size(36, 36).Background(a.palette.soft).Radius(8).Center().Children(func() { a.icon(c, "apps", 21, a.palette.muted) })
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
				return
			}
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
		native.Text(c, "卸载应用").FontSize(24).Bold()
		native.Spacer(c)
		if a.busy && a.cancel != nil {
			if native.Button(c, "取消任务").Clicked() {
				a.cancel()
			}
		} else if native.Button(c, "返回").Disabled(a.busy).Clicked() {
			a.uninstall = nil
			a.refreshApplicationRunning()
		}
	})
	native.Text(c, "关联文件将一并移入废纸篓；个人数据默认保留。").FontSize(12).TextColor(p.muted)
	if a.busy {
		native.Progress(c, -1).FillWidth().Height(2)
	}
	native.List(c, &s.list, len(s.rows), func(i int) {
		row := s.rows[i]
		g := &s.plan.Groups[row.group]
		if row.heading {
			native.Column(c).FillWidth().Padding(16).Gap(8).Background(p.soft).Children(func() {
				native.Row(c).FillWidth().Gap(10).AlignItems(native.Center).Children(func() {
					a.applicationIcon(c, g.Application)
					a.applicationRunningDot(c, g.Application.Path)
					native.Text(c, g.Application.Name).Grow(1).MinWidth(0).FontSize(14).Bold().MaxLines(2)
				})
				if len(g.Warnings) > 0 {
					native.Text(c, strings.Join(g.Warnings, "\n")).FillWidth().FontSize(12).TextColor(p.muted)
				}
			})
			return
		}
		target := &g.Targets[row.target]
		native.Row(c).FillWidth().Padding(12, 16).Gap(12).AlignItems(native.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.border).Children(func() {
			native.Checkbox(c, &target.Selected, "").Label("卸载选择 " + target.Entry.Path).Disabled(a.busy || row.target == 0 || target.Protected)
			native.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
				native.Text(c, target.Entry.Category).FillWidth().FontSize(13).Bold().MaxLines(2)
				detail := target.Entry.Path
				if target.Entry.RuleName != "" {
					detail += "\n来源：" + target.Entry.RuleName + "\n" + target.Entry.Note
				}
				native.Text(c, displayPath(target.Entry.Path, a.home)).FillWidth().FontSize(11).TextColor(p.muted).MaxLines(1).TruncateMiddle().Tooltip(detail)
				if target.Protected {
					native.Text(c, "已受保护，本次保留").FillWidth().FontSize(11).TextColor(p.muted)
				} else if target.Personal {
					label := "个人数据，默认保留"
					if target.Selected {
						label = "个人数据，已明确选择移除"
					}
					native.Text(c, label).FillWidth().FontSize(11).TextColor(p.muted)
				} else if target.Entry.Note != "" {
					native.Text(c, target.Entry.Note).FillWidth().FontSize(11).TextColor(p.muted).MaxLines(2).Tooltip(detail)
				}
			})
			native.Text(c, system.Bytes(target.Entry.Size)).FontSize(12).TextColor(p.muted)
			if native.Button(c, "显示").Disabled(a.busy).FontSize(11).Clicked() {
				mygo.Shell.ShowItemInFolder(target.Entry.Path)
			}
		})
	}).Grow(1).MinHeight(0).FillWidth().BorderWidth(1, 0, 1, 0).BorderColor(p.border)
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
		native.Text(c, fmt.Sprintf("%d 个应用 · %d 项 · %s", len(s.plan.Groups), count, system.Bytes(bytes))).FontSize(12).TextColor(p.muted)
		native.Spacer(c)
		if a.primary(c, "确认卸载…").Disabled(a.busy).Clicked() {
			a.confirmUninstall()
		}
	})
}

func (a *app) confirmUninstall() {
	if a.busy || a.choosingDirectory || a.uninstall == nil {
		return
	}
	plan := a.uninstall.plan // Disabled review controls keep the backing slices immutable until completion.
	a.busy = true
	a.progress = scan.Progress{Phase: "等待卸载确认"}
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	go func() {
		defer cancel()
		answer, err := mygo.Dialog.Message(mygo.MessageOptions{Parent: a.win, Type: mygo.MessageWarning, Title: "确认卸载", Message: fmt.Sprintf("卸载 %d 个应用及勾选的关联文件？", len(plan.Groups)), Detail: "请先退出这些应用。所有选中项将移入废纸篓，可在 Finder 中恢复。需要厂商卸载器的服务、驱动和共享数据不会自动移除。", Buttons: []string{"取消", "卸载"}, DefaultButton: 0, CancelButton: 0, DestructiveButtons: []int{1}})
		if err != nil || answer.Button != 1 || ctx.Err() != nil {
			a.post(func() {
				a.busy = false
				a.cancel = nil
				if err != nil {
					a.message = err.Error()
				}
			})
			return
		}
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
			d := a.pages[page(scan.Applications)]
			d.dropEntries(outcome.RemovedApps)
			clear(d.selected)
			d.recount()
			a.markPagesStale(page(scan.Applications))
			a.uninstall = nil
			a.cancel = nil
			a.refreshApplicationRunning()
			message := cleanupOutcome(fmt.Sprintf("已卸载 %d 个应用 · 已移入废纸篓 %s", len(outcome.RemovedApps), system.Bytes(outcome.Bytes)), outcome.Failed, outcome.Canceled)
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
					}
					a.refreshDisk()
				})
			}()
		})
	}()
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
