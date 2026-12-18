package ui

import (
	"time"

	"github.com/amlun/sweep/internal/i18n"
	"github.com/amlun/sweep/internal/scan"
	"github.com/amlun/sweep/internal/system"
	native "github.com/egoist/mygo/ui"
)

func (a *app) view(c *native.Context) {
	i18n.SyncFromLocale(c.Locale())
	a.applyTheme(c)
	p := a.palette
	background := p.bg
	if a.themeVibrant {
		background = native.Transparent
	}
	c.Root().Background(background)
	native.Row(c).Fill().Background(background).Disabled(a.choosingDirectory).DimDisabled(false).Children(func() {
		a.sidebar(c)
		native.Column(c).Grow(1).MinWidth(0).FillHeight().Background(p.canvas).Children(func() {
			native.Box(c).FillWidth().Height(34).DragWindow()
			native.Column(c).Grow(1).MinHeight(0).FillWidth().Padding(8, 28, 22).Gap(16).Children(func() {
				if a.configProblem != "" {
					native.Text(c, i18n.T("could_not_read_settings_cleanup_paused")).FontSize(12).TextColor(p.muted).Tooltip(i18n.Text(a.configProblem))
				}
				if a.operation != nil && a.operation.open {
					a.operationResultsView(c)
				} else if a.uninstall != nil {
					a.uninstallView(c)
				} else if a.page == homePage {
					a.overview(c)
				} else if a.page == settingsPage {
					a.preferences(c)
				} else if a.page == statusPage {
					a.monitorView(c)
				} else if a.page == page(scan.AI) {
					a.aiView(c)
				} else {
					a.workflow(c)
				}
				if a.message != "" && (a.operation == nil || !a.operation.open) && (a.page == homePage || a.page == settingsPage || a.page == statusPage || a.uninstall != nil) {
					native.Text(c, i18n.Text(a.message)).FillWidth().FontSize(11).TextColor(p.muted).MaxLines(2).Tooltip(i18n.Text(a.message))
				}
			})
		})
	})
	a.confirmationView(c)
	a.retentionView(c)
}

func (a *app) sidebar(c *native.Context) {
	p := a.palette
	native.Column(c).Width(192).Shrink(0).FillHeight().Background(p.side).BorderWidth(0, 1, 0, 0).BorderColor(p.sidebarDivider).Padding(12).Gap(4).Children(func() {
		native.Box(c).FillWidth().Height(22).DragWindow()
		native.Row(c).AlignItems(native.Center).Gap(10).Padding(2, 10, 12).Children(func() {
			a.icon(c, "sweep", 26, p.accent)
			native.Text(c, i18n.T("Sweep")).FontSize(21).Bold().TextColor(p.text)
		})
		native.Scroll(c.Key("navigation")).Grow(1).FillWidth().MinHeight(0).Children(func() {
			native.Column(c).FillWidth().Gap(2).Children(func() {
				a.navItem(c, destinations[0])
				a.sidebarSection(c, "清理与开发", page(scan.Smart), page(scan.Deep), page(scan.AI))
				a.sidebarSection(c, "文件与应用", page(scan.Applications), page(scan.Space), page(scan.Large), page(scan.Old), page(scan.Duplicates), page(scan.Trash))
				a.sidebarSection(c, "系统", page(scan.Startup), statusPage)
			})
		})
		a.navItem(c, destinations[len(destinations)-1])
	})
}

func (a *app) sidebarSection(c *native.Context, title string, pages ...page) {
	native.Column(c).FillWidth().Gap(2).Margin(9, 0, 0).Children(func() {
		native.Text(c, i18n.Text(title)).FontSize(10).TextColor(a.palette.muted).PaddingX(12).Height(17)
		for _, id := range pages {
			for _, destination := range destinations {
				if destination.id == id {
					a.navItem(c, destination)
				}
			}
		}
	})
}

func (a *app) navItem(c *native.Context, d destination) {
	p := a.palette
	bg := native.Transparent
	fg := p.text
	iconColor := p.semantic(d.id)
	selected := a.page == d.id
	if selected {
		bg = p.tint
		iconColor = p.accent
	}
	b := native.ButtonBase(c.Key(string(d.id))).FillWidth().Height(32).Radius(6).PaddingX(12).Gap(10).Justify(native.Start).Background(bg).Disabled(a.busy || a.uninstall != nil).Label(i18n.Text(d.title)).AccessSelected(selected).Transition(colorTransition)
	hovered := b.Hovered() && !selected
	if hovered {
		b.Background(p.card)
	}
	reduced := c.Preferences().ReduceMotion
	b.Children(func() {
		// The selection pill grows from the row's middle when the page
		// changes; it is a finite, keyed animation that settles at rest.
		height := float32(0)
		if selected {
			height = 16
		}
		if !reduced {
			height = b.AnimateTo("nav-indicator", height, native.Animation{Duration: 280 * time.Millisecond, Ease: easeOutBack})
		}
		if height > .5 {
			native.Box(c).Absolute().Left(3).Top((32 - height) / 2).Width(3).Height(height).Radius(1.5).Background(p.accent)
		}
		icon := a.icon(c, d.symbol, 18, iconColor)
		if !reduced {
			scale := float32(1)
			if hovered {
				scale = 1.1
			}
			scale = icon.AnimateTo("nav-icon", scale, interactionAnimation)
			icon.Scale(scale, scale)
		}
		label := native.Text(c, i18n.Text(d.title)).FontSize(13).TextColor(fg)
		if selected {
			label.Bold()
		}
	})
	if b.Clicked() {
		a.navigate(d.id)
	}
}

