package ui

import (
	"slices"

	"github.com/amlun/sweep/internal/i18n"
	"github.com/amlun/sweep/internal/scan"
	native "github.com/egoist/mygo/ui"
)

func (a *app) protectSelected(d *pageData) {
	if a.busy || a.choosingDirectory || a.configProblem != "" || d.needsRescan() {
		return
	}
	var toAdd []string
	for i, on := range d.selected {
		if !on {
			continue
		}
		path := d.result.Entries[i].Path
		if !slices.Contains(a.config.ProtectedPaths, path) && !slices.Contains(toAdd, path) {
			toAdd = append(toAdd, path)
		}
	}
	if len(a.config.ProtectedPaths)+len(toAdd) > 1000 {
		a.message = "保护清单最多保存 1000 项，请减少选择"
		a.logProtectionLimit()
		return
	}
	a.config.ProtectedPaths = append(a.config.ProtectedPaths, toAdd...)
	a.pruneProtectedEntries()
	a.saveConfig()
}

func (a *app) pruneProtectedEntries() {
	a.markPageStale(page(scan.AI))
	for _, mode := range []scan.Mode{scan.Smart, scan.Deep, scan.Trash, scan.Large, scan.Old, scan.Duplicates} {
		data := a.pages[page(mode)]
		if !data.scanned {
			continue
		}
		var removed []string
		for _, e := range data.result.Entries {
			if scan.IsProtected(e.Path, a.config.ProtectedPaths) {
				removed = append(removed, e.Path)
			}
		}
		data.dropEntries(removed)
		clear(data.selected)
		data.recount()
	}
}

func (a *app) protectionSettings(c *native.Context) {
	a.preferenceSectionHeader(c, "protection", "保护清单", "保护路径及其子项会留下，所在上级目录也不会整项回收")
	p := a.palette
	if len(a.config.ProtectedPaths) == 0 {
		a.settingsGroup(c, native.Row(c).Height(56).Gap(10).AlignItems(native.Center), func() {
			a.icon(c, "shield", 18, p.muted)
			native.Text(c, i18n.T("no_extra_protected_paths_yet_select_items_in_scan_results_to_add")).Grow(1).MinWidth(0).FontSize(12).TextColor(p.muted)
		})
		return
	}
	paths := append([]string(nil), a.config.ProtectedPaths...)
	native.List(c, &a.protectedList, len(paths), func(i int) {
		path := paths[i]
		row := native.Row(c).FillWidth().Height(44).PaddingX(16).Gap(10).AlignItems(native.Center)
		if i > 0 {
			row.BorderWidth(1, 0, 0, 0).BorderColor(p.border)
		}
		row.Children(func() {
			a.icon(c, "shield", 16, p.green).MarginStart(2)
			native.Text(c, displayPath(path, a.home)).FontSize(12).Grow(1).MinWidth(0).MaxLines(1).TruncateMiddle().Tooltip(i18n.Text(path))
			if native.Button(c.Key(path), i18n.T("clear")).Label(i18n.Text("解除保护 " + path)).Height(26).FontSize(11).Disabled(a.busy || a.configProblem != "").Clicked() {
				a.config.ProtectedPaths = append(append([]string(nil), paths[:i]...), paths[i+1:]...)
				for _, mode := range []scan.Mode{scan.Smart, scan.Deep, scan.AI, scan.Trash, scan.Large, scan.Old, scan.Duplicates} {
					a.markPageStale(page(mode))
				}
				a.saveConfig()
			}
		})
	}).FillWidth().Height(min(float32(220), float32(len(paths))*44+2)).Shrink(0).Background(p.card).Radius(12).Border(1, p.border).Clip().Transition(colorTransition)
}
