package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/amlun/sweep/internal/i18n"
	"github.com/amlun/sweep/internal/scan"
	"github.com/amlun/sweep/internal/system"
	native "github.com/egoist/mygo/ui"
)

func (a *app) overview(c *native.Context) {
	p := a.palette
	a.heading(c, destinations[0])
	native.Column(c).FillWidth().Grow(1).MinHeight(0).Gap(12).Children(func() {
		native.Row(c).FillWidth().Height(208).Padding(10, 0, 26).Gap(32).BorderWidth(0, 0, 1, 0).BorderColor(p.border).Children(func() {
			native.Column(c).Grow(1).MinWidth(214).Gap(10).Children(func() {
				native.Text(c, i18n.T("free_up_space_on_your_mac")).FontSize(28).Bold().TextColor(p.text)
				native.Text(c, i18n.T("organize_caches_logs_and_build_files")).FontSize(13).TextColor(p.muted)
				native.Spacer(c)
				if a.primary(c, "开始扫描").Width(130).Height(36).Disabled(a.busy).Clicked() {
					a.start(page(scan.Smart))
				}
			})
			// The hero scene gives way first when the window narrows.
			a.sceneBox(c, "hero", native.Box(c.Key("scene-hero")).Width(236).Height(172).Shrink(1).MinWidth(140))
			a.overviewDisk(c)
		})
		a.aiOverviewCard(c)
		native.Row(c).FillWidth().Gap(28).Children(func() {
			a.recentOperationCard(c)
			a.overviewShortcut(c, "apps", "应用管理", page(scan.Applications))
			a.overviewShortcut(c, "space", "空间分析", page(scan.Space))
		})
		native.Spacer(c)
	})
}

func (a *app) overviewDisk(c *native.Context) {
	p := a.palette
	native.Column(c).Width(226).Shrink(0).FillHeight().Padding(14, 18).Gap(8).Background(p.wash(p.blue)).Radius(12).Children(func() {
		native.Row(c).Gap(8).AlignItems(native.Center).Children(func() {
			a.icon(c, "disk", 17, p.blue)
			native.Text(c, i18n.T("this_mac")).FontSize(12).TextColor(p.muted)
		})
		native.Spacer(c)
		if a.disk.Total == 0 {
			label := "读取中…"
			if a.diskError != "" {
				label = "暂不可用"
			}
			native.Text(c, i18n.Text(label)).FontSize(20).TextColor(p.muted).Tooltip(i18n.Text(a.diskError))
			return
		}
		available := min(a.disk.Available, a.disk.Total)
		numericTransition(c, native.Text(c, i18n.Text(system.Bytes(int64(available)))).FontSize(32).Bold().TextColor(p.blue))
		native.Text(c, i18n.T("available")).FontSize(11).TextColor(p.muted)
		native.Spacer(c)
		ratio := float32(a.disk.Total-available) / float32(a.disk.Total)
		native.Box(c).FillWidth().Height(5).Radius(3).Background(p.soft).Children(func() {
			native.Box(c).WidthPercent(max(0, min(100, ratio*100))).Height(5).Radius(3).Background(p.blue).Transition(native.ElementTransition{Width: true, Duration: 260 * time.Millisecond})
		})
		native.Text(c, i18n.Text("共 "+system.Bytes(int64(a.disk.Total)))).FontSize(11).TextColor(p.muted).Tooltip(i18n.Text("已用 " + system.Bytes(int64(a.disk.Total-available))))
	})
}

