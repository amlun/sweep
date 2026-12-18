package ui

import (
	"context"
	"strings"
	"time"

	"github.com/amlun/sweep/internal/i18n"
	"github.com/amlun/sweep/internal/scan"
	"github.com/amlun/sweep/internal/system"
	"github.com/egoist/mygo"
	native "github.com/egoist/mygo/ui"
)

const fullDiskAccessURL = "x-apple.systempreferences:com.apple.preference.security?Privacy_AllFiles"

func (a *app) trashPermissionNotice(c *native.Context, d *pageData) {
	native.Row(c).FillWidth().Gap(12).AlignItems(native.Center).Children(func() {
		native.Text(c, i18n.T("privacy_security_full_disk_access")).Grow(1).MinWidth(0).MaxLines(1).FontSize(11).TextColor(a.palette.muted).Tooltip(i18n.Text(strings.Join(d.result.Warnings, "\n") + "\n用 go run 或开发模式启动时，也要给终端或开发工具授权。"))
		if native.Button(c, i18n.T("open_permission_settings")).FontSize(12).Disabled(a.busy).Clicked() {
			if err := mygo.Shell.OpenExternal(fullDiskAccessURL); err != nil {
				a.message = "无法打开系统设置：" + err.Error()
				a.logOpen("full-disk-access", err)
			}
		}
	})
	if a.message != "" && !strings.HasPrefix(a.message, "扫描用时 ") {
		native.Text(c, i18n.Text(a.message)).FontSize(11).TextColor(a.palette.muted).MaxLines(1).Tooltip(i18n.Text(a.message))
	} else if d.needsRescan() {
		native.Text(c, i18n.T("scan_again_before_cleaning")).FontSize(11).TextColor(a.palette.muted).MaxLines(1)
	}
}

func canEmptyAll(d *pageData) bool {
	return d.scanned && len(d.result.Entries) > 0 && !d.needsRescan() && !d.result.Truncated && d.result.Skipped == 0 && strings.TrimSpace(d.query) == "" && d.category == ""
}

func (a *app) trashFooter(c *native.Context, d *pageData) {
	native.Row(c).FillWidth().Gap(10).AlignItems(native.Center).Children(func() {
		if native.Button(c, i18n.T("select_all")).Tooltip(i18n.T("select_current_filter_results")).FontSize(12).Disabled(a.busy || d.needsRescan()).Clicked() {
			for _, i := range d.visible {
				d.selected[i] = true
			}
			d.recount()
		}
		if native.Button(c, i18n.T("clear_selection")).FontSize(11).Disabled(a.busy || d.count == 0).Clicked() {
			clear(d.selected)
			d.recount()
		}
		if native.Button(c, i18n.T("empty_all")).FontSize(11).Disabled(a.busy || a.configProblem != "" || !canEmptyAll(d)).Tooltip(i18n.T("permanently_delete_every_item_from_this_complete_scan_unavailabl")).Clicked() {
			a.emptyTrash(true)
		}
		native.Spacer(c)
		label := i18n.T("d_items", len(d.visible))
		if d.count > 0 {
			label = i18n.T("selected_d_items_s", d.count, system.Bytes(d.bytes))
			if d.hiddenSelected > 0 {
				label += i18n.T("d_outside_filter", d.hiddenSelected)
			}
		}
		native.Text(c, i18n.Text(label)).MinWidth(0).FontSize(11).TextColor(a.palette.muted).MaxLines(1).Tooltip(i18n.Text(label + "\n" + a.message))
		b := native.Button(c, i18n.T("delete_selected_permanently")).Height(40).PaddingX(16).Radius(9).Border(0, native.Transparent).Disabled(a.busy || a.configProblem != "" || d.count == 0 || d.needsRescan())
		color := native.Hex("#b93c43")
		text := native.Hex("#ffffff")
		if a.themeDark {
			color = native.Hex("#f0a1a5")
			text = a.palette.bg
		}
		if b.Hovered() {
			color = color.Mix(a.palette.text, .12)
		}
		b.Background(color).TextColor(text)
		if b.Clicked() {
			a.emptyTrash(false)
		}
	})
}

func trashConfirmation(entries []scan.Entry, all bool) confirmationOptions {
	var bytes int64
	for _, e := range entries {
		bytes += e.Size
	}
	detail := i18n.T("only_the_current_user_s_trash_is_handled_not_external_disks_perm")
	message := i18n.T("permanently_delete_the_selected_d_items_s", len(entries), system.Bytes(bytes))
	if all {
		message = i18n.T("permanently_delete_all_d_items_from_this_scan_s", len(entries), system.Bytes(bytes))
	}
	return confirmationOptions{Items: operationTargets(entries), MessageOptions: mygo.MessageOptions{Type: mygo.MessageWarning, Title: i18n.T("confirm_emptying_trash"), Message: message, Detail: detail, Buttons: []string{i18n.T("cancel"), i18n.T("delete_permanently")}, DefaultButton: 0, CancelButton: 0, DestructiveButtons: []int{1}}}
}

func (a *app) emptyTrash(all bool) {
	d := a.pages[page(scan.Trash)]
	if a.busy || a.choosingDirectory || a.page != page(scan.Trash) || a.configProblem != "" || !d.scanned || d.needsRescan() {
		return
	}
	if all && !canEmptyAll(d) {
		return
	}
	var entries []scan.Entry
	for i, e := range d.result.Entries {
		if all || d.selected[i] {
			entries = append(entries, e)
		}
	}
	if len(entries) == 0 {
		return
	}
	options := trashConfirmation(entries, all)
	protected := append([]string(nil), a.config.ProtectedPaths...)
	a.message = ""
	a.openConfirmation(options, "等待清理确认", func(ctx context.Context) {
		a.logTrashStart(len(entries))
		a.post(func() { a.progress = scan.Progress{Phase: "清理废纸篓"} })
		last := time.Time{}
		report := scan.EmptyTrash(ctx, a.home, entries, protected, func(p scan.Progress) {
			if time.Since(last) >= 150*time.Millisecond {
				a.post(func() { a.progress = p })
				last = time.Now()
			}
		})
		a.post(func() {
			a.busy = false
			a.cancel = nil
			a.logTrash(report)
			a.operation = newOperationReview(page(scan.Trash), "废纸篓清理结果", "已删除", operationTargets(entries), report.Removed, report.Failed, report.Canceled)
			d.dropEntries(report.Removed)
			d.stale = report.Canceled || len(report.Failed) > 0
			a.markPagesStale(page(scan.Trash), page(scan.Applications))
			a.message = i18n.T("permanently_deleted_d_items_s_removed", len(report.Removed), system.Bytes(report.Bytes))
			if len(report.Failed) > 0 {
				a.message += i18n.T("d_incomplete_s", len(report.Failed), report.Failed[0])
			}
			if report.Canceled {
				a.message += i18n.T("stopped")
			}
			a.message += i18n.T("refresh_to_see_remaining_items")
			a.refreshDisk()
		})
	})
}
