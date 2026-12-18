package ui

import (
	"fmt"

	"github.com/amlun/sweep/internal/i18n"
	"github.com/amlun/sweep/internal/scan"
	"github.com/amlun/sweep/internal/system"
	"github.com/egoist/mygo"
	native "github.com/egoist/mygo/ui"
)

func resultNote(current page, e scan.Entry) string {
	if current == page(scan.Old) && !e.Modified.IsZero() {
		return "最后修改：" + e.Modified.Local().Format("2006-01-02 15:04")
	}
	return e.Note
}

func (a *app) resultList(c *native.Context, d *pageData) {
	if cleanupPage(a.page) {
		a.cleanupList(c, d)
		return
	}
	if a.page == page(scan.Startup) && len(d.visible) > 0 {
		a.startupList(c, d)
		return
	}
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
		i := d.visible[row]
		e := d.result.Entries[i]
		native.Row(c).Key("result-row-"+e.Path).FillWidth().MinHeight(68).Padding(11, 14).Gap(12).AlignItems(native.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.border).Transition(colorTransition).Children(func() {
			if e.Removable || e.PolicyKept() || e.ConfirmedHold() {
				if native.Checkbox(c.Key("select-"+e.Path), &d.selected[i], "").Label(i18n.Text("选择 " + e.Name)).Disabled(a.busy || d.needsRescan() || a.retention != nil).Changed() {
					a.notePolicySelection(d, i)
					d.recount()
				}
			}
			symbol := "file"
			if e.Directory {
				symbol = "folder"
			}
			if a.page == page(scan.Applications) {
				symbol = "apps"
			}
			if a.page == page(scan.Applications) {
				a.applicationIcon(c, e)
				a.applicationRunningDot(c, e.Path)
			} else {
				a.icon(c, symbol, 21, p.categoryColor(e.Category))
			}
			native.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
				native.Text(c, i18n.Text(e.Name)).FillWidth().FontSize(13).Bold().MaxLines(1).Tooltip(i18n.Text(e.Name))
				note := resultNote(a.page, e)
				detail := e.Path + "\n" + note
				if e.RuleName != "" {
					detail += i18n.T("source") + i18n.Text(e.RuleName)
				}
				native.Text(c, displayPath(e.Path, a.home)).FillWidth().FontSize(11).TextColor(p.muted).MaxLines(1).TruncateMiddle().Tooltip(i18n.Text(detail))
				if note != "" {
					if e.Keep != nil {
						note = "保留副本：" + displayPath(e.Keep.Path, a.home)
					}
					native.Text(c, i18n.Text(note)).FillWidth().FontSize(11).TextColor(p.muted).MaxLines(2).Tooltip(i18n.Text(detail))
				}
			})
			native.Column(c).Width(103).Gap(5).AlignItems(native.End).Children(func() {
				label := system.Bytes(e.Size)
				if d.scope == scan.KnownLocationsScope {
					label = spaceSize(e)
				}
				native.Text(c, i18n.Text(label)).FontSize(13).Bold()
				if a.page == page(scan.Applications) && e.Version != "" {
					native.Text(c, i18n.Text(e.Version)).FillWidth().FontSize(10).TextColor(p.muted).MaxLines(1).Tooltip(i18n.Text(e.Version))
				}
			})
			if d.scope == scan.KnownLocationsScope && e.Directory {
				if native.Button(c.Key("analyze-"+e.Path), i18n.T("analyze")).FontSize(11).Border(0, native.Transparent).Background(native.Transparent).Tooltip(i18n.T("analyze_disk_usage_of_this_folder")).Disabled(a.busy).Clicked() {
					a.openSpace(e.Path)
				}
			}
			if native.Button(c.Key("reveal-"+e.Path), i18n.T("show")).FontSize(11).Border(0, native.Transparent).Background(native.Transparent).Tooltip(i18n.T("show_in_finder")).Disabled(a.busy).Clicked() {
				mygo.Shell.ShowItemInFolder(e.Path)
			}
		})
	}).Grow(1).MinHeight(0).FillWidth()
}

