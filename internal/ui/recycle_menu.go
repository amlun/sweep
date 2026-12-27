package ui

import (
	"github.com/amlun/sweep/internal/i18n"
	"github.com/amlun/sweep/internal/scan"
	native "github.com/egoist/mygo/ui"
)

func (a *app) canRecycleRow(d *pageData, i int) bool {
	if a.busy || a.choosingDirectory || a.configProblem != "" || a.confirmation != nil || a.retention != nil ||
		a.pages[a.page] != d || d.needsRescan() || i < 0 || i >= len(d.result.Entries) {
		return false
	}
	e := d.result.Entries[i]
	if scan.IsProtected(e.Path, a.config.ProtectedPaths) {
		return false
	}
	switch a.page {
	case page(scan.AI):
		return aiCanRecycle(e)
	case page(scan.Smart), page(scan.Deep), page(scan.Large), page(scan.Old), page(scan.Duplicates):
		return e.Removable || e.PolicyKept() || e.ConfirmedHold()
	}
	return false
}

func (a *app) recycleMenu(d *pageData, i int) func(*native.Menu) {
	return func(m *native.Menu) {
		enabled := a.canRecycleRow(d, i)
		if !m.Item(i18n.T("move_to_trash")).Disabled(!enabled).Chosen() || !enabled {
			return
		}
		e := d.result.Entries[i]
		if e.PolicyKept() {
			a.askRetention(d, []int{i})
			if a.retention != nil {
				a.retention.singleRecycle = true
			}
			return
		}
		a.confirmRecycle(d, []scan.Entry{e}, true)
	}
}