func (a *app) heading(c *native.Context, d destination) {
	p := a.palette
	native.Column(c).Gap(6).Children(func() {
		native.Text(c, i18n.Text(d.title)).FontSize(24).Bold().TextColor(p.text)
		if d.description != "" {
			native.Text(c, i18n.Text(d.description)).FontSize(13).TextColor(p.muted)
		}
	})
}

func (a *app) diskCard(c *native.Context) {
	p := a.palette
	a.panel(native.Column(c).Width(220).Shrink(0).Height(204).Padding(20).Gap(10)).Children(func() {
		native.Row(c).Gap(8).AlignItems(native.Center).Children(func() {
			a.icon(c, "disk", 18, p.muted)
			native.Text(c, i18n.T("this_mac")).FontSize(12).TextColor(p.muted)
		})
		native.Spacer(c)
		if a.disk.Total > 0 {
			native.Text(c, i18n.Text(system.Bytes(int64(a.disk.Available)))).FontSize(29).Bold()
			native.Text(c, i18n.T("available")).FontSize(11).TextColor(p.muted)
		} else {
			label := "读取中…"
			if a.diskError != "" {
				label = "暂不可用"
			}
			native.Text(c, i18n.Text(label)).FontSize(16).TextColor(p.muted).Tooltip(i18n.Text(a.diskError))
		}
		native.Spacer(c)
		ratio := float32(0)
		if a.disk.Total > 0 {
			ratio = 1 - float32(a.disk.Available)/float32(a.disk.Total)
		}
		native.Box(c).FillWidth().Height(5).Radius(3).Background(p.soft).Children(func() {
			native.Box(c).WidthPercent(max(0, min(100, ratio*100))).Height(5).Radius(3).Background(p.accent.Mix(p.card, .2))
		})
		if a.disk.Total > 0 {
			native.Text(c, i18n.Text("共 "+system.Bytes(int64(a.disk.Total)))).FontSize(11).TextColor(p.muted).Tooltip(i18n.Text("已用 " + system.Bytes(int64(a.disk.Total-a.disk.Available))))
		}
	})
}

func (a *app) shortcutCard(c *native.Context, symbol, title string, to page) {
	p := a.palette
	b := a.panel(native.ButtonBase(c.Key("quick-" + string(to))).Grow(1).MinWidth(0).Height(124).Padding(18).Disabled(a.busy).Label(i18n.Text(title + "快捷入口")))
	if b.Hovered() {
		b.Background(p.soft).BorderColor(p.accent.Mix(p.border, 0.6))
	}
	b.Children(func() {
		native.Column(c).FillWidth().Gap(16).Children(func() {
			a.icon(c, symbol, 23, p.accent)
			native.Row(c).FillWidth().AlignItems(native.Center).Children(func() {
				native.Text(c, i18n.Text(title)).FontSize(13).Bold()
				native.Spacer(c)
				a.icon(c, "arrow", 13, p.muted)
			})
		})
	})
	if b.Clicked() {
		a.navigate(to)
	}
}

func (a *app) emptyState(c *native.Context, title, detail string) {
	p := a.palette
	symbol := "search"
	if !a.pages[a.page].scanned {
		for _, d := range destinations {
			if d.id == a.page {
				symbol = d.symbol
				break
			}
		}
	}
	native.Column(c).Grow(1).FillWidth().Center().Gap(14).Children(func() {
		a.sceneIllustration(c, symbol, 280, 192)
		native.Text(c, i18n.Text(title)).FontSize(17).Bold()
		native.Text(c, i18n.Text(detail)).MaxWidth(440).TextAlign(native.Center).TextColor(p.muted).FontSize(12)
	})
}

func initialDescription(p page) string {
	switch p {
	case page(scan.Smart):
		return "查找常用应用缓存、日志和 Xcode 构建缓存。近期修改的按设置留下。"
	case page(scan.Deep):
		return "检查开发工具缓存、默认和登记项目的产物、应用残留，以及下载和桌面的旧安装包"
	case page(scan.Applications):
		return "查看本机应用，卸载时可一并整理关联文件"
	case page(scan.Startup):
		return "管理启动配置。系统项在系统设置中更改。"
	case page(scan.Duplicates):
		return "查找内容相同的文件，每组保留一份"
	case page(scan.Space):
		return "按文件与文件夹查看占用空间"
	case page(scan.Trash):
		return "查看当前用户废纸篓里的文件。永久删除需要再次确认。"
	default:
		return "选择目录，查找需要整理的文件"
	}
}
