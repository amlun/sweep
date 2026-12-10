package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/amlun/sweep/internal/scan"
	"github.com/amlun/sweep/internal/system"
	"github.com/egoist/mygo"
	native "github.com/egoist/mygo/ui"
)

const fullDiskAccessURL = "x-apple.systempreferences:com.apple.preference.security?Privacy_AllFiles"

func (a *app) trashPermissionNotice(c *native.Context, d *pageData) {
	native.Row(c).FillWidth().Gap(12).AlignItems(native.Center).Children(func() {
		native.Text(c, "隐私与安全性 → 完全磁盘访问权限").Grow(1).MinWidth(0).MaxLines(1).FontSize(11).TextColor(a.palette.muted).Tooltip(strings.Join(d.result.Warnings, "\n") + "\n如使用 go run 或开发模式启动，请同时检查启动终端或开发工具的权限。")
		if native.Button(c, "打开权限设置").FontSize(12).Disabled(a.busy).Clicked() {
			if err := mygo.Shell.OpenExternal(fullDiskAccessURL); err != nil {
				a.message = "无法打开系统设置：" + err.Error()
			}
		}
	})
	if a.message != "" && !strings.HasPrefix(a.message, "扫描用时 ") {
		native.Text(c, a.message).FontSize(11).TextColor(a.palette.muted).MaxLines(1).Tooltip(a.message)
	} else if d.needsRescan() {
		native.Text(c, "请重新扫描后再清理").FontSize(11).TextColor(a.palette.muted).MaxLines(1)
	}
}

func canEmptyAll(d *pageData) bool {
	return d.scanned && len(d.result.Entries) > 0 && !d.needsRescan() && !d.result.Truncated && d.result.Skipped == 0 && strings.TrimSpace(d.query) == "" && d.category == ""
}

func (a *app) trashFooter(c *native.Context, d *pageData) {
	native.Row(c).FillWidth().Gap(10).AlignItems(native.Center).Children(func() {
		if native.Button(c, "全选").Tooltip("选择当前筛选结果").FontSize(12).Disabled(a.busy || d.needsRescan()).Clicked() {
			for _, i := range d.visible {
				d.selected[i] = true
			}
			d.recount()
		}
		if native.Button(c, "取消选择").FontSize(11).Disabled(a.busy || d.count == 0).Clicked() {
			clear(d.selected)
			d.recount()
		}
		if native.Button(c, "清理全部…").FontSize(11).Disabled(a.busy || a.configProblem != "" || !canEmptyAll(d)).Tooltip("永久删除本次完整扫描的全部条目；搜索、部分读取或扫描中断时不可用，保护清单继续生效").Clicked() {
			a.emptyTrash(true)
		}
		native.Spacer(c)
		label := fmt.Sprintf("%d 个项目", len(d.visible))
		if d.count > 0 {
			label = fmt.Sprintf("已选 %d 项 · %s", d.count, system.Bytes(d.bytes))
			if d.hiddenSelected > 0 {
				label += fmt.Sprintf(" · 筛选外 %d 项", d.hiddenSelected)
			}
		}
		native.Text(c, label).MinWidth(0).FontSize(11).TextColor(a.palette.muted).MaxLines(1).Tooltip(label + "\n" + a.message)
		b := native.Button(c, "永久删除所选…").Height(40).PaddingX(16).Radius(9).Border(0, native.Transparent).Disabled(a.busy || a.configProblem != "" || d.count == 0 || d.needsRescan())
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

func trashConfirmation(entries []scan.Entry, all bool) mygo.MessageOptions {
	var bytes int64
	var detail strings.Builder
	for i, e := range entries {
		bytes += e.Size
		if i < 8 {
			detail.WriteString(e.Path + "\n")
		}
	}
	if len(entries) > 8 {
		fmt.Fprintf(&detail, "另有 %d 项，完整条目已在列表中展示。\n", len(entries)-8)
	}
	detail.WriteString("仅处理当前用户的 ~/.Trash，不包含外接磁盘。永久删除后无法从废纸篓恢复。扫描后新增、已变化或受保护的文件将保留。")
	message := fmt.Sprintf("永久删除所选 %d 项（%s）？", len(entries), system.Bytes(bytes))
	if all {
		message = fmt.Sprintf("永久删除本次扫描的全部 %d 项（%s）？", len(entries), system.Bytes(bytes))
	}
	return mygo.MessageOptions{Type: mygo.MessageWarning, Title: "确认清理废纸篓", Message: message, Detail: detail.String(), Buttons: []string{"取消", "永久删除"}, DefaultButton: 0, CancelButton: 0, DestructiveButtons: []int{1}}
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
	options.Parent = a.win
	protected := append([]string(nil), a.config.ProtectedPaths...)
	a.busy = true
	a.message = ""
	a.progress = scan.Progress{Phase: "等待清理确认"}
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	go func() {
		defer cancel()
		answer, err := mygo.Dialog.Message(options)
		if err != nil || answer.Button != 1 || ctx.Err() != nil {
			a.post(func() {
				a.busy = false
				a.cancel = nil
				if err != nil {
					a.message = "无法确认清理：" + err.Error()
				}
			})
			return
		}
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
			a.operation = newOperationReview(page(scan.Trash), "废纸篓清理结果", "已删除", operationTargets(entries), report.Removed, report.Failed, report.Canceled)
			d.dropEntries(report.Removed)
			d.stale = report.Canceled || len(report.Failed) > 0
			a.markPagesStale(page(scan.Trash), page(scan.Applications))
			a.message = fmt.Sprintf("已永久删除 %d 项 · 已删除文件共 %s", len(report.Removed), system.Bytes(report.Bytes))
			if len(report.Failed) > 0 {
				a.message += fmt.Sprintf(" · %d 项未完成：%s", len(report.Failed), report.Failed[0])
			}
			if report.Canceled {
				a.message += " · 已停止"
			}
			a.message += " · 请刷新查看剩余内容"
			a.refreshDisk()
		})
	}()
}
