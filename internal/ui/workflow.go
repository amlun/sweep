package ui

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/amlun/sweep/internal/i18n"
	"github.com/amlun/sweep/internal/scan"
	"github.com/amlun/sweep/internal/system"
	native "github.com/egoist/mygo/ui"
)

func (a *app) workflow(c *native.Context) {
	d := a.pages[a.page]
	a.workflowHeader(c, d)
	if a.page == page(scan.Space) && !a.busy {
		a.spaceShortcuts(c)
	}
	if !d.scanned || len(d.result.Entries) == 0 {
		if a.busy {
			a.scanActivity(c)
			return
		}
		title, detail := "准备扫描", initialDescription(a.page)
		if d.scanned {
			title, detail = "未找到符合条件的项目", "可调整筛选条件或扫描目录"
			if d.result.Skipped > 0 {
				title, detail = "部分位置无法读取", "请查看下方提示，或选择其他目录"
			}
			if a.page == page(scan.Smart) || a.page == page(scan.Deep) {
				title = "暂无可清理项目"
				if a.page == page(scan.Smart) {
					detail = fmt.Sprintf("没有可清理的常用缓存和日志。最近 %d 天修改的会留下。", a.config.CacheDays)
				} else {
					detail = fmt.Sprintf("没有符合条件的缓存、项目产物或安装包。最近 %d 天修改的缓存和日志会留下。", a.config.CacheDays)
				}
			}
			if a.page == page(scan.Trash) {
				title, detail = "废纸篓暂无可清理项目", "当前用户的废纸篓中没有可处理的条目"
				if d.result.Skipped > 0 {
					title, detail = "部分内容无法读取", "macOS 可能限制废纸篓访问，请查看错误详情"
				}
				if d.result.PermissionDenied {
					title, detail = "需要废纸篓访问权限", "在系统设置的“完全磁盘访问权限”中开启 Sweep，退出后重新打开"
				}
			}
			if d.result.Canceled {
				title, detail = "扫描已取消", "点击上方按钮可重新开始扫描"
			}
			if a.page == page(scan.Space) && d.spaceDetailsMissing {
				title, detail = "未保留目录明细", "点击“分析此目录”将其作为新的分析起点"
				if d.stale {
					title, detail = "分析结果已过期", "请重新分析以更新目录快照"
				}
			}
			if a.page == page(scan.Space) && !d.spaceDetailsMissing && d.result.Truncated {
				title, detail = "目录明细已达上限", "可选择子目录继续查看，或将其作为新的分析起点"
			}
		}
		a.emptyState(c, title, detail)
		a.workflowNotice(c, d)
		return
	}
	native.Column(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
		a.resultToolbar(c, d)
		if a.busy {
			native.Progress(c, -1).FillWidth().Height(2)
		}
		if a.page == page(scan.Space) && d.scope != scan.KnownLocationsScope {
			a.spaceResults(c, d)
		} else {
			a.resultList(c, d)
		}
	})
	if a.page != page(scan.Space) && a.page != page(scan.Startup) {
		a.workflowNotice(c, d)
	}
	a.resultFooter(c, d)
}

