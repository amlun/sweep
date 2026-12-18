package ui

import (
	"fmt"

	"github.com/amlun/sweep/internal/i18n"
	"github.com/amlun/sweep/internal/scan"
	"github.com/amlun/sweep/internal/settings"
	"github.com/egoist/mygo"
	native "github.com/egoist/mygo/ui"
)

func (a *app) preferences(c *native.Context) {
	p := a.palette
	native.Row(c).FillWidth().AlignItems(native.Center).Gap(10).Children(func() {
		native.Column(c).Grow(1).MinWidth(0).Children(func() {
			a.heading(c, destination{id: settingsPage, title: "设置", description: ""})
		})
		status := "更改会自动保存"
		dot := p.accent
		if a.configProblem != "" {
			status = "设置异常，修改已暂停"
			dot = p.amber
		} else if a.busy {
			status = "操作进行中…"
			dot = p.muted
		}
		native.Row(c).Height(28).PaddingX(11).Gap(7).Radius(14).Background(dot.Alpha(.11)).AlignItems(native.Center).Transition(colorTransition).Children(func() {
			native.Box(c).Size(7, 7).Shrink(0).Radius(3.5).Background(dot).Transition(colorTransition)
			native.Text(c, i18n.Text(status)).FontSize(11).TextColor(p.text)
		})
	})
	native.Row(c).Gap(2).Padding(3).Background(p.soft).Radius(10).Label(i18n.T("settings_section_navigation")).Children(func() {
		for _, section := range settingsSections {
			b := native.ButtonBase(c.Key("settings-jump-" + section.key)).Height(28).PaddingX(11).Gap(6).Radius(7).AlignItems(native.Center).Label(i18n.Text("定位到" + section.title))
			hovered := b.Hovered()
			if hovered {
				b.Background(p.card)
			}
			a.pressFeedback(c, b)
			b.Children(func() {
				a.icon(c, section.symbol, 14, a.sectionColor(section.key))
				native.Text(c, i18n.Text(section.title)).FontSize(12).TextColor(p.text)
			})
			if b.Clicked() {
				a.settingsJump = section.key
			}
		}
	})
	native.Scroll(c.Key("settings-content")).Grow(1).FillWidth().MinHeight(0).Children(func() {
		native.Column(c).FillWidth().Shrink(0).Gap(10).Padding(0, 0, 8).Children(func() { a.preferenceSections(c) })
	})
}

var settingsSections = []struct{ key, title, symbol string }{
	{"general", "通用", "settings"}, {"scan", "扫描条件", "search"}, {"storage", "存储目录", "folder"},
	{"protection", "保护清单", "shield"}, {"rules", "清理规则", "file"},
}

func (a *app) sectionColor(key string) native.Color {
	p := a.palette
	switch key {
	case "scan":
		return p.blue
	case "storage":
		return p.amber
	case "protection":
		return p.green
	case "rules":
		return p.violet
	default:
		return p.accent
	}
}

// settingsGroup holds one section's rows in a single quiet card; rows inside
// are separated by hairlines instead of each row drawing its own frame.
func (a *app) settingsGroup(c *native.Context, e native.Element, rows func()) {
	a.panel(e.FillWidth().Shrink(0).PaddingX(16)).Children(func() {
		outer := a.settingsGroupRow
		a.settingsGroupRow = 0
		rows()
		a.settingsGroupRow = outer
	})
}

// settingsDivider returns the top hairline for every row after the first.
func (a *app) settingsDivider(e native.Element) native.Element {
	if a.settingsGroupRow > 0 {
		e.BorderWidth(1, 0, 0, 0).BorderColor(a.palette.border)
	}
	a.settingsGroupRow++
	return e
}

