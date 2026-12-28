package ui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/amlun/sweep/internal/i18n"
	"github.com/amlun/sweep/internal/scan"
	"github.com/amlun/sweep/internal/system"

	native "github.com/egoist/mygo/ui"
)

type cleanupKind int

const (
	cleanupSuggested cleanupKind = iota
	cleanupConfirm
	cleanupHold
)

type cleanupGroup struct {
	category                           string
	indices                            []int
	bytes, confirmBytes, selectedBytes int64
	removable, confirmable, held       int
	selected, selectable               int
}

type cleanupRow struct {
	group  int
	entry  int // -1 group header, -2 kind band, otherwise an entry index
	kind   cleanupKind
	reason string
	count  int
	bytes  int64
}

type cleanupReview struct {
	dirty           bool
	selectionDirty  bool
	groups          []cleanupGroup
	rows            []cleanupRow
	collapsed       map[string]bool
	searchQuery     string
	searchCollapsed map[string]bool
	candidateBytes  int64
	confirmBytes    int64
	candidates      int
	confirmable     int
	held            int
	hiddenSelected  int
}

func cleanupPage(p page) bool {
	return p == page(scan.Smart) || p == page(scan.Deep)
}

func cleanupKindOf(e scan.Entry) cleanupKind {
	switch {
	case e.Removable:
		return cleanupSuggested
	case e.PolicyKept() || e.ConfirmedHold():
		return cleanupConfirm
	default:
		return cleanupHold
	}
}

func cleanupShowsSize(e scan.Entry) bool {
	return e.Removable || e.PolicyKept() || e.ConfirmedHold()
}

func cleanupReason(e scan.Entry) string {
	if e.Note != "" {
		return e.Note
	}
	return e.PolicyHold
}

// Review data is rebuilt only after results, filters or selection change.
// File rows remain in a single virtual list, even for very large groups.
func (d *pageData) prepareCleanup() {
	r := &d.cleanup
	if !r.dirty && r.groups != nil {
		if r.selectionDirty {
			d.cleanupSelection()
		}
		return
	}
	r.dirty = false
	query := strings.TrimSpace(d.query)
	if r.searchQuery != query {
		r.searchQuery = query
		clear(r.searchCollapsed)
	}
	r.groups = make([]cleanupGroup, 0)
	r.candidateBytes, r.confirmBytes = 0, 0
	r.candidates, r.confirmable, r.held = 0, 0, 0
	for _, e := range d.result.Entries {
		switch cleanupKindOf(e) {
		case cleanupSuggested:
			r.candidates++
			r.candidateBytes += e.Size
		case cleanupConfirm:
			r.confirmable++
			r.confirmBytes += e.Size
		default:
			r.held++
		}
	}
	byCategory := make(map[string]int)
	for _, i := range d.visible {
		e := d.result.Entries[i]
		category := e.Category
		if category == "" {
			category = "其他"
		}
		g, ok := byCategory[category]
		if !ok {
			g = len(r.groups)
			byCategory[category] = g
			r.groups = append(r.groups, cleanupGroup{category: category})
		}
		group := &r.groups[g]
		group.indices = append(group.indices, i)
		switch cleanupKindOf(e) {
		case cleanupSuggested:
			group.removable++
			group.bytes += e.Size
		case cleanupConfirm:
			group.confirmable++
			group.confirmBytes += e.Size
		default:
			group.held++
		}
		if e.Removable || e.PolicyKept() || e.ConfirmedHold() {
			group.selectable++
		}
	}
	order := []string{"应用缓存", "日志文件", "开发缓存", "构建产物", "安装包"}
	slices.SortFunc(r.groups, func(a, b cleanupGroup) int {
		rank := func(s string) int {
			if i := slices.Index(order, s); i >= 0 {
				return i
			}
			return len(order)
		}
		if diff := rank(a.category) - rank(b.category); diff != 0 {
			return diff
		}
		return strings.Compare(a.category, b.category)
	})
	for g := range r.groups {
		group := &r.groups[g]
		slices.SortStableFunc(group.indices, func(a, b int) int {
			return int(cleanupKindOf(d.result.Entries[a])) - int(cleanupKindOf(d.result.Entries[b]))
		})
	}
	d.cleanupSelection()
	d.cleanupRows()
}

