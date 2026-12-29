package ui

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/amlun/sweep/internal/i18n"
	"github.com/amlun/sweep/internal/scan"
	"github.com/amlun/sweep/internal/system"
	"github.com/egoist/mygo"
	native "github.com/egoist/mygo/ui"
)

func fileCleanupListPage(p page) bool {
	return p == page(scan.Large) || p == page(scan.Old) || p == page(scan.Duplicates) || p == page(scan.Trash)
}

func resultNote(current page, e scan.Entry) string {
	if current == page(scan.Old) && !e.Modified.IsZero() {
		return "最后修改：" + e.Modified.Local().Format("2006-01-02 15:04")
	}
	if current == page(scan.Large) {
		kind := spaceKind(e)
		if e.Note == "" || e.Note == kind || e.Note == e.Category {
			return ""
		}
	}
	return e.Note
}

type duplicateRow struct {
	keep   string
	index  int
	copies int
}

func duplicateRows(d *pageData) []duplicateRow {
	order := make([]string, 0)
	groups := map[string][]int{}
	for _, i := range d.visible {
		e := d.result.Entries[i]
		keep := e.Path
		if e.Keep != nil && e.Keep.Path != "" {
			keep = e.Keep.Path
		}
		if _, ok := groups[keep]; !ok {
			order = append(order, keep)
		}
		groups[keep] = append(groups[keep], i)
	}
	rows := make([]duplicateRow, 0, len(d.visible)+len(order))
	for _, keep := range order {
		indices := groups[keep]
		rows = append(rows, duplicateRow{keep: keep, index: -1, copies: len(indices)})
		for _, i := range indices {
			rows = append(rows, duplicateRow{keep: keep, index: i, copies: len(indices)})
		}
	}
	return rows
}