func (a *app) preferenceSections(c *native.Context) {
	if a.configProblem != "" {
		if native.Button(c, i18n.T("reload_settings")).Disabled(a.busy).Clicked() {
			a.busy = true
			path := a.configPath
			go func() {
				config, err := settings.Load(path)
				a.post(func() {
					a.busy = false
					if err != nil {
						a.configProblem = err.Error()
						a.logError("settings.reload", err)
						return
					}
					a.config = config
					mygo.Theme.SetSource(mygo.ThemeSource(config.Appearance))
					a.configProblem = ""
					a.pruneProtectedEntries()
					a.markPagesStale(page(scan.Applications))
					a.message = "设置已重新读取"
				})
			}()
		}
	}
	a.preferenceSectionHeader(c, "general", "通用", "")
	a.settingsGroup(c, native.Column(c), func() {
		native.Column(c).FillWidth().Disabled(a.busy || a.configProblem != "").Children(func() {
			a.settingRow(c, "外观", "", func() {
				for _, option := range []struct{ value, label string }{{"system", "跟随系统"}, {"light", "浅色"}, {"dark", "深色"}} {
					b := a.preferenceOption(c, "appearance-"+option.value, option.label, a.config.Appearance == option.value)
					if b.Clicked() && a.config.Appearance != option.value {
						a.config.Appearance = option.value
						if a.win != nil {
							mygo.Theme.SetSource(mygo.ThemeSource(option.value))
						}
						a.saveConfig()
					}
				}
			})
		})
		a.softwareUpdateSettings(c)
		a.feedbackSettings(c)
	})
	a.preferenceSectionHeader(c, "scan", "扫描条件", "修改条件后，已有结果需要重新扫描")
	a.settingsGroup(c, native.Column(c).Disabled(a.busy || a.configProblem != ""), func() {
		a.settingRow(c, "大型文件", "", func() {
			for _, size := range []int{50, 100, 500} {
				b := a.preferenceOption(c, fmt.Sprint("size-", size), fmt.Sprintf("%d MB", size), a.config.MinSizeMB == size)
				if b.Clicked() && a.config.MinSizeMB != size {
					a.config.MinSizeMB = size
					a.markPageStale(page(scan.Large))
					a.saveConfig()
				}
			}
		})
		a.settingRow(c, "陈旧文件", "", func() {
			for _, days := range []int{90, 180, 365} {
				b := a.preferenceOption(c, fmt.Sprint("old-", days), fmt.Sprintf("%d 天", days), a.config.OldDays == days)
				if b.Clicked() && a.config.OldDays != days {
					a.config.OldDays = days
					a.markPageStale(page(scan.Old))
					a.saveConfig()
				}
			}
		})
		a.settingRow(c, "缓存保护", "所选天数内修改的缓存会留下；AI 会话至少保留 90 天", func() {
			for _, days := range []int{1, 7, 30} {
				b := a.preferenceOption(c, fmt.Sprint("cache-", days), fmt.Sprintf("%d 天", days), a.config.CacheDays == days)
				if b.Clicked() && a.config.CacheDays != days {
					a.config.CacheDays = days
					a.markPageStale(page(scan.Smart))
					a.markPageStale(page(scan.Deep))
					a.markPageStale(page(scan.AI))
					a.saveConfig()
				}
			}
		})
	})
	a.preferenceSectionHeader(c, "storage", "存储目录", "指定项目范围与 AI 工具的数据位置")
	a.settingsGroup(c, native.Column(c), func() {
		native.Column(c).FillWidth().Disabled(a.busy || a.configProblem != "").Children(func() { a.projectSettingRow(c) })
		a.projectRootList(c)
		a.aiStorageSettings(c)
	})
	a.protectionSettings(c)
	a.ruleSettings(c)
}

// Section navigation moves focus and reveals a heading once. Headings are not
// regular Tab stops; Tab continues with the section's controls after a jump.
func (a *app) preferenceSectionHeader(c *native.Context, key, title, description string) {
	symbol := "settings"
	for _, section := range settingsSections {
		if section.key == key {
			symbol = section.symbol
		}
	}
	h := native.Row(c.Key("settings-section-"+key)).TabStop(false).Label(i18n.Text(title+"设置分区")).FillWidth().Gap(10).AlignItems(native.Center).Margin(14, 0, 0).PaddingX(2).Children(func() {
		a.iconBadge(c, symbol, 28, a.sectionColor(key))
		native.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			native.Text(c, i18n.Text(title)).FontSize(14).Bold().TextColor(a.palette.text)
			if description != "" {
				native.Text(c, i18n.Text(description)).FillWidth().FontSize(11).TextColor(a.palette.muted)
			}
		})
	})
	if a.settingsJump == key {
		h.Focus(native.FocusOptions{PreventScroll: true})
		h.ScrollIntoView(native.ScrollIntoViewOptions{Block: native.ScrollStart})
		a.settingsJump = ""
	}
}

func (a *app) settingRow(c *native.Context, title, description string, controls func()) {
	a.settingRowWithAction(c, title, description, controls, nil)
}

// settingRowWithAction keeps an action button outside the segmented options,
// so it does not read as one of the choices.
func (a *app) settingRowWithAction(c *native.Context, title, description string, controls, action func()) {
	p := a.palette
	a.settingsDivider(native.Row(c).FillWidth().MinHeight(68).PaddingY(12)).Gap(16).AlignItems(native.Center).Children(func() {
		native.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
			native.Text(c, i18n.Text(title)).FontSize(13).Bold()
			if description != "" {
				native.Text(c, i18n.Text(description)).FillWidth().FontSize(11).TextColor(p.muted).MaxLines(2)
			}
		})
		native.Row(c).Gap(2).Padding(3).Background(p.soft).Radius(9).Children(controls)
		if action != nil {
			action()
		}
	})
}

func (a *app) preferenceOption(c *native.Context, key, label string, selected bool) native.Element {
	p := a.palette
	b := native.ButtonBase(c.Key(key)).Height(29).MinWidth(65).PaddingX(10).Radius(6).Label(i18n.Text(label)).AccessSelected(selected)
	color := p.muted
	if selected {
		b.Background(p.card).Border(1, p.border).Shadow(0, 1, 3, 0, native.Hex("#000000").Alpha(.06))
		color = p.text
	} else if b.Hovered() {
		b.Background(p.border)
	}
	b.Transition(colorTransition).Children(func() { native.Text(c, i18n.Text(label)).FontSize(12).TextColor(color) })
	return b
}
