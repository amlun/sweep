package ui

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/amlun/sweep/internal/apps"
	"github.com/amlun/sweep/internal/i18n"
	"github.com/amlun/sweep/internal/scan"
	"github.com/egoist/mygo"
	native "github.com/egoist/mygo/ui"
)

type confirmationOptions struct {
	mygo.MessageOptions
	Items      []operationTarget
	GroupNames map[string]string
}

type confirmationPanel struct {
	options       confirmationOptions
	open, focused bool
	list          native.ListState
	listHeight    float32
	ctx           context.Context
	cancel        context.CancelFunc
	execute       func(context.Context)
	valid         func() bool
}

func snapshotUninstallPlan(plan apps.Plan) apps.Plan {
	plan.Groups = append([]apps.Group(nil), plan.Groups...)
	for i := range plan.Groups {
		plan.Groups[i].Targets = append([]apps.Target(nil), plan.Groups[i].Targets...)
	}
	return plan
}

func uninstallConfirmation(plan apps.Plan) confirmationOptions {
	names := make(map[string]string, len(plan.Groups))
	for _, group := range plan.Groups {
		names[group.Application.Path] = group.Application.Name
	}
	return confirmationOptions{Items: uninstallOperationTargets(plan), GroupNames: names, MessageOptions: mygo.MessageOptions{
		Title: "确认卸载", Message: fmt.Sprintf("卸载 %d 个应用及勾选的关联文件？", len(plan.Groups)),
		Detail:  "请先退出这些应用。所有选中项将移入废纸篓，可在 Finder 中恢复。需要厂商卸载器的服务、驱动和共享数据不会自动移除。",
		Buttons: []string{"取消", "卸载"}, DefaultButton: 0, CancelButton: 0, DestructiveButtons: []int{1},
	}}
}

// The worker is created only after an explicit confirmation. Dismissal never
// invokes it; the busy state protects the captured selection while reviewing.
func (a *app) openConfirmation(options confirmationOptions, phase string, execute func(context.Context)) {
	ctx, cancel := context.WithCancel(context.Background())
	p, d := a.page, a.pages[a.page]
	panel := &confirmationPanel{options: options, open: true, ctx: ctx, cancel: cancel, execute: execute}
	panel.valid = func() bool {
		return a.busy && !a.choosingDirectory && a.configProblem == "" && a.page == p && a.pages[p] == d && (d == nil || !d.needsRescan())
	}
	height := len(options.Items) * 36
	for i, item := range options.Items {
		if item.group != "" && (i == 0 || options.Items[i-1].group != item.group) {
			height += 28
		}
	}
	panel.listHeight = float32(min(252, max(36, height)))
	a.confirmation = panel
	a.busy = true
	a.progress = scan.Progress{Phase: phase}
	a.cancel = func() { a.finishConfirmation(panel, false) }
}

func (a *app) finishConfirmation(panel *confirmationPanel, confirm bool) {
	if a.confirmation != panel {
		return
	}
	a.confirmation = nil
	panel.open = false
	if !confirm || panel.ctx.Err() != nil || !panel.valid() {
		panel.cancel()
		a.busy = false
		a.cancel = nil
		return
	}
	a.cancel = panel.cancel
	go func() {
		defer panel.cancel()
		panel.execute(panel.ctx)
	}()
}

func (a *app) confirmationView(c *native.Context) {
	s := a.confirmation
	if s == nil {
		return
	}
	p := a.palette
	native.Modal(c.Key("operation-confirmation"), &s.open, func() {
		native.Column(c).Width(680).MaxWidth(680).Gap(14).Children(func() {
			native.Text(c, i18n.Text(s.options.Title)).FontSize(20).Bold().TextColor(p.text)
			native.Text(c, i18n.Text(s.options.Message)).FontSize(14).Bold().TextColor(p.text)
			// Headings share the same virtual list as targets, so even large uninstall
			// plans retain a bounded viewport and never create a nested scroll view.
			rows := len(s.options.Items)
			s.list.Key = func(i int) any { return i }
			native.List(c, &s.list, rows, func(i int) {
				item := s.options.Items[i]
				native.Column(c).FillWidth().Children(func() {
					if item.group != "" && (i == 0 || s.options.Items[i-1].group != item.group) {
						name := s.options.GroupNames[item.group]
						if name == "" {
							name = filepath.Base(item.group)
						}
						native.Text(c, i18n.Text(name)).FontSize(11).Bold().TextColor(p.muted).Padding(8, 10, 2)
					}
					native.Row(c).FillWidth().Height(36).PaddingX(10).Gap(12).AlignItems(native.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.border).Children(func() {
						name := item.name
						if name == "" {
							name = filepath.Base(item.path)
						}
						native.Text(c, i18n.Text(name)).FontSize(12).Bold().MaxWidth(220).MaxLines(1).Tooltip(i18n.Text(name))
						native.Text(c, displayPath(item.path, a.home)).Grow(1).MinWidth(0).SingleLine().TruncateMiddle().FontSize(11).TextColor(p.muted).Tooltip(i18n.Text(item.path))
					})
				})
			}).FillWidth().Height(s.listHeight).Background(p.soft).Radius(8)
			native.Scroll(c.Key("confirmation-safety")).FillWidth().MaxHeight(140).Children(func() {
				native.Text(c, i18n.Text(s.options.Detail)).FillWidth().FontSize(12).TextColor(p.muted)
			})
			native.Row(c).FillWidth().Gap(10).AlignItems(native.Center).Children(func() {
				native.Spacer(c)
				cancel := native.Button(c.Key("confirmation-cancel"), i18n.T("cancel")).Height(36)
				if !s.focused {
					cancel.Focus()
					s.focused = true
				}
				if cancel.Clicked() {
					a.finishConfirmation(s, false)
				}
				action := native.Button(c.Key("confirmation-accept"), i18n.Text(s.options.Buttons[1])).Height(36).PaddingX(16).Background(p.wash(p.rose)).TextColor(p.rose)
				if action.Clicked() {
					a.finishConfirmation(s, true)
				}
			})
		})
	}).Background(p.card)
	if !s.open {
		a.finishConfirmation(s, false)
	}
}