func (a *app) resultFooter(c *native.Context, d *pageData) {
	if a.page == page(scan.Trash) {
		a.trashFooter(c, d)
		return
	}
	p := a.palette
	native.Row(c).FillWidth().Gap(10).AlignItems(native.Center).Children(func() {
		readOnly := a.page == page(scan.Space) || a.page == page(scan.Startup)
		if !readOnly {
			if a.page == page(scan.Smart) || a.page == page(scan.Deep) {
				if native.Button(c, i18n.T("protect_selected")).FontSize(11).Disabled(a.busy || a.configProblem != "" || d.count == 0 || d.needsRescan() || len(a.config.ProtectedPaths) >= 1000).Clicked() {
					a.protectSelected(d)
				}
			}
			if native.Button(c, i18n.T("select_all")).Tooltip(i18n.T("select_current_filter_results")).FontSize(12).Disabled(a.busy || d.needsRescan() || a.retention != nil || d.selectable == 0).Clicked() {
				var held []int
				for _, i := range d.visible {
					e := d.result.Entries[i]
					if e.Removable {
						d.selected[i] = true
					} else if e.PolicyKept() {
						held = append(held, i)
					}
				}
				d.recount()
				a.askRetention(d, held)
			}
			if native.Button(c, i18n.T("clear_selection")).FontSize(11).Disabled(a.busy || d.count == 0).Clicked() {
				clear(d.selected)
				for i := range d.result.Entries {
					d.result.Entries[i].Override = false
				}
				d.recount()
			}
		}
		if readOnly {
			label := ""
			if a.page == page(scan.Space) && d.scope != scan.KnownLocationsScope {
				d.prepareSpace()
				label = "已计量 " + system.Bytes(d.space.bytes)
				if d.query != "" {
					label = "匹配计量 " + system.Bytes(d.space.bytes)
				}
				if d.cached {
					label += " · 缓存 " + d.scannedAt.Format("15:04")
				}
			}
			if label != "" {
				native.Text(c, i18n.Text(label)).FontSize(11).TextColor(p.muted).Tooltip(i18n.Text(a.message))
			}
			native.Spacer(c)
			if notice, detail := a.workflowNoticeText(d); notice != "" {
				native.Text(c, i18n.Text(notice)).MinWidth(0).MaxWidth(360).FontSize(11).TextColor(p.muted).MaxLines(1).Tooltip(i18n.Text(detail))
			}
			if a.page == page(scan.Startup) && native.Button(c, i18n.T("manage_login_items")).Clicked() {
				if err := mygo.Shell.OpenExternal("x-apple.systempreferences:com.apple.LoginItems-Settings.extension"); err != nil {
					a.message = err.Error()
					a.logOpen("login-items", err)
				}
			}
		} else {
			native.Spacer(c)
			summary := fmt.Sprintf("已选 %d 项 · %s", d.count, system.Bytes(d.bytes))
			if d.hiddenSelected > 0 {
				summary += fmt.Sprintf(" · 筛选外 %d 项", d.hiddenSelected)
			}
			if cleanupPage(a.page) {
				d.prepareCleanup()
				summary = fmt.Sprintf("已选 %d 项", d.count)
				if d.cleanup.hiddenSelected > 0 {
					summary += fmt.Sprintf(" · 筛选外 %d 项", d.cleanup.hiddenSelected)
				}
			}
			if d.count == 0 {
				summary = fmt.Sprintf("%d 个项目", len(d.visible))
			}
			// Cleanup pages already count cleanable and kept entries in the toolbar.
			if d.count > 0 {
				native.Text(c, i18n.Text(summary)).MinWidth(0).FontSize(12).TextColor(p.muted).MaxLines(1).Tooltip(i18n.Text(summary + "\n" + a.message))
			}
			label := "移入废纸篓…"
			if a.page == page(scan.Applications) {
				label = "卸载…"
			}
			if a.primary(c, label).Disabled(a.busy || d.count == 0 || d.needsRescan() || a.configProblem != "").Clicked() {
				a.recycle()
			}
		}
	})
}