func (a *app) resultList(c *native.Context, d *pageData) {
	if cleanupPage(a.page) {
		a.cleanupList(c, d)
		return
	}
	if fileCleanupListPage(a.page) {
		a.fileCleanupList(c, d)
		return
	}
	if a.page == page(scan.Startup) && len(d.visible) > 0 {
		a.startupList(c, d)
		return
	}
	if a.page == page(scan.Applications) {
		a.applicationList(c, d)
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
	grouped := a.page == page(scan.Duplicates)
	rows := []duplicateRow(nil)
	count := len(d.visible)
	if grouped {
		rows = duplicateRows(d)
		count = len(rows)
		d.list.Key = func(i int) any {
			row := rows[i]
			if row.index < 0 {
				return "keep:" + row.keep
			}
			return d.result.Entries[row.index].Path
		}
	} else {
		d.list.Key = func(i int) any { return d.result.Entries[d.visible[i]].Path }
	}
	native.List(c, &d.list, count, func(row int) {
		if grouped && rows[row].index < 0 {
			keep := rows[row].keep
			native.Row(c).Key("duplicate-group-"+keep).FillWidth().MinHeight(44).Padding(8, 14).Gap(12).AlignItems(native.Center).Background(p.wash(p.muted)).BorderWidth(0, 0, 1, 0).BorderColor(p.border).Children(func() {
				a.icon(c, "copy", 16, p.categoryColor("重复文件"))
				native.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
					native.Text(c, i18n.T("kept_copy_d_duplicates", filepath.Base(keep), rows[row].copies)).FontSize(13).Bold().MaxLines(1).Tooltip(i18n.Text(keep))
					native.Text(c, displayPath(keep, a.home)).FillWidth().FontSize(11).TextColor(p.muted).MaxLines(1).TruncateMiddle().Tooltip(i18n.Text(keep))
				})
			})
			return
		}
		i := row
		if grouped {
			i = rows[row].index
		} else {
			i = d.visible[row]
		}
		e := d.result.Entries[i]
		minHeight := float32(56)
		if a.page == page(scan.Old) || (e.Keep != nil && !grouped) {
			minHeight = 64
		}
		item := native.Row(c).Key("result-row-" + e.Path)
		switch a.page {
		case page(scan.Large), page(scan.Old), page(scan.Duplicates):
			item.ContextMenu(a.recycleMenu(d, i))
		}
		item.FillWidth().MinHeight(minHeight).Padding(8, 14).Gap(12).AlignItems(native.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.border).Transition(colorTransition).Children(func() {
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
			a.icon(c, symbol, 21, p.categoryColor(e.Category))
			native.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
				native.Text(c, i18n.Text(e.Name)).FillWidth().FontSize(13).Bold().MaxLines(1).Tooltip(i18n.Text(e.Name))
				note := resultNote(a.page, e)
				detail := e.Path
				if note != "" {
					detail += "\n" + note
				}
				if a.page == page(scan.Large) {
					detail += "\n" + spaceKind(e)
				}
				if e.RuleName != "" {
					detail += i18n.T("source") + i18n.Text(e.RuleName)
				}
				native.Text(c, displayPath(e.Path, a.home)).FillWidth().FontSize(11).TextColor(p.muted).MaxLines(1).TruncateMiddle().Tooltip(i18n.Text(detail))
				if note != "" {
					if e.Keep != nil {
						note = "保留副本：" + displayPath(e.Keep.Path, a.home)
					}
					if !(grouped && e.Keep != nil) {
						native.Text(c, i18n.Text(note)).FillWidth().FontSize(11).TextColor(p.muted).MaxLines(2).Tooltip(i18n.Text(detail))
					}
				}
			})
			native.Column(c).Width(103).Gap(5).AlignItems(native.End).Children(func() {
				label := system.Bytes(e.Size)
				if d.scope == scan.KnownLocationsScope {
					label = spaceSize(e)
				}
				native.Text(c, i18n.Text(label)).FontSize(13).Bold()
			})
			if d.scope == scan.KnownLocationsScope && e.Directory {
				if native.Button(c.Key("analyze-"+e.Path), i18n.T("analyze")).FontSize(11).Border(0, native.Transparent).Background(native.Transparent).Tooltip(i18n.T("analyze_disk_usage_of_this_folder")).Disabled(a.busy).Clicked() {
					a.openSpace(e.Path)
				}
			}
			a.revealButton(c, "reveal-"+e.Path, e.Path)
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
			if cleanupPage(a.page) || fileCleanupListPage(a.page) || a.page == page(scan.Applications) {
				summary = fmt.Sprintf("已选 %d 项", d.count)
				hidden := d.hiddenSelected
				if cleanupPage(a.page) {
					d.prepareCleanup()
					hidden = d.cleanup.hiddenSelected
				}
				if hidden > 0 {
					summary += fmt.Sprintf(" · 筛选外 %d 项", hidden)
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

func fileCleanupHeadline(p page) string {
	if p == page(scan.Trash) {
		return i18n.T("trash")
	}
	return i18n.T("removable")
}

func fileCleanupVisibleBytes(d *pageData) int64 {
	var bytes int64
	for _, i := range d.visible {
		bytes += d.result.Entries[i].Size
	}
	return bytes
}

func (a *app) fileCleanupToolbar(c *native.Context, d *pageData) {
	p := a.palette
	native.Row(c).FillWidth().Height(76).Gap(20).AlignItems(native.Center).BorderWidth(1, 0, 1, 0).BorderColor(p.border).Children(func() {
		headline, value := fileCleanupHeadline(a.page), system.Bytes(fileCleanupVisibleBytes(d))
		if d.count > 0 {
			headline, value = i18n.T("cleanup_selected"), system.Bytes(d.bytes)
		}
		native.Column(c).Gap(4).Children(func() {
			native.Text(c, headline).FontSize(11).TextColor(p.muted)
			numericTransition(c, native.Text(c, i18n.Text(value)).FontSize(24).Bold().TextColor(p.accent).Tooltip(i18n.T("logical_size_emptying_trash_is_required_to_free_space_after_movi")))
		})
		native.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
			label := i18n.T("d_items_2", len(d.visible))
			if d.count > 0 {
				label = fileCleanupHeadline(a.page) + " " + system.Bytes(fileCleanupVisibleBytes(d)) + " · " + label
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

func fileCleanupSecondary(current page, e scan.Entry, home string) string {
	path := displayPath(e.Path, home)
	category := e.Category
	if category == "" || category == fileCleanupPageCategory(current) {
		return path
	}
	return i18n.Text(category) + " · " + path
}

func fileCleanupPageCategory(current page) string {
	switch current {
	case page(scan.Large):
		return "大型文件"
	case page(scan.Old):
		return "陈旧文件"
	case page(scan.Duplicates):
		return "重复文件"
	case page(scan.Trash):
		return "废纸篓"
	default:
		return ""
	}
}

func fileCleanupReason(current page, e scan.Entry) string {
	if current == page(scan.Old) && !e.Modified.IsZero() {
		return i18n.T("last_modified") + " " + e.Modified.Local().Format("2006-01-02")
	}
	if current == page(scan.Large) {
		return cleanupDisplayReason(resultNote(current, e))
	}
	reason := e.Note
	if e.PolicyHold != "" {
		reason = e.PolicyHold
	}
	return cleanupDisplayReason(reason)
}

func (a *app) fileCleanupList(c *native.Context, d *pageData) {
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
	grouped := a.page == page(scan.Duplicates)
	rows := []duplicateRow(nil)
	count := len(d.visible)
	if grouped {
		rows = duplicateRows(d)
		count = len(rows)
		d.list.Key = func(i int) any {
			row := rows[i]
			if row.index < 0 {
				return "keep:" + row.keep
			}
			return d.result.Entries[row.index].Path
		}
	} else {
		d.list.Key = func(i int) any { return d.result.Entries[d.visible[i]].Path }
	}
	native.List(c, &d.list, count, func(row int) {
		if grouped && rows[row].index < 0 {
			keep := rows[row].keep
			native.Row(c).Key("duplicate-group-"+keep).FillWidth().MinHeight(44).Padding(6, 12).Gap(12).AlignItems(native.Center).Background(p.wash(p.muted)).BorderWidth(0, 0, 1, 0).BorderColor(p.border).Children(func() {
				native.Box(c).Width(16).Shrink(0)
				a.icon(c, "copy", 16, p.categoryColor("重复文件"))
				native.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					native.Text(c, i18n.T("kept_copy_d_duplicates", filepath.Base(keep), rows[row].copies)).FontSize(13).Bold().MaxLines(1).Tooltip(i18n.Text(keep))
					native.Text(c, displayPath(keep, a.home)).FillWidth().FontSize(11).TextColor(p.muted).MaxLines(1).TruncateMiddle().Tooltip(i18n.Text(keep))
				})
			})
			return
		}
		i := row
		if grouped {
			i = rows[row].index
		} else {
			i = d.visible[row]
		}
		a.fileCleanupEntry(c, d, i, grouped)
	}).Grow(1).MinHeight(0).FillWidth()
}

func (a *app) fileCleanupEntry(c *native.Context, d *pageData, i int, grouped bool) {
	e, p := d.result.Entries[i], a.palette
	left := float32(12)
	if grouped {
		left = 28
	}
	item := native.Row(c).Key("result-row-" + e.Path)
	if a.page == page(scan.Large) || a.page == page(scan.Old) || a.page == page(scan.Duplicates) {
		item.ContextMenu(a.recycleMenu(d, i))
	}
	item.FillWidth().MinHeight(44).Padding(4, 12, 4, left).Gap(12).AlignItems(native.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.border).Transition(colorTransition).Children(func() {
		if e.Removable || e.PolicyKept() || e.ConfirmedHold() {
			if native.Checkbox(c.Key("select-"+e.Path), &d.selected[i], "").Label(i18n.Text("选择 " + e.Name)).Disabled(a.busy || d.needsRescan() || a.retention != nil).Changed() {
				a.notePolicySelection(d, i)
				d.recount()
			}
		} else {
			native.Box(c).Width(16).Shrink(0)
		}
		symbol := "file"
		if e.Directory {
			symbol = "folder"
		}
		a.icon(c, symbol, 16, p.categoryColor(e.Category))
		note := resultNote(a.page, e)
		detail := e.Path
		if note != "" {
			detail += "\n" + note
		}
		if a.page == page(scan.Large) {
			detail += "\n" + spaceKind(e)
		}
		if e.RuleName != "" {
			detail += i18n.T("source") + i18n.Text(e.RuleName)
		}
		reason := fileCleanupReason(a.page, e)
		if reason != "" {
			detail += "\n" + reason
		}
		secondary := fileCleanupSecondary(a.page, e, a.home)
		native.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			native.Text(c, i18n.Text(e.Name)).FillWidth().FontSize(13).MaxLines(1).Tooltip(i18n.Text(detail))
			native.Text(c, secondary).FillWidth().FontSize(11).TextColor(p.muted).MaxLines(1).TruncateMiddle().Tooltip(i18n.Text(detail))
		})
		if reason != "" {
			native.Text(c, reason).Width(156).Shrink(0).FontSize(11).TextColor(p.muted).MaxLines(1).TextAlign(native.End).Tooltip(i18n.Text(fallback(note, reason)))
		}
		native.Text(c, i18n.Text(system.Bytes(e.Size))).Width(72).Shrink(0).FontSize(12).TextColor(p.muted).TextAlign(native.End)
		a.revealButton(c, "reveal-"+e.Path, e.Path)
	})
}
