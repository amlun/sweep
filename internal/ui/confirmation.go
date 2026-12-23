package ui

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/amlun/sweep/internal/apps"
	"github.com/amlun/sweep/internal/i18n"
	"github.com/amlun/sweep/internal/scan"
	"github.com/amlun/sweep/internal/system"
	"github.com/egoist/mygo"
	native "github.com/egoist/mygo/ui"
)

const (
	confirmationPreviewLimit = 5
	confirmationCompactLimit = 6
	uninstallRelatedPreview  = 2
)

type confirmationOptions struct {
	mygo.MessageOptions
	Items      []operationTarget
	GroupNames map[string]string
}

type confirmationRow struct {
	item      int
	group     string
	related   int
	expand    bool
	appHeader bool
}

type confirmationPanel struct {
	options       confirmationOptions
	open, focused bool
	expanded      bool
	groupOpen     map[string]bool
	rows          []confirmationRow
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
		Title: i18n.T("confirm_uninstall"), Message: i18n.T("uninstall_d_apps_and_the_selected_related_files", len(plan.Groups)),
		Detail:  i18n.T("quit_these_apps_first_selected_items_move_to_trash_and_can_be_re"),
		Buttons: []string{i18n.T("cancel"), i18n.T("uninstall")}, DefaultButton: 0, CancelButton: 0, DestructiveButtons: []int{1},
	}}
}

// The worker is created only after an explicit confirmation. Dismissal never
// invokes it; the busy state protects the captured selection while reviewing.
func (a *app) openConfirmation(options confirmationOptions, phase string, execute func(context.Context)) {
	ctx, cancel := context.WithCancel(context.Background())
	p, d := a.page, a.pages[a.page]
	panel := &confirmationPanel{options: options, open: true, ctx: ctx, cancel: cancel, execute: execute, groupOpen: map[string]bool{}}
	panel.valid = func() bool {
		return a.busy && !a.choosingDirectory && a.configProblem == "" && a.page == p && a.pages[p] == d && (d == nil || !d.needsRescan())
	}
	panel.rebuildRows()
	a.confirmation = panel
	a.busy = true
	a.progress = scan.Progress{Phase: phase}
	a.cancel = func() { a.finishConfirmation(panel, false) }
}

func (s *confirmationPanel) grouped() bool {
	return len(s.options.GroupNames) > 0
}

func (s *confirmationPanel) rebuildRows() {
	s.rows = s.rows[:0]
	if s.grouped() {
		s.rebuildUninstallRows()
	} else {
		limit := len(s.options.Items)
		if !s.expanded && limit > confirmationCompactLimit {
			limit = confirmationPreviewLimit
		}
		for i := 0; i < limit; i++ {
			s.rows = append(s.rows, confirmationRow{item: i})
		}
	}
	height := 0
	for _, row := range s.rows {
		if row.expand {
			height += 32
			continue
		}
		height += 36
	}
	if height == 0 {
		height = 36
	}
	s.listHeight = float32(min(252, height))
}

func (s *confirmationPanel) rebuildUninstallRows() {
	related := map[string]int{}
	for _, item := range s.options.Items {
		if item.group != "" && item.path != item.group {
			related[item.group]++
		}
	}
	seen := map[string]bool{}
	for i, item := range s.options.Items {
		if item.group == "" {
			s.rows = append(s.rows, confirmationRow{item: i})
			continue
		}
		if !seen[item.group] {
			seen[item.group] = true
			appIndex := i
			if item.path != item.group {
				appIndex = -1
				for j, candidate := range s.options.Items {
					if candidate.group == item.group && candidate.path == candidate.group {
						appIndex = j
						break
					}
				}
			}
			s.rows = append(s.rows, confirmationRow{item: appIndex, group: item.group, related: related[item.group], appHeader: true})
			if related[item.group] > uninstallRelatedPreview && !s.groupOpen[item.group] {
				s.rows = append(s.rows, confirmationRow{group: item.group, related: related[item.group], expand: true})
				continue
			}
		}
		if item.path == item.group {
			continue
		}
		if related[item.group] > uninstallRelatedPreview && !s.groupOpen[item.group] {
			continue
		}
		s.rows = append(s.rows, confirmationRow{item: i, group: item.group})
	}
}

