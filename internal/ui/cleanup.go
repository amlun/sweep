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
	kind                 cleanupKind
	indices              []int
	bytes, selectedBytes int64
	selected, selectable int
	reason               string
}

type cleanupRow struct {
	group int
	entry int // -1 is a section header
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

func cleanupDisplayReason(reason string) string {
	if reason == "" {
		return ""
	}
	text := i18n.Text(reason)
	for _, suffix := range []string{"，已保留", "; kept", ", kept"} {
		text = strings.TrimSuffix(text, suffix)
	}
	switch text {
	case "仍在保留期限内", "Still within the retention period":
		return i18n.T("cleanup_reason_recent")
	case "无法确认文件占用", "Could not confirm file use":
		return i18n.T("cleanup_reason_use_unknown")
	}
	if name, ok := strings.CutSuffix(text, " 是否在运行"); ok {
		return strings.TrimPrefix(name, "无法确认 ") + i18n.T("cleanup_reason_state_unknown")
	}
	if name, ok := strings.CutSuffix(text, " running state unknown"); ok {
		return strings.TrimSpace(strings.TrimPrefix(name, "Unable to confirm ")) + i18n.T("cleanup_reason_state_unknown")
	}
	return text
}

func cleanupKindKey(kind cleanupKind) string {
	return fmt.Sprintf("%d", kind)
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
	r.groups = make([]cleanupGroup, 0, 3)
	r.candidateBytes = 0
	r.candidates, r.confirmable, r.held = 0, 0, 0
	for _, e := range d.result.Entries {
		switch cleanupKindOf(e) {
		case cleanupSuggested:
			r.candidates++
			r.candidateBytes += e.Size
		case cleanupConfirm:
			r.confirmable++
		default:
			r.held++
		}
	}
	byKind := map[cleanupKind]int{}
	for _, i := range d.visible {
		e := d.result.Entries[i]
		kind := cleanupKindOf(e)
		g, ok := byKind[kind]
		if !ok {
			g = len(r.groups)
			byKind[kind] = g
			r.groups = append(r.groups, cleanupGroup{kind: kind})
		}
		group := &r.groups[g]
		group.indices = append(group.indices, i)
		if cleanupShowsSize(e) {
			group.bytes += e.Size
		}
		if e.Removable || e.PolicyKept() || e.ConfirmedHold() {
			group.selectable++
		}
	}
	slices.SortFunc(r.groups, func(a, b cleanupGroup) int {
		return int(a.kind) - int(b.kind)
	})
	order := []string{"应用缓存", "日志文件", "开发缓存", "构建产物", "安装包"}
	for g := range r.groups {
		group := &r.groups[g]
		slices.SortStableFunc(group.indices, func(a, b int) int {
			ea, eb := d.result.Entries[a], d.result.Entries[b]
			rank := func(category string) int {
				if i := slices.Index(order, category); i >= 0 {
					return i
				}
				return len(order)
			}
			if diff := rank(ea.Category) - rank(eb.Category); diff != 0 {
				return diff
			}
			if diff := strings.Compare(ea.Category, eb.Category); diff != 0 {
				return diff
			}
			return strings.Compare(ea.Name, eb.Name)
		})
		if group.kind == cleanupSuggested {
			continue
		}
		reason, same := "", true
		for n, i := range group.indices {
			current := cleanupReason(d.result.Entries[i])
			if n == 0 {
				reason = current
			} else if current != reason {
				same = false
				break
			}
		}
		if same {
			group.reason = reason
		}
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

func (d *pageData) cleanupOpen(kind cleanupKind) bool {
	key := cleanupKindKey(kind)
	if strings.TrimSpace(d.query) != "" {
		return !d.cleanup.searchCollapsed[key]
	}
	return !d.cleanup.collapsed[key]
}

func (d *pageData) cleanupRows() {
	// Allocate a fresh slice: the virtual list may still be building the
	// previous rows in the pass that handled an expansion click.
	rows := make([]cleanupRow, 0, len(d.visible)+len(d.cleanup.groups))
	for g, group := range d.cleanup.groups {
		rows = append(rows, cleanupRow{group: g, entry: -1})
		if d.cleanupOpen(group.kind) {
			for _, i := range group.indices {
				rows = append(rows, cleanupRow{group: g, entry: i})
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
		parts = append(parts, i18n.T("cleanup_hold_d", held))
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

func cleanupKindActionLabel(kind cleanupKind, expand bool) string {
	switch kind {
	case cleanupConfirm:
		if expand {
			return i18n.T("expand_cleanup_confirm")
		}
		return i18n.T("select_cleanup_confirm")
	case cleanupHold:
		if expand {
			return i18n.T("expand_cleanup_hold")
		}
		return i18n.T("select_cleanup_hold")
	default:
		if expand {
			return i18n.T("expand_cleanup_suggested")
		}
		return i18n.T("select_cleanup_suggested")
	}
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
		if row.entry < 0 {
			return "group:" + cleanupKindKey(groups[row.group].kind)
		}
		return "entry:" + d.result.Entries[row.entry].Path
	}
	native.List(c, &d.list, len(rows), func(i int) {
		row := rows[i]
		if row.entry < 0 {
			a.cleanupGroupHeader(c, d, groups[row.group])
		} else {
			a.cleanupEntry(c, d, groups[row.group], row.entry)
		}
	}).Grow(1).MinHeight(0).FillWidth()
}

func (a *app) cleanupGroupHeader(c *native.Context, d *pageData, group cleanupGroup) {
	p := a.palette
	label := cleanupKindLabel(group.kind)
	state := native.CheckOff
	if group.selected > 0 {
		state = native.CheckMixed
		if group.selectable > 0 && group.selected == group.selectable {
			state = native.CheckOn
		}
	}
	open := d.cleanupOpen(group.kind)
	color := p.text
	switch group.kind {
	case cleanupSuggested:
		color = p.accent
	case cleanupConfirm:
		color = p.amber
	case cleanupHold:
		color = p.muted
	}
	native.Row(c).Key("cleanup-group-"+cleanupKindKey(group.kind)).FillWidth().MinHeight(44).Padding(6, 12).Gap(12).AlignItems(native.Center).Background(p.wash(p.muted)).BorderWidth(0, 0, 1, 0).BorderColor(p.border).Transition(colorTransition).Children(func() {
		if group.selectable > 0 {
			if native.CheckboxState(c.Key("group-select-"+cleanupKindKey(group.kind)), &state, "").Label(cleanupKindActionLabel(group.kind, false)).Disabled(a.busy || d.needsRescan() || a.retention != nil).Changed() {
				a.selectCleanupGroup(d, group, state == native.CheckOn)
			}
		} else {
			native.Box(c).Width(16).Shrink(0)
		}
		b := native.ButtonBase(c.Key("group-open-" + cleanupKindKey(group.kind))).Grow(1).MinWidth(0).Height(32).Background(native.Transparent).Label(cleanupKindActionLabel(group.kind, true)).Expanded(open)
		b.Children(func() {
			native.Row(c).FillWidth().Gap(12).AlignItems(native.Center).Children(func() {
				native.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					native.Text(c, label).FontSize(13).Bold().TextColor(color).MaxLines(1)
					if group.reason != "" {
						native.Text(c, cleanupDisplayReason(group.reason)).FontSize(11).TextColor(p.muted).MaxLines(1).Tooltip(i18n.Text(group.reason))
					}
				})
				meta := i18n.T("d_items_2", len(group.indices))
				if group.kind != cleanupHold && group.bytes > 0 {
					meta += " · " + system.Bytes(group.bytes)
				}
				native.Text(c, i18n.Text(meta)).FontSize(12).TextColor(p.muted).MaxLines(1)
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
			key := cleanupKindKey(group.kind)
			if strings.TrimSpace(d.query) != "" {
				if d.cleanup.searchCollapsed == nil {
					d.cleanup.searchCollapsed = make(map[string]bool)
				}
				d.cleanup.searchCollapsed[key] = open
			} else {
				if d.cleanup.collapsed == nil {
					d.cleanup.collapsed = make(map[string]bool)
				}
				d.cleanup.collapsed[key] = open
			}
			d.cleanupRows()
		}
	})
}

func (a *app) cleanupEntry(c *native.Context, d *pageData, group cleanupGroup, i int) {
	e, p := d.result.Entries[i], a.palette
	native.Row(c).Key("cleanup-entry-"+e.Path).ContextMenu(a.recycleMenu(d, i)).FillWidth().MinHeight(44).Padding(4, 12, 4, 28).Gap(12).AlignItems(native.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.border).Transition(colorTransition).Children(func() {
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
		detail := e.Path
		if e.Note != "" {
			detail += "\n" + e.Note
		}
		if e.RuleName != "" {
			detail += i18n.T("source") + i18n.Text(e.RuleName)
		}
		reason := cleanupReason(e)
		if reason != "" {
			detail += "\n" + reason
		}
		category := e.Category
		if category == "" {
			category = "其他"
		}
		secondary := i18n.Text(category) + " · " + displayPath(e.Path, a.home)
		native.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			native.Text(c, i18n.Text(e.Name)).FillWidth().FontSize(13).MaxLines(1).Tooltip(i18n.Text(detail))
			native.Text(c, secondary).FillWidth().FontSize(11).TextColor(p.muted).MaxLines(1).TruncateMiddle().Tooltip(i18n.Text(detail))
		})
		if group.reason == "" && group.kind != cleanupSuggested && reason != "" {
			native.Text(c, cleanupDisplayReason(reason)).Width(156).Shrink(0).FontSize(11).TextColor(p.muted).MaxLines(1).TextAlign(native.End).Tooltip(i18n.Text(reason))
		}
		if cleanupShowsSize(e) {
			native.Text(c, i18n.Text(system.Bytes(e.Size))).Width(72).Shrink(0).FontSize(12).TextColor(p.muted).TextAlign(native.End)
		} else {
			native.Box(c).Width(72).Shrink(0)
		}
		a.revealButton(c, "reveal-"+e.Path, e.Path)
	})
}