func (d *pageData) cleanupSelection() {
	r := &d.cleanup
	r.selectionDirty = false
	r.hiddenSelected = d.count
	for g := range r.groups {
		group := &r.groups[g]
		group.selected, group.selectedBytes = 0, 0
		for _, i := range group.indices {
			if d.selected[i] {
				group.selected++
				group.selectedBytes += d.result.Entries[i].Size
				r.hiddenSelected--
			}
		}
	}
}

func (d *pageData) cleanupOpen(category string) bool {
	if strings.TrimSpace(d.query) != "" {
		return !d.cleanup.searchCollapsed[category]
	}
	return !d.cleanup.collapsed[category]
}

func (d *pageData) cleanupRows() {
	// Allocate a fresh slice: the virtual list may still be building the
	// previous rows in the pass that handled an expansion click.
	rows := make([]cleanupRow, 0, len(d.cleanup.groups))
	for g, group := range d.cleanup.groups {
		rows = append(rows, cleanupRow{group: g, entry: -1})
		if !d.cleanupOpen(group.category) {
			continue
		}
		var present [3]bool
		kinds := 0
		for _, i := range group.indices {
			kind := cleanupKindOf(d.result.Entries[i])
			if !present[kind] {
				present[kind] = true
				kinds++
			}
		}
		if kinds <= 1 {
			for _, i := range group.indices {
				rows = append(rows, cleanupRow{group: g, entry: i, kind: cleanupKindOf(d.result.Entries[i])})
			}
			continue
		}
		for kind := cleanupSuggested; kind <= cleanupHold; kind++ {
			if !present[kind] {
				continue
			}
			band := cleanupRow{group: g, entry: -2, kind: kind}
			reason, same := "", true
			for _, i := range group.indices {
				e := d.result.Entries[i]
				if cleanupKindOf(e) != kind {
					continue
				}
				band.count++
				if cleanupShowsSize(e) {
					band.bytes += e.Size
				}
				current := cleanupReason(e)
				if band.count == 1 {
					reason = current
				} else if current != reason {
					same = false
				}
			}
			if same && kind != cleanupSuggested {
				band.reason = reason
			}
			rows = append(rows, band)
			for _, i := range group.indices {
				if cleanupKindOf(d.result.Entries[i]) == kind {
					rows = append(rows, cleanupRow{group: g, entry: i, kind: kind, reason: band.reason})
				}
			}
		}
	}
	d.cleanup.rows = rows
}

func cleanupCountSummary(suggested, confirmable, held int) string {
	var parts []string
	if suggested > 0 {
		parts = append(parts, i18n.T("cleanup_suggested_d", suggested))
	}
	if confirmable > 0 {
		parts = append(parts, i18n.T("cleanup_confirm_d", confirmable))
	}
	if held > 0 {
		parts = append(parts, i18n.T("kept_d_items_2", held))
	}
	if len(parts) == 0 {
		return i18n.T("cleanup_suggested_d", 0)
	}
	return strings.Join(parts, " · ")
}

func cleanupKindLabel(kind cleanupKind) string {
	switch kind {
	case cleanupConfirm:
		return i18n.T("cleanup_confirm")
	case cleanupHold:
		return i18n.T("cleanup_hold")
	default:
		return i18n.T("cleanup_suggested")
	}
}

func cleanupGroupSizeLines(group cleanupGroup) (string, string) {
	primary, secondary := "", ""
	if group.selected > 0 {
		primary = i18n.T("cleanup_selected_size", system.Bytes(group.selectedBytes))
	}
	if group.removable > 0 {
		suggested := i18n.T("cleanup_suggested_size", system.Bytes(group.bytes))
		if primary == "" {
			primary = suggested
		} else if group.selectedBytes != group.bytes || group.selected != group.removable {
			secondary = suggested
		}
	}
	if primary == "" && group.confirmable > 0 {
		primary = i18n.T("cleanup_confirm_size", system.Bytes(group.confirmBytes))
	} else if secondary == "" && group.selected == 0 && group.removable > 0 && group.confirmable > 0 {
		secondary = i18n.T("cleanup_confirm_size", system.Bytes(group.confirmBytes))
	}
	if primary == "" && group.held > 0 {
		primary = i18n.T("cleanup_hold")
	}
	return primary, secondary
}