func (a *app) workflowHeader(c *native.Context, d *pageData) {
	needsScope := a.page == page(scan.Large) || a.page == page(scan.Old) || a.page == page(scan.Duplicates) || a.page == page(scan.Space)
	native.Row(c).FillWidth().Gap(16).AlignItems(native.Center).Children(func() {
		native.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
			for _, dest := range destinations {
				if dest.id == a.page {
					native.Text(c, i18n.Text(dest.title)).FontSize(24).Bold()
					break
				}
			}
			label := fmt.Sprintf("常用缓存与日志 · 近 %d 天修改的会留下", a.config.CacheDays)
			switch a.page {
			case page(scan.Deep):
				label = fmt.Sprintf("缓存与日志保留 %d 天 · 开发缓存、项目、应用残留、旧安装包", a.config.CacheDays)
			case page(scan.AI):
				label = "工具数据与项目工作目录"
				if d.scanned && !d.scannedAt.IsZero() {
					label = "扫描于 " + d.scannedAt.Format("01-02 15:04")
				}
				if d.stale {
					label = "空间数据待刷新"
				}
			case page(scan.Applications):
				label = cacheLabel(d)
				if a.appLoading {
					label = "正在读取缓存…"
				}
				if a.appChanged {
					label = "缓存不可用，请刷新"
				}
			case page(scan.Startup):
				label = ""
			case page(scan.Trash):
				label = "当前用户废纸篓 · 删除后无法恢复"
			}
			if needsScope {
				label = displayPath(d.scope, a.home)
				if d.scope == scan.KnownLocationsScope {
					label = "常见大占用"
				}
			}
			if a.confirmation != nil {
				label = confirmationWaitingLabel(a.progress.Phase, len(a.confirmation.options.Items), a.confirmation.bytes())
			} else if a.busy {
				label = fmt.Sprintf("%s · %d 个文件 · %s", a.progress.Phase, a.progress.Files, system.Bytes(a.progress.Bytes))
			}
			native.Row(c).FillWidth().MinWidth(0).Gap(4).AlignItems(native.Center).Children(func() {
				if a.page == page(scan.Space) && d.scope != d.scopeRoot && !a.busy {
					root := filepath.Base(d.scopeRoot)
					if d.scopeRoot == a.home {
						root = "~"
					}
					b := native.ButtonBase(c.Key("scope-root")).Label(i18n.T("start_folder")).MaxWidth(140).MinWidth(0).Height(22).PaddingX(0).Background(native.Transparent).Tooltip(i18n.Text(d.scopeRoot))
					b.Children(func() {
						native.Text(c, i18n.Text(root)).FillWidth().MinWidth(0).FontSize(11).TextColor(a.palette.muted).MaxLines(1).TruncateMiddle()
					})
					if b.Clicked() {
						a.openSpace(d.scopeRoot)
					}
					rel, _ := filepath.Rel(d.scopeRoot, d.scope)
					label = "/ " + rel
				}
				detail := label
				if needsScope {
					detail = d.scope
				}
				if label != "" {
					native.Text(c, i18n.Text(label)).Grow(1).MinWidth(0).FontSize(11).TextColor(a.palette.muted).MaxLines(1).TruncateMiddle().Tooltip(i18n.Text(detail))
				}
			})
		})
		native.Row(c).Gap(8).Shrink(0).AlignItems(native.Center).Children(func() {
			if a.operation != nil && a.operation.page == a.page {
				if native.Button(c, i18n.T("results")).Height(36).Disabled(a.busy).Clicked() {
					a.operation.open = true
				}
			}
			if a.page == page(scan.Space) && d.scope != d.scopeRoot && d.scopeRoot != scan.KnownLocationsScope {
				if native.Button(c, i18n.T("go_up")).Height(36).Disabled(a.busy).Tooltip(i18n.T("back_to_parent")).Clicked() {
					a.openSpace(filepath.Dir(d.scope))
				}
			}
			if needsScope {
				if native.Button(c, i18n.T("choose_folder")).Height(36).Disabled(a.busy).Clicked() {
					a.chooseScope()
				}
			}
			if a.busy && a.cancel != nil {
				if native.Button(c, i18n.T("cancel_task")).Height(36).Clicked() {
					a.cancel()
				}
			} else {
				label := "开始扫描"
				if a.page == page(scan.Trash) {
					label = "查看内容"
				}
				if d.scanned {
					label = "重新扫描"
				}
				if a.page == page(scan.Space) && d.needsSpaceAnalysis() {
					label = "分析此目录"
				}
				if a.page == page(scan.Applications) && d.scanned {
					label = "刷新列表"
				}
				if a.primary(c, label).Height(36).Disabled(a.busy || a.ruleLoading || a.page == page(scan.Applications) && a.appLoading).Clicked() {
					a.start(a.page)
				}
			}
		})
	})
}

func (a *app) scanActivity(c *native.Context) {
	p := a.palette
	progress := a.progress
	native.Column(c).Key("scan-activity").FillWidth().Grow(1).Center().Gap(18).Transition(native.ElementTransition{Enter: &native.Motion{Opacity: 0, Y: 10}, Duration: 220 * time.Millisecond}).Children(func() {
		a.scanPulse(c)
		native.Text(c, i18n.Text(fallback(progress.Phase, "正在扫描"))).FontSize(18).Bold()
		path := progress.Path
		if path == "" {
			path = a.pages[a.page].scope
		}
		native.Text(c, displayPath(path, a.home)).MaxWidth(440).FontSize(11).TextColor(p.muted).MaxLines(1).TruncateMiddle().Tooltip(i18n.Text(path))
		native.Progress(c, -1).Width(260).Height(3)
		native.Row(c).Gap(30).Children(func() {
			for _, item := range []struct{ value, label string }{
				{fmt.Sprintf("%d", progress.Files), "已检查文件"},
				{system.Bytes(progress.Bytes), "已计量"},
				{fmt.Sprintf("%d", progress.Candidates), "候选项目"},
			} {
				native.Column(c).Gap(6).AlignItems(native.Center).Children(func() {
					// Progress lands about every 150ms, faster than a numeric roll
					// settles, so the counters switch directly instead of overlapping
					// the previous value or misplacing a changed unit.
					native.Text(c, i18n.Text(item.value)).FontSize(20).Bold()
					native.Text(c, i18n.Text(item.label)).FontSize(10).TextColor(p.muted)
				})
			}
		})
	})
}

