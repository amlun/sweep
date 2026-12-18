package ui

import (
	"strings"

	"github.com/egoist/mygo"

	"github.com/amlun/sweep/internal/i18n"
	native "github.com/egoist/mygo/ui"
)

func (a *app) scanPermissionNotice(c *native.Context, d *pageData) {
	const guidance = "部分位置因权限限制未扫描。在系统设置的“隐私与安全性 → 完全磁盘访问权限”中开启 Sweep，退出后重新打开并重新扫描。用 go run 或开发模式启动时，也要给终端或开发工具授权。"
	detail := guidance
	if len(d.result.Warnings) > 0 {
		detail += "\n" + strings.Join(d.result.Warnings, "\n")
	}
	native.Row(c).FillWidth().Gap(12).AlignItems(native.Center).Children(func() {
		native.Text(c, i18n.T("some_locations_were_not_scanned_due_to_permissions_full_disk_acc")).Grow(1).MinWidth(0).MaxLines(1).FontSize(11).TextColor(a.palette.muted).Tooltip(i18n.Text(detail))
		if native.Button(c, i18n.T("open_permission_settings")).FontSize(12).Disabled(a.busy).Tooltip(i18n.Text(guidance)).Clicked() {
			if err := mygo.Shell.OpenExternal(fullDiskAccessURL); err != nil {
				a.message = "无法打开系统设置：" + err.Error()
				a.logOpen("full-disk-access", err)
			}
		}
	})
}
