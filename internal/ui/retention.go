package ui

import (
	"strings"

	"github.com/amlun/sweep/internal/i18n"
	"github.com/amlun/sweep/internal/scan"
	native "github.com/egoist/mygo/ui"
)

const retentionPreviewLimit = 4

type retentionTarget struct {
	index      int
	path, hold string
	name       string
}

type retentionPrompt struct {
	open, focused, expanded bool
	singleRecycle           bool
	page                    *pageData
	targets                 []retentionTarget
}

// notePolicySelection reverts a checkbox that landed on a policy hold and
// asks before that hold can stay selected. Clearing a check also clears the
// confirmation, so the next attempt asks again.
func (a *app) notePolicySelection(d *pageData, index int) {
	if index < 0 || index >= len(d.result.Entries) || index >= len(d.selected) {
		return
	}
	e := d.result.Entries[index]
	if d.selected[index] && e.PolicyKept() {
		d.selected[index] = false
		if a.retention == nil && a.confirmation == nil {
			a.askRetention(d, []int{index})
		}
		return
	}
	if !d.selected[index] {
		d.result.Entries[index].Override = false
	}
}

func (a *app) askRetention(d *pageData, indexes []int) {
	if a.retention != nil || a.confirmation != nil || d == nil || len(indexes) == 0 {
		return
	}
	prompt := &retentionPrompt{open: true, page: d}
	seen := map[int]bool{}
	for _, index := range indexes {
		if seen[index] || index < 0 || index >= len(d.result.Entries) {
			continue
		}
		seen[index] = true
		e := d.result.Entries[index]
		if !e.PolicyKept() {
			continue
		}
		prompt.targets = append(prompt.targets, retentionTarget{index: index, path: e.Path, hold: e.PolicyHold, name: e.Name})
	}
	if len(prompt.targets) == 0 {
		return
	}
	a.retention = prompt
}

func (a *app) finishRetention(prompt *retentionPrompt, confirm bool) {
	if a.retention != prompt {
		return
	}
	a.retention = nil
	prompt.open = false
	if !confirm || a.pages[a.page] != prompt.page || prompt.page.needsRescan() {
		return
	}
	for _, target := range prompt.targets {
		entries := prompt.page.result.Entries
		if target.index < 0 || target.index >= len(entries) || target.index >= len(prompt.page.selected) {
			continue
		}
		e := &entries[target.index]
		if e.Path != target.path || e.PolicyHold != target.hold || !e.PolicyKept() {
			continue
		}
		if prompt.singleRecycle {
			if a.canRecycleRow(prompt.page, target.index) {
				// Only the operation snapshot gets the override. Canceling the
				// next panel must leave the original hold and checkbox intact.
				item := *e
				item.Override = true
				a.confirmRecycle(prompt.page, []scan.Entry{item}, true)
			}
			return
		}
		e.Override = true
		prompt.page.selected[target.index] = true
	}
	prompt.page.recount()
	prompt.page.cleanup.selectionDirty = true
	prompt.page.ai.selectionDirty = true
}

func (a *app) retentionView(c *native.Context) {
	prompt := a.retention
	if prompt == nil || a.confirmation != nil {
		return
	}
	p := a.palette
	native.Modal(c.Key("retention-confirmation"), &prompt.open, func() {
		native.Column(c).Width(560).MaxWidth(560).Gap(14).Children(func() {
			native.Text(c, i18n.T("kept_selection_title")).FontSize(20).Bold().TextColor(p.text)
			native.Text(c, retentionReasons(prompt.targets)).FillWidth().FontSize(12).TextColor(p.muted).MaxLines(6)
			visible := prompt.targets
			collapsed := !prompt.expanded && len(prompt.targets) > retentionPreviewLimit
			if collapsed {
				visible = prompt.targets[:retentionPreviewLimit]
			}
			native.Column(c).FillWidth().Gap(6).Padding(8, 10).Background(p.soft).Radius(8).Children(func() {
				for _, target := range visible {
					name := target.name
					if name == "" {
						name = target.path
					}
					native.Row(c).FillWidth().Gap(10).AlignItems(native.Center).Children(func() {
						native.Text(c, i18n.Text(name)).FontSize(12).Bold().MaxWidth(180).MaxLines(1).Tooltip(i18n.Text(name))
						native.Text(c, displayPath(target.path, a.home)).Grow(1).MinWidth(0).FontSize(11).TextColor(p.muted).MaxLines(1).TruncateMiddle().Tooltip(i18n.Text(target.path))
					})
				}
			})
			if len(prompt.targets) > retentionPreviewLimit {
				label := i18n.T("show_full_item_list", len(prompt.targets))
				if prompt.expanded {
					label = i18n.T("hide_full_item_list")
				}
				if native.Button(c.Key("retention-toggle-list"), label).FontSize(12).Height(28).PaddingX(0).Background(native.Transparent).Border(0, native.Transparent).TextColor(p.accent).Clicked() {
					prompt.expanded = !prompt.expanded
				}
			}
			native.Row(c).FillWidth().Gap(10).AlignItems(native.Center).Children(func() {
				native.Spacer(c)
				cancel := native.Button(c.Key("retention-cancel"), i18n.T("cancel")).Height(36)
				if !prompt.focused {
					cancel.Focus()
					prompt.focused = true
				}
				if cancel.Clicked() {
					a.finishRetention(prompt, false)
				}
				if native.Button(c.Key("retention-accept"), i18n.T("select_anyway")).Height(36).PaddingX(16).Background(p.wash(p.accent)).TextColor(p.accent).Clicked() {
					a.finishRetention(prompt, true)
				}
			})
		})
	}).Background(p.card)
	if !prompt.open {
		a.finishRetention(prompt, false)
	}
}

func retentionReasons(targets []retentionTarget) string {
	seen := map[string]bool{}
	var lines []string
	for _, target := range targets {
		for _, line := range strings.Split(target.hold, "\n") {
			if line == "" || seen[line] {
				continue
			}
			seen[line] = true
			lines = append(lines, cleanupDisplayReason(line))
			if len(lines) == 6 {
				return strings.Join(lines, "\n")
			}
		}
	}
	return strings.Join(lines, "\n")
}