// scanPulse shows that a scan is running: two rings spread from the tile
// and a sweep turns around it. It repaints at 30 fps through the painter
// only while a scan is on screen, without rebuilding the view, and stands
// still for reduced motion.
func (a *app) scanPulse(c *native.Context) {
	p := a.palette
	reduced := c.Preferences().ReduceMotion
	accent := p.accent
	native.Box(c.Key("scan-pulse")).Size(112, 112).Shrink(0).Center().Draw(func(g *native.Painter, r native.Rect) {
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		phase := float32(0.35)
		if !reduced {
			g.AnimationFrameRate(30)
			ms := g.Now().UnixMilli() % 2400
			phase = float32(ms) / 2400
		}
		for i := 0; i < 2; i++ {
			t := phase + float32(i)*.5
			t -= float32(int(t))
			radius := 30 + t*26
			g.Stroke(native.Rect{X: cx - radius, Y: cy - radius, W: radius * 2, H: radius * 2}, accent.Alpha(.42*(1-t)), radius, 1.5)
		}
		var arc native.Path
		arc.Circle(cx, cy, 40)
		arc.Trim(phase, phase+.22)
		g.StrokePathGradient(&arc, 2.5, native.LinearGradient{From: accent.Alpha(0), To: accent, Angle: 90})
		if phase+.22 > 1 {
			var wrap native.Path
			wrap.Circle(cx, cy, 40)
			wrap.Trim(0, phase+.22-1)
			g.StrokePath(&wrap, 2.5, accent)
		}
	}).Children(func() {
		native.Box(c).Size(60, 60).Background(p.tint).Radius(18).Center().Transition(native.ElementTransition{Colors: true, Duration: 220 * time.Millisecond}).Children(func() { a.icon(c, "search", 27, p.accent) })
	})
}

func (a *app) resultToolbar(c *native.Context, d *pageData) {
	if cleanupPage(a.page) {
		a.cleanupToolbar(c, d)
		return
	}
	native.Row(c).FillWidth().Height(46).Gap(10).AlignItems(native.Center).BorderWidth(1, 0, 1, 0).BorderColor(a.palette.border).Children(func() {
		native.Text(c, i18n.Text(fmt.Sprintf("%d 个项目", len(d.visible)))).FontSize(12).TextColor(a.palette.muted).Tooltip(i18n.Text(a.message))
		native.Spacer(c)
		if native.TextInput(c, &d.query).Placeholder(i18n.T("search_name_or_path")).Label(i18n.T("search_scan_results")).Width(184).Height(30).Changed() {
			d.filter()
		}
	})
}

func (a *app) workflowNotice(c *native.Context, d *pageData) {
	if a.page == page(scan.Trash) && d.result.PermissionDenied {
		a.trashPermissionNotice(c, d)
		return
	}
	if (a.page == page(scan.Smart) || a.page == page(scan.Deep)) && d.result.PermissionDenied {
		a.scanPermissionNotice(c, d)
	}
	label, detail := a.workflowNoticeText(d)
	if label == "" {
		return
	}
	native.Text(c, i18n.Text(label)).FillWidth().FontSize(11).TextColor(a.palette.muted).MaxLines(1).Tooltip(i18n.Text(detail))
}

func (a *app) workflowNoticeText(d *pageData) (string, string) {
	var labels, details []string
	readOnly := a.page == page(scan.Space) || a.page == page(scan.Startup)
	if d.result.Canceled {
		if readOnly {
			labels = append(labels, "扫描已取消")
		} else {
			labels = append(labels, "请重新扫描后再清理")
		}
	} else if d.scanned && d.stale {
		if a.page == page(scan.AI) {
			labels = append(labels, "工作目录容量已过期，请刷新后继续清理")
		} else if a.page == page(scan.Space) {
			labels = append(labels, "清理后容量可能已变化，可刷新")
		} else if readOnly {
			labels = append(labels, "结果已过期，请重新扫描")
		} else {
			labels = append(labels, "请重新扫描后再清理")
		}
	}
	if d.result.Truncated {
		label := "结果已达上限，请缩小范围"
		if a.page == page(scan.Trash) {
			label = "结果已达上限，清理全部不可用"
		}
		labels = append(labels, label)
	}
	if a.page == page(scan.Space) && a.spaceSnapshot != nil && a.spaceSnapshot.result.Space.Root() == d.scopeRoot && a.spaceSnapshot.result.Space.Limited() {
		labels = append(labels, "部分目录明细未保留")
		details = append(details, "层级快照已达内存上限；已计量的容量继续保留，缺少明细的目录可单独分析")
	}
	if d.result.Skipped > 0 {
		label := fmt.Sprintf("%d 处未完整读取", d.result.Skipped)
		if a.page == page(scan.Space) {
			label += " · + 表示部分计量"
		}
		labels = append(labels, label)
	}
	if len(d.result.Warnings) > 0 {
		if d.result.Skipped == 0 {
			labels = append(labels, "有扫描提示")
		}
		details = append(details, d.result.Warnings...)
	}
	// Routine timing remains available on the footer summary; failures stay visible.
	if a.message != "" && (!strings.HasPrefix(a.message, "扫描用时 ") || strings.Contains(a.message, "失败")) {
		labels = append(labels, a.message)
	}
	if len(labels) == 0 {
		return "", ""
	}
	details = append(labels, details...)
	return strings.Join(labels, " · "), strings.Join(details, "\n")
}