func (a *app) aiOverviewCard(c *native.Context) {
	p := a.palette
	d := a.pages[page(scan.AI)]
	if d.scanned {
		d.prepareAI()
	}
	b := native.ButtonBase(c.Key("quick-ai")).FillWidth().Height(132).Padding(16, 18, 20).Radius(12).Disabled(a.busy).Label(i18n.T("ai_development_shortcuts")).Background(p.wash(p.violet)).Transition(colorTransition)
	if b.Hovered() {
		b.Background(p.canvas.Mix(p.violet, .13))
	}
	b.Children(func() {
		native.Column(c).FillWidth().Gap(16).Children(func() {
			native.Row(c).FillWidth().Gap(12).AlignItems(native.Center).Children(func() {
				badge := native.Box(c).Size(44, 44).Shrink(0).Radius(12).Center().Background(p.canvas.Mix(p.violet, .16)).Children(func() { a.icon(c, "code", 24, p.violet) })
				hoverLift(c, badge, b.Hovered())
				native.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
					native.Text(c, i18n.T("ai_development")).FontSize(18).Bold().TextColor(p.text)
					native.Text(c, i18n.T("working_directories_sessions_and_local_models")).FontSize(12).TextColor(p.muted)
				})
				arrow := native.Icon(c, icons["arrow"]).Size(16, 16).TextColor(p.violet).Shrink(0)
				if !c.Preferences().ReduceMotion {
					x := float32(0)
					if b.Hovered() {
						x = 3
					}
					arrow.Translate(arrow.AnimateTo("hover-x", x, interactionAnimation), 0)
				}
			})
			if d.scanned {
				native.Row(c).FillWidth().Gap(16).AlignItems(native.Center).Children(func() {
					size := system.Bytes(d.ai.bytes)
					if d.ai.partial {
						size += " +"
					}
					native.Text(c, i18n.Text("已识别 "+size)).FontSize(14).Bold().TextColor(p.text)
					native.Text(c, i18n.Text("可重建 "+system.Bytes(d.ai.candidateBytes))).FontSize(11).TextColor(p.muted)
					native.Spacer(c)
					label := fmt.Sprintf("%d 个工具", d.ai.toolCount)
					if !d.scannedAt.IsZero() {
						label += " · " + d.scannedAt.Format("01-02 15:04")
					}
					if d.stale || d.result.Canceled {
						label += " · 待刷新"
					}
					native.Text(c, i18n.Text(label)).FontSize(11).TextColor(p.muted).MaxLines(1).Tooltip(i18n.Text(label))
				})
			}
		})
	})
	if b.Clicked() {
		a.navigate(page(scan.AI))
	}
}

func (a *app) overviewShortcut(c *native.Context, symbol, title string, to page) {
	p := a.palette
	color := p.blue
	if symbol == "space" {
		color = p.green
	}
	b := native.ButtonBase(c.Key("quick-"+string(to))).Grow(1).MinWidth(0).Height(116).Padding(16, 14).Radius(12).Disabled(a.busy).Label(i18n.Text(title + "快捷入口")).Background(native.Transparent).Transition(colorTransition)
	if !a.busy && b.Hovered() {
		b.Background(p.wash(color))
	}
	b.Children(func() {
		native.Column(c).FillWidth().Gap(18).Children(func() {
			badge := native.Box(c).Size(40, 40).Radius(11).Center().Background(p.wash(color).Mix(color, .06)).Children(func() { a.icon(c, symbol, 22, color) })
			hoverLift(c, badge, !a.busy && b.Hovered())
			native.Row(c).FillWidth().AlignItems(native.Center).Children(func() {
				native.Text(c, i18n.Text(title)).FontSize(13).Bold()
				native.Spacer(c)
				arrow := a.icon(c, "arrow", 13, p.muted)
				if !c.Preferences().ReduceMotion {
					x := float32(0)
					if !a.busy && b.Hovered() {
						x = 3
					}
					arrow.Translate(arrow.AnimateTo("hover-x", x, interactionAnimation), 0)
				}
			})
		})
	})
	if b.Clicked() {
		a.navigate(to)
	}
}

func (a *app) recentOperationCard(c *native.Context) {
	p := a.palette
	native.Column(c).Grow(2).MinWidth(0).Height(116).Padding(16, 0).Gap(7).Children(func() {
		native.Row(c).FillWidth().Gap(8).AlignItems(native.Center).Children(func() {
			native.Text(c, i18n.T("recent_operations")).FontSize(12).Bold().TextColor(p.text)
			native.Spacer(c)
			if a.operation != nil {
				native.Text(c, i18n.Text(a.operation.at.Format("15:04"))).FontSize(11).TextColor(p.muted)
			}
		})
		if a.operation == nil {
			native.Text(c, i18n.T("after_cleanup_review_operation_results_here")).FontSize(12).TextColor(p.muted).MaxLines(2)
			return
		}
		r := a.operation
		parts := []string{fmt.Sprintf("%s %d 项", r.completedLabel, r.counts[operationSucceeded])}
		if r.counts[operationFailed] > 0 {
			parts = append(parts, fmt.Sprintf("失败 %d 项", r.counts[operationFailed]))
		}
		if r.counts[operationPending] > 0 {
			parts = append(parts, fmt.Sprintf("未处理 %d 项", r.counts[operationPending]))
		}
		label := strings.Join(parts, " · ")
		native.Text(c, i18n.Text(label)).FontSize(11).TextColor(p.muted).MaxLines(2).Tooltip(i18n.Text(r.title + "\n" + label))
		native.Spacer(c)
		if native.Button(c, i18n.T("view_operation_results")).FontSize(11).Height(26).Disabled(a.busy).Clicked() {
			a.navigate(r.page)
			r.open = true
		}
	})
}