func (s *confirmationPanel) bytes() int64 {
	var bytes int64
	for _, item := range s.options.Items {
		bytes += max(0, item.size)
	}
	return bytes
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
	s.rebuildRows()
	native.Modal(c.Key("operation-confirmation"), &s.open, func() {
		native.Column(c).Width(680).MaxWidth(680).Gap(14).Children(func() {
			native.Text(c, i18n.Text(s.options.Title)).FontSize(20).Bold().TextColor(p.text)
			native.Text(c, i18n.Text(s.options.Message)).FontSize(14).Bold().TextColor(p.text)
			// Headings share the same virtual list as targets, so even large uninstall
			// plans retain a bounded viewport and never create a nested scroll view.
			s.list.Key = func(i int) any {
				if i < 0 || i >= len(s.rows) {
					return i
				}
				row := s.rows[i]
				if row.expand {
					return "expand:" + row.group
				}
				if row.item >= 0 && row.item < len(s.options.Items) {
					return s.options.Items[row.item].path
				}
				return "group:" + row.group
			}
			native.List(c, &s.list, len(s.rows), func(i int) {
				row := s.rows[i]
				if row.expand {
					native.Row(c).FillWidth().Height(32).PaddingX(10).AlignItems(native.Center).Children(func() {
						label := i18n.T("show_d_related_files", row.related)
						if native.Button(c.Key("confirmation-expand-"+row.group), label).FontSize(11).Height(26).PaddingX(8).Background(native.Transparent).Border(0, native.Transparent).TextColor(p.accent).Clicked() {
							s.groupOpen[row.group] = true
							s.rebuildRows()
						}
					})
					return
				}
				item := operationTarget{}
				if row.item >= 0 && row.item < len(s.options.Items) {
					item = s.options.Items[row.item]
				} else {
					item = operationTarget{path: row.group, name: s.options.GroupNames[row.group], group: row.group}
				}
				name := item.name
				if name == "" {
					name = s.options.GroupNames[item.group]
				}
				if name == "" {
					name = filepath.Base(item.path)
				}
				indent := float32(10)
				if s.grouped() && !row.appHeader {
					indent = 28
				}
				native.Row(c).FillWidth().Height(36).Padding(0, 10, 0, indent).Gap(12).AlignItems(native.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.border).Children(func() {
					native.Text(c, i18n.Text(name)).FontSize(12).Bold().MaxWidth(220).MaxLines(1).Tooltip(i18n.Text(name))
					native.Text(c, displayPath(item.path, a.home)).Grow(1).MinWidth(0).SingleLine().TruncateMiddle().FontSize(11).TextColor(p.muted).Tooltip(i18n.Text(item.path))
					if item.size > 0 {
						native.Text(c, i18n.Text(system.Bytes(item.size))).FontSize(11).TextColor(p.muted).Shrink(0)
					}
					if row.appHeader && row.related > uninstallRelatedPreview && s.groupOpen[row.group] {
						if native.Button(c.Key("confirmation-collapse-"+row.group), i18n.T("hide_related_files")).FontSize(11).Height(24).PaddingX(6).Background(native.Transparent).Border(0, native.Transparent).TextColor(p.muted).Clicked() {
							s.groupOpen[row.group] = false
							s.rebuildRows()
						}
					}
				})
			}).FillWidth().Height(s.listHeight).Background(p.soft).Radius(8)
			if !s.grouped() && len(s.options.Items) > confirmationCompactLimit {
				label := i18n.T("show_full_item_list", len(s.options.Items))
				if s.expanded {
					label = i18n.T("hide_full_item_list")
				}
				if native.Button(c.Key("confirmation-toggle-list"), label).FontSize(12).Height(28).PaddingX(0).Background(native.Transparent).Border(0, native.Transparent).TextColor(p.accent).Clicked() {
					s.expanded = !s.expanded
					s.rebuildRows()
				}
			}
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
				action := native.Button(c.Key("confirmation-accept"), i18n.Text(s.options.Buttons[1])).Height(36).PaddingX(16).
					Background(p.rose).Border(1, p.rose).TextColor(p.card)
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

func confirmationWaitingLabel(phase string, items int, bytes int64) string {
	return fmt.Sprintf("%s · %s · %s", phase, i18n.T("d_items_2", items), system.Bytes(bytes))
}