func (a *app) selectCleanupGroup(d *pageData, group cleanupGroup, on bool) {
	if !on {
		for _, i := range group.indices {
			d.selected[i] = false
			if i < len(d.result.Entries) {
				d.result.Entries[i].Override = false
			}
		}
		d.recount()
		return
	}
	var held []int
	for _, i := range group.indices {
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

func (a *app) cleanupToolbar(c *native.Context, d *pageData) {
	d.prepareCleanup()
	p := a.palette
	native.Row(c).FillWidth().Height(76).Gap(20).AlignItems(native.Center).BorderWidth(1, 0, 1, 0).BorderColor(p.border).Children(func() {
		headline, value := i18n.T("cleanup_suggested"), system.Bytes(d.cleanup.candidateBytes)
		if d.count > 0 {
			headline, value = i18n.T("cleanup_selected"), system.Bytes(d.bytes)
		}
		native.Column(c).Gap(4).Children(func() {
			native.Text(c, headline).FontSize(11).TextColor(p.muted)
			numericTransition(c, native.Text(c, i18n.Text(value)).FontSize(24).Bold().TextColor(p.accent).Tooltip(i18n.T("logical_size_emptying_trash_is_required_to_free_space_after_movi")))
		})
		native.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
			label := cleanupCountSummary(d.cleanup.candidates, d.cleanup.confirmable, d.cleanup.held)
			if d.count > 0 {
				label = i18n.T("cleanup_suggested_size", system.Bytes(d.cleanup.candidateBytes)) + " · " + label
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

func (a *app) cleanupList(c *native.Context, d *pageData) {
	d.prepareCleanup()
	rows, groups := d.cleanup.rows, d.cleanup.groups
	if len(rows) == 0 {
		native.Column(c).Grow(1).FillWidth().Center().Gap(8).Children(func() {
			native.Text(c, i18n.T("no_matching_items")).FontSize(14)
			if native.Button(c, i18n.T("clear_search")).FontSize(12).Height(30).Disabled(a.busy).Clicked() {
				d.query = ""
				d.filter()
			}
		})
		return
	}
	d.list.Key = func(i int) any {
		row := rows[i]
		switch {
		case row.entry >= 0:
			return "entry:" + d.result.Entries[row.entry].Path
		case row.entry == -2:
			return fmt.Sprintf("band:%s:%d", groups[row.group].category, row.kind)
		default:
			return "group:" + groups[row.group].category
		}
	}
	native.List(c, &d.list, len(rows), func(i int) {
		row := rows[i]
		switch {
		case row.entry == -1:
			a.cleanupGroupHeader(c, d, groups[row.group])
		case row.entry == -2:
			a.cleanupKindBand(c, row)
		default:
			a.cleanupEntry(c, d, row)
		}
	}).Grow(1).MinHeight(0).FillWidth()
}

func (a *app) cleanupGroupHeader(c *native.Context, d *pageData, group cleanupGroup) {
	p := a.palette
	state := native.CheckOff
	if group.selected > 0 {
		state = native.CheckMixed
		if group.selectable > 0 && group.selected == group.selectable {
			state = native.CheckOn
		}
	}
	open := d.cleanupOpen(group.category)
	native.Row(c).Key("cleanup-group-"+group.category).FillWidth().MinHeight(60).Padding(8, 12).Gap(12).AlignItems(native.Center).Background(p.wash(p.muted)).BorderWidth(0, 0, 1, 0).BorderColor(p.border).Transition(colorTransition).Children(func() {
		if native.CheckboxState(c.Key("group-select-"+group.category), &state, "").Label(i18n.Text("选择分类 " + group.category)).Disabled(a.busy || d.needsRescan() || a.retention != nil || group.selectable == 0).Changed() {
			a.selectCleanupGroup(d, group, state == native.CheckOn)
		}
		symbol := "folder"
		switch group.category {
		case "应用缓存":
			symbol = "apps"
		case "日志文件":
			symbol = "file"
		case "开发缓存", "构建产物":
			symbol = "code"
		case "安装包":
			symbol = "package"
		}
		a.icon(c, symbol, 22, p.categoryColor(group.category))
		b := native.ButtonBase(c.Key("group-open-" + group.category)).Grow(1).MinWidth(0).Height(46).Background(native.Transparent).Label(i18n.Text("展开分类 " + group.category)).Expanded(open)
		b.Children(func() {
			native.Row(c).FillWidth().Gap(12).AlignItems(native.Center).Children(func() {
				native.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
					native.Text(c, i18n.Text(group.category)).FontSize(15).Bold().MaxLines(1)
					label := cleanupCountSummary(group.removable, group.confirmable, group.held)
					if group.selected > 0 {
						label += i18n.T("selected_d_items", group.selected)
					}
					native.Text(c, i18n.Text(label)).FontSize(11).TextColor(p.muted)
				})
				primary, secondary := cleanupGroupSizeLines(group)
				native.Column(c).AlignItems(native.End).Gap(2).Children(func() {
					if primary != "" {
						native.Text(c, i18n.Text(primary)).FontSize(13).Bold()
					}
					if secondary != "" {
						native.Text(c, i18n.Text(secondary)).FontSize(11).TextColor(p.muted)
					}
				})
				angle := float32(0)
				if open {
					angle = 90
				}
				arrow := native.Icon(c, icons["arrow"]).Size(13, 13).TextColor(p.muted)
				if !c.Preferences().ReduceMotion {
					angle = arrow.AnimateTo("expand-angle", angle, interactionAnimation)
				}
				arrow.Rotate(angle)
			})
		})
		if b.Clicked() {
			if strings.TrimSpace(d.query) != "" {
				if d.cleanup.searchCollapsed == nil {
					d.cleanup.searchCollapsed = make(map[string]bool)
				}
				d.cleanup.searchCollapsed[group.category] = open
			} else {
				if d.cleanup.collapsed == nil {
					d.cleanup.collapsed = make(map[string]bool)
				}
				d.cleanup.collapsed[group.category] = open
			}
			d.cleanupRows()
		}
	})
}

func (a *app) cleanupKindBand(c *native.Context, row cleanupRow) {
	p := a.palette
	color := p.muted
	switch row.kind {
	case cleanupSuggested:
		color = p.accent
	case cleanupConfirm:
		color = p.amber
	}
	label := cleanupKindLabel(row.kind)
	if row.count > 0 {
		label += " · " + i18n.T("d_items_2", row.count)
	}
	if row.kind != cleanupHold && row.bytes > 0 {
		label += " · " + system.Bytes(row.bytes)
	}
	native.Row(c).Key(fmt.Sprintf("cleanup-band-%d-%d", row.group, row.kind)).FillWidth().MinHeight(30).Padding(4, 12, 4, 40).Gap(10).AlignItems(native.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.border).Children(func() {
		native.Text(c, i18n.Text(label)).FontSize(11).TextColor(color).MaxLines(1)
		if row.reason != "" {
			native.Text(c, i18n.Text(row.reason)).Grow(1).MinWidth(0).FontSize(11).TextColor(p.muted).MaxLines(1).Tooltip(i18n.Text(row.reason))
		}
	})
}

func (a *app) cleanupEntry(c *native.Context, d *pageData, row cleanupRow) {
	i := row.entry
	e, p := d.result.Entries[i], a.palette
	native.Row(c).Key("cleanup-entry-"+e.Path).ContextMenu(a.recycleMenu(d, i)).FillWidth().MinHeight(52).Padding(8, 12, 8, 28).Gap(12).AlignItems(native.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.border).Transition(colorTransition).Children(func() {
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
		a.icon(c, symbol, 16, p.categoryColor(e.Category))
		detail := e.Path
		if e.Note != "" {
			detail += "\n" + e.Note
		}
		if e.RuleName != "" {
			detail += i18n.T("source") + i18n.Text(e.RuleName)
		}
		// Measured rows keep their size. Unmeasured holds keep the path and
		// show the reason once, unless the kind band already states it.
		secondary := displayPath(e.Path, a.home)
		reason := ""
		if cleanupKindOf(e) != cleanupSuggested {
			reason = cleanupReason(e)
			if reason != "" {
				detail += "\n" + reason
			}
			if row.reason != "" {
				reason = ""
			}
		}
		native.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
			native.Text(c, i18n.Text(e.Name)).FillWidth().FontSize(13).MaxLines(1).Tooltip(i18n.Text(detail))
			native.Text(c, i18n.Text(secondary)).FillWidth().FontSize(11).TextColor(p.muted).MaxLines(1).TruncateMiddle().Tooltip(i18n.Text(detail))
		})
		if reason != "" {
			native.Text(c, i18n.Text(reason)).MaxWidth(220).FontSize(11).TextColor(p.muted).MaxLines(1).Tooltip(i18n.Text(reason))
		}
		if cleanupShowsSize(e) {
			native.Text(c, i18n.Text(system.Bytes(e.Size))).FontSize(12).TextColor(p.muted)
		}
		a.revealButton(c, "reveal-"+e.Path, e.Path)
	})
}
