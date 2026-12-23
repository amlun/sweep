package ui

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/amlun/sweep/internal/i18n"
	"github.com/amlun/sweep/internal/scan"
	"github.com/amlun/sweep/internal/system"
	"github.com/egoist/mygo"
	native "github.com/egoist/mygo/ui"
)

const (
	aiAllTools = "全部工具"
	aiAllKinds = "全部用途"
)

type aiReview struct {
	enabled                     bool
	dirty, selectionDirty       bool
	tool, purpose, availability string
	tools, purposes             []string
	row                         int
	focusedPath, focusedTool    string
	listEntries                 []int
	children                    map[int][]int
	folderPath, folderTool      string
	folderRow                   int
	folderList                  native.ListState
	showInfo                    bool
	restoreFocus                bool
	expandedPath                string
	groups                      map[int]aiGroupSummary
	scopeHiddenSelected         int
	bytes, candidateBytes       int64
	recycleBytes                int64
	recycleCount                int
	visibleRecycleCount         int
	toolCount                   int
	candidates                  []int
	hiddenSelected              int
	partial                     bool
}

type aiGroupSummary struct {
	cleanable, selected int
	bytes               int64
}

func aiKindLabel(kind scan.AIKind) string {
	switch kind {
	case scan.AIWorkspace:
		return "工作目录"
	case scan.AIArtifact:
		return "构建产物"
	case scan.AISession:
		return "会话历史"
	case scan.AIModel:
		return "本地模型"
	case scan.AICache:
		return "工具缓存"
	case scan.AILog:
		return "运行日志"
	case scan.AIRuntime:
		return "运行环境"
	case scan.AIOutput:
		return "生成文件"
	default:
		return "工具数据"
	}
}

func aiCanRecycle(e scan.Entry) bool {
	if e.AI == nil || (!e.Removable && !e.PolicyKept() && !e.ConfirmedHold()) {
		return false
	}
	return e.AI.Kind == scan.AIArtifact ||
		e.AI.Kind == scan.AISession && e.AI.Action == scan.AIActionSession ||
		e.AI.Kind == scan.AIModel && e.AI.Action == scan.AIActionModel ||
		e.AI.Action == scan.AIActionCleanup && (e.AI.Kind == scan.AILog || e.AI.Kind == scan.AIOutput)
}

func aiRebuildable(e scan.Entry) bool {
	return e.Removable && e.AI != nil && e.AI.Kind == scan.AIArtifact
}

func aiSelectionLabel(e scan.Entry) string {
	label := "选择产物 "
	if e.AI != nil {
		switch e.AI.Kind {
		case scan.AISession:
			label = "选择会话 "
		case scan.AIModel:
			label = "选择模型 "
		case scan.AILog:
			label = "选择日志 "
		case scan.AIOutput:
			label = "选择临时数据 "
		}
	}
	return label + e.Name
}

// AI totals and filter options are derived from one snapshot. Static frames
// reuse them; filtering and selection never start another filesystem scan.
func (d *pageData) prepareAI() {
	r := &d.ai
	r.enabled = true
	if !r.dirty && r.tools != nil {
		if r.selectionDirty {
			d.aiSelection()
		}
		return
	}
	r.dirty = false
	if r.tool == "" {
		r.tool = aiAllTools
	}
	if r.purpose == "" {
		r.purpose = aiAllKinds
	}
	tools, purposes := make(map[string]bool), make(map[string]bool)
	r.bytes, r.candidateBytes, r.recycleBytes, r.recycleCount = 0, 0, 0, 0
	r.partial = d.result.Skipped > 0 || d.result.Canceled || d.result.Truncated
	for _, e := range d.result.Entries {
		if e.AI == nil {
			continue
		}
		tools[e.AI.Tool] = true
		purposes[aiKindLabel(e.AI.Kind)] = true
		if e.AI.IncludedIn == "" && e.State != scan.Unavailable {
			r.bytes = addSpaceBytes(r.bytes, max(0, e.Size))
		}
		r.partial = r.partial || e.State == scan.Partial || e.State == scan.Unavailable
		if aiCanRecycle(e) {
			r.recycleBytes = addSpaceBytes(r.recycleBytes, max(0, e.Size))
			r.recycleCount++
		}
		if aiRebuildable(e) {
			r.candidateBytes = addSpaceBytes(r.candidateBytes, max(0, e.Size))
		}
	}
	delete(tools, "")
	r.toolCount = len(tools)
	r.tools, r.purposes = []string{aiAllTools}, []string{aiAllKinds}
	for tool := range tools {
		r.tools = append(r.tools, tool)
	}
	for purpose := range purposes {
		r.purposes = append(r.purposes, purpose)
	}
	slices.Sort(r.tools[1:])
	slices.Sort(r.purposes[1:])
	if !slices.Contains(r.tools, r.tool) || !slices.Contains(r.purposes, r.purpose) {
		if !slices.Contains(r.tools, r.tool) {
			r.tool = aiAllTools
		}
		if !slices.Contains(r.purposes, r.purpose) {
			r.purpose = aiAllKinds
		}
		d.filter()
		r.dirty = false
	}
	d.prepareAIList()
	if r.folderPath != "" && indexOfAIParent(d, r.folderPath, r.folderTool) < 0 {
		r.folderPath, r.folderTool = "", ""
		r.folderRow = -1
		r.folderList = native.ListState{}
	}
	r.row = -1
	for row, i := range r.listEntries {
		entry := d.result.Entries[i]
		if entry.Path == r.focusedPath && entry.AI.Tool == r.focusedTool {
			r.row = row
		}
	}
	if r.row < 0 {
		r.focusedPath, r.focusedTool = "", ""
		if len(r.listEntries) > 0 {
			r.row = 0
			e := d.result.Entries[r.listEntries[0]]
			r.focusedPath, r.focusedTool = e.Path, e.AI.Tool
		}
	}
	d.aiSelection()
}

func (d *pageData) prepareAIList() {
	r := &d.ai
	r.listEntries = r.listEntries[:0]
	r.children = make(map[int][]int)
	r.groups = make(map[int]aiGroupSummary)
	parents := make(map[string]int)
	for i, e := range d.result.Entries {
		if e.AI != nil && e.AI.IncludedIn == "" && e.Directory {
			parents[aiEntryKey(e)] = i
		}
	}
	grouped := make(map[int]int)
	for _, i := range d.visible {
		e := d.result.Entries[i]
		if e.AI == nil || e.AI.IncludedIn == "" {
			continue
		}
		parent, ok := parents[e.AI.Tool+"\x00"+e.AI.IncludedIn]
		if !ok || parent == i {
			continue
		}
		r.children[parent] = append(r.children[parent], i)
		if aiCanRecycle(e) {
			summary := r.groups[parent]
			summary.cleanable++
			summary.bytes = addSpaceBytes(summary.bytes, max(0, e.Size))
			r.groups[parent] = summary
		}
		grouped[i] = parent
	}
	added := make(map[int]bool)
	appendRow := func(i int) {
		if !added[i] {
			r.listEntries = append(r.listEntries, i)
			added[i] = true
		}
	}
	for _, i := range d.visible {
		if parent, ok := grouped[i]; ok {
			appendRow(parent)
			continue
		}
		appendRow(i)
	}
}

func (d *pageData) aiSelection() {
	r := &d.ai
	r.selectionDirty = false
	r.hiddenSelected = d.count
	for _, i := range d.visible {
		if i < len(d.selected) && d.selected[i] {
			r.hiddenSelected--
		}
	}
	for parent, children := range r.children {
		summary := r.groups[parent]
		summary.selected = 0
		for _, i := range children {
			if d.selected[i] {
				summary.selected++
			}
		}
		r.groups[parent] = summary
	}
	r.scopeHiddenSelected, r.visibleRecycleCount = d.count, 0
	r.candidates = r.candidates[:0]
	for _, i := range d.aiScope() {
		e := d.result.Entries[i]
		if d.selected[i] {
			r.scopeHiddenSelected--
		}
		if aiCanRecycle(e) {
			r.visibleRecycleCount++
		}
		if aiRebuildable(e) {
			r.candidates = append(r.candidates, i)
		}
	}
}

func (d *pageData) aiScope() []int {
	if d.ai.folderPath != "" {
		if i := indexOfAIParent(d, d.ai.folderPath, d.ai.folderTool); i >= 0 {
			if children := d.ai.children[i]; len(children) > 0 {
				return children
			}
			if row := slices.Index(d.visible, i); row >= 0 {
				return d.visible[row : row+1]
			}
		}
		return nil
	}
	return d.visible
}

func (d *pageData) openAIFolder(row int) {
	r := &d.ai
	r.row = row
	e := d.result.Entries[r.listEntries[row]]
	r.focusedPath, r.focusedTool = e.Path, e.AI.Tool
	r.folderPath, r.folderTool = r.focusedPath, r.focusedTool
	r.folderRow, r.folderList = -1, native.ListState{}
	r.showInfo, r.expandedPath, r.selectionDirty = false, "", true
	r.restoreFocus = true
}

func (d *pageData) closeAIFolder() {
	r := &d.ai
	r.folderPath, r.folderTool, r.expandedPath = "", "", ""
	r.folderList, r.selectionDirty = native.ListState{}, true
	r.restoreFocus = true
}

func (d *pageData) focusedAIEntry() (scan.Entry, bool) {
	if row := d.ai.row; row >= 0 && row < len(d.ai.listEntries) {
		entry := d.result.Entries[d.ai.listEntries[row]]
		return entry, entry.AI != nil
	}
	return scan.Entry{}, false
}

func (a *app) aiView(c *native.Context) {
	d := a.pages[page(scan.AI)]
	a.workflowHeader(c, d)
	if !d.scanned {
		if a.busy {
			a.scanActivity(c)
			return
		}
		a.emptyState(c, "整理 AI 工具与项目空间", "查看工作目录和运行环境，审阅可重建产物、旧会话和本地模型")
		a.workflowNotice(c, d)
		return
	}
	d.prepareAI()
	if d.ai.folderPath != "" && c.Shortcut(native.Cmd, native.KeyLeft) {
		d.closeAIFolder()
	}
	native.Column(c).Key("ai-review-panel").FillWidth().Grow(1).MinHeight(0).Clip().Children(func() {
		if d.ai.folderPath == "" {
			a.aiSummary(c, d)
			a.aiToolbar(c, d)
		} else {
			a.aiFolderHeader(c, d)
		}
		if a.busy {
			native.Progress(c, -1).FillWidth().Height(2)
		}
		if len(d.result.Entries) == 0 {
			title, detail := "暂无已识别的工具数据", "扫描常用 AI 工具的存储位置与登记的项目目录"
			if d.result.Canceled {
				title, detail = "扫描已取消", "重新扫描以完成工具数据盘点"
			} else if d.result.Skipped > 0 {
				title, detail = "部分工具数据无法读取", "查看下方提示，修复权限或存储位置后重新扫描"
			}
			a.emptyState(c, title, detail)
			return
		}
		if d.ai.folderPath == "" {
			a.aiList(c, d)
		} else {
			a.aiFolderView(c, d)
		}
	})
	a.workflowNotice(c, d)
	a.aiFooter(c, d)
}

func (a *app) aiSummary(c *native.Context, d *pageData) {
	p, r := a.palette, &d.ai
	native.Row(c).FillWidth().Height(76).Gap(20).AlignItems(native.Center).BorderWidth(1, 0, 1, 0).BorderColor(p.border).Children(func() {
		native.Column(c).Gap(4).Children(func() {
			native.Text(c, i18n.T("removable_candidates")).FontSize(11).TextColor(p.muted)
			numericTransition(c, native.Text(c, i18n.Text(system.Bytes(r.recycleBytes))).FontSize(24).Bold().TextColor(p.accent))
		})
		label := system.Bytes(r.bytes)
		if r.partial {
			label += " +"
		}
		native.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
			for _, metric := range []struct{ label, value string }{
				{"已识别占用", label}, {"已识别工具", fmt.Sprintf("%d 个", r.toolCount)},
			} {
				native.Row(c).FillWidth().Gap(6).Children(func() {
					native.Text(c, i18n.Text(metric.label)).FontSize(11).TextColor(p.muted)
					native.Text(c, i18n.Text(metric.value)).MinWidth(0).FontSize(11).TextColor(p.muted).MaxLines(1)
				})
			}
		})
		if native.TextInput(c, &d.query).Label(i18n.T("search_ai_data")).Placeholder(i18n.T("search_project_name_or_path")).Width(184).Height(30).Disabled(a.busy).Changed() {
			d.filter()
			d.prepareAI()
		}
	})
}

func (a *app) aiToolbar(c *native.Context, d *pageData) {
	native.Row(c).FillWidth().Height(48).Gap(8).AlignItems(native.Center).BorderWidth(0, 0, 1, 0).BorderColor(a.palette.border).Children(func() {
		if localizedSelect(c, &d.ai.tool, d.ai.tools).Label(i18n.T("filter_ai_tools")).Width(140).Height(30).FontSize(11).Disabled(a.busy).Changed() {
			d.filter()
			d.prepareAI()
		}
		if localizedSelect(c, &d.ai.purpose, d.ai.purposes).Label(i18n.T("filter_by_purpose")).Width(128).Height(30).FontSize(11).Disabled(a.busy).Changed() {
			d.filter()
			d.prepareAI()
		}
		if d.ai.availability == "" {
			d.ai.availability = "全部项目"
		}
		if localizedSelect(c, &d.ai.availability, []string{"全部项目", "可清理", "仅查看"}).Label(i18n.T("filter_cleanup_status")).Width(104).Height(30).FontSize(11).Disabled(a.busy).Changed() {
			d.filter()
			d.prepareAI()
		}
	})
}

// Keep the virtual row's selection surface neutral. Its child controls retain
// the normal theme, including green checkboxes and primary actions.
func (a *app) aiReviewList(c *native.Context, key string, state *native.ListState, count int, build func(native.ListRow)) native.Element {
	theme := c.Theme()
	rowTheme := *theme
	rowTheme.Accent, rowTheme.InactiveAccent, rowTheme.AccentText = a.palette.canvas, a.palette.canvas, a.palette.text
	c.SetTheme(&rowTheme)
	defer c.SetTheme(theme)
	return native.List(c.Key(key), state, count).Grow(1).FillWidth().MinHeight(0).Disabled(a.busy).Rows(func(row native.ListRow) {
		c.SetTheme(theme)
		defer c.SetTheme(&rowTheme)
		build(row)
	})
}

func (a *app) aiList(c *native.Context, d *pageData) {
	r, p := &d.ai, a.palette
	if len(r.listEntries) == 0 {
		native.Column(c).Grow(1).FillWidth().Center().Gap(10).Children(func() {
			native.Text(c, i18n.T("no_matching_items")).FontSize(13).TextColor(p.muted)
			if native.Button(c, i18n.T("clear_filters")).FontSize(11).Height(30).Disabled(a.busy).Clicked() {
				d.query, r.tool, r.purpose, r.availability = "", aiAllTools, aiAllKinds, "全部项目"
				d.filter()
			}
		})
		return
	}
	d.list.Key = func(row int) any { return aiEntryKey(d.result.Entries[r.listEntries[row]]) }
	d.list.Label = func(row int) string { return d.result.Entries[r.listEntries[row]].Name }
	d.list.Selected = &r.row
	list := a.aiReviewList(c, "ai-root-list", &d.list, len(r.listEntries), func(row native.ListRow) {
		i := r.listEntries[row.Index]
		e := d.result.Entries[i]
		bg := native.Transparent
		if row.Selected() {
			bg = p.wash(p.violet)
		}
		native.Row(c).Key("ai-row-"+aiEntryKey(e)).FillWidth().Height(60).Padding(0, 12).Gap(12).AlignItems(native.Center).Background(bg).BorderWidth(0, 0, 1, 0).BorderColor(p.border).Children(func() {
			a.aiCheckbox(c, d, i)
			label := "查看 " + e.Name
			if e.Directory {
				label = "打开 " + e.Name
			}
			b := native.ButtonBase(c.Key("ai-open-" + aiEntryKey(e))).Grow(1).MinWidth(0).FillHeight().Padding(0).Background(native.Transparent).TextColor(p.text).Label(i18n.Text(label)).Disabled(a.busy)
			if b.Hovered() {
				b.Background(p.wash(p.violet))
			}
			b.Children(func() {
				native.Row(c).FillWidth().Gap(12).AlignItems(native.Center).Children(func() {
					a.icon(c, aiSymbol(e), 22, p.categoryColor(aiKindLabel(e.AI.Kind)))
					native.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
						native.Row(c).FillWidth().MinWidth(0).Gap(10).AlignItems(native.Center).Children(func() {
							native.Text(c, i18n.Text(e.Name)).MinWidth(0).FontSize(13).Bold().TextColor(p.text).MaxLines(1).Tooltip(i18n.Text(e.Name))
							native.Text(c, i18n.Text(e.AI.Tool+" · "+aiKindLabel(e.AI.Kind))).MinWidth(0).FontSize(10).TextColor(p.muted).MaxLines(1)
						})
						native.Text(c, displayPath(e.Path, a.home)).FillWidth().FontSize(11).TextColor(p.muted).MaxLines(1).TruncateMiddle().Tooltip(i18n.Text(e.Path))
					})
					native.Column(c).Width(144).Shrink(0).AlignItems(native.End).Gap(6).Children(func() {
						native.Text(c, i18n.Text(spaceSize(e))).FontSize(13).Bold().TextColor(p.text)
						label, color := aiAvailability(e), p.muted
						if summary := r.groups[i]; summary.cleanable > 0 {
							label, color = "可清理 "+system.Bytes(summary.bytes), p.accent
							if summary.selected > 0 {
								label = fmt.Sprintf("已选 %d 项 · %s", summary.selected, label)
							}
						} else if aiCanRecycle(e) {
							color = p.accent
						}
						if label != "仅查看" {
							native.Text(c, i18n.Text(label)).FontSize(10).TextColor(color).MaxLines(1).Tooltip(i18n.Text(label))
						}
					})
					a.icon(c, "arrow", 12, p.muted)
				})
			})
			if b.Clicked() {
				d.openAIFolder(row.Index)
			}
			if native.Button(c.Key("ai-reveal-"+aiEntryKey(e)), i18n.T("show")).FontSize(11).Border(0, native.Transparent).Background(native.Transparent).Tooltip(i18n.T("show_in_finder")).Disabled(a.busy).Clicked() {
				mygo.Shell.ShowItemInFolder(e.Path)
			}
		})
	})
	if list.Changed() && r.row >= 0 && r.row < len(r.listEntries) {
		e := d.result.Entries[r.listEntries[r.row]]
		r.focusedPath, r.focusedTool = e.Path, e.AI.Tool
	}
	if list.Submitted() && r.row >= 0 && r.row < len(r.listEntries) {
		d.openAIFolder(r.row)
	}
	if r.restoreFocus && r.folderPath == "" && d.list.Focus(c) {
		r.restoreFocus = false
	}
}

func aiSymbol(e scan.Entry) string {
	if e.AI.Kind == scan.AIArtifact {
		return "code"
	}
	if e.Directory {
		return "folder"
	}
	return "file"
}

func (a *app) aiCheckbox(c *native.Context, d *pageData, index int) bool {
	e := d.result.Entries[index]
	if !aiCanRecycle(e) {
		native.Box(c).Width(16).Shrink(0)
		return false
	}
	if native.Checkbox(c.Key("ai-select-"+aiEntryKey(e)), &d.selected[index], "").Label(i18n.Text(aiSelectionLabel(e))).Disabled(a.busy || d.needsRescan() || a.configProblem != "" || a.retention != nil).Changed() {
		a.notePolicySelection(d, index)
		d.recount()
		if d.ai.folderPath != "" {
			d.ai.restoreFocus = true
		}
		return true
	}
	return false
}

func (a *app) aiFolderHeader(c *native.Context, d *pageData) {
	p, r := a.palette, &d.ai
	e, ok := a.aiFolderParent(d)
	if !ok {
		return
	}
	native.Row(c).FillWidth().Height(42).Gap(8).AlignItems(native.Center).BorderWidth(1, 0, 1, 0).BorderColor(p.border).Children(func() {
		b := native.ButtonBase(c).Label(i18n.T("back_to_ai_development")).Tooltip(i18n.T("back_to_list_2")).Height(28).PaddingX(0).Gap(6).Background(native.Transparent).TextColor(p.muted)
		b.Children(func() {
			a.icon(c, "arrow", 11, p.muted).Rotate(180)
			native.Text(c, i18n.T("ai_development")).FontSize(11).TextColor(p.muted)
		})
		if b.Clicked() {
			d.closeAIFolder()
		}
		a.icon(c, "arrow", 10, p.muted)
		native.Text(c, i18n.Text(e.Name)).Grow(1).MinWidth(0).FontSize(11).TextColor(p.text).MaxLines(1).Tooltip(i18n.Text(e.Name))
		if native.Button(c, i18n.T("show_location")).Label(i18n.T("show_in_finder")).FontSize(11).Height(28).Background(native.Transparent).Border(0, native.Transparent).Disabled(a.busy).Clicked() {
			mygo.Shell.ShowItemInFolder(e.Path)
		}
	})
	native.Column(c).FillWidth().Padding(16, 12).Gap(12).Children(func() {
		native.Row(c).FillWidth().Gap(12).AlignItems(native.Center).Children(func() {
			if aiCanRecycle(e) {
				a.aiCheckbox(c, d, indexOfAIParent(d, e.Path, e.AI.Tool))
			}
			a.icon(c, aiSymbol(e), 24, p.categoryColor(aiKindLabel(e.AI.Kind)))
			native.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
				native.Row(c).FillWidth().MinWidth(0).Gap(8).AlignItems(native.Center).Children(func() {
					native.Text(c, i18n.Text(e.Name)).MinWidth(0).FontSize(16).Bold().TextColor(p.text).MaxLines(1).Tooltip(i18n.Text(e.Name))
					native.Text(c, i18n.Text(e.AI.Tool+" · "+aiKindLabel(e.AI.Kind))).MinWidth(0).FontSize(10).TextColor(p.muted).MaxLines(1)
				})
				native.Text(c, displayPath(e.Path, a.home)).FillWidth().FontSize(11).TextColor(p.muted).MaxLines(1).TruncateMiddle().Tooltip(i18n.Text(e.Path))
			})
			native.Column(c).Shrink(0).AlignItems(native.End).Gap(5).Children(func() {
				native.Text(c, i18n.Text(spaceSize(e))).FontSize(20).Bold().TextColor(p.text)
			})
		})
		note := e.AI.Impact
		if !aiCanRecycle(e) {
			note = fallback(e.Note, note)
		}
		if note != "" && len(r.children[indexOfAIParent(d, e.Path, e.AI.Tool)]) > 0 {
			native.Text(c, i18n.Text(note)).FillWidth().FontSize(11).TextColor(p.muted).MaxLines(2).Tooltip(i18n.Text(note))
		}
	})
	if children := r.children[indexOfAIParent(d, e.Path, e.AI.Tool)]; len(children) > 0 {
		native.Row(c).FillWidth().Height(38).PaddingX(16).Gap(10).AlignItems(native.Center).BorderWidth(1, 0, 1, 0).BorderColor(p.border).Children(func() {
			native.Text(c, i18n.T("recognized_content")).FontSize(11).Bold().TextColor(p.text).Tooltip(i18n.T("folder_size_is_measured_as_a_whole_only_recognized_sessions_mode"))
			summary := r.groups[indexOfAIParent(d, e.Path, e.AI.Tool)]
			label := fmt.Sprintf("%d 项", len(children))
			if summary.cleanable > 0 {
				label += fmt.Sprintf(" · %d 项可清理", summary.cleanable)
			}
			if d.query != "" || r.purpose != aiAllKinds || r.availability != "全部项目" {
				label += " · 已筛选"
			}
			native.Text(c, i18n.Text(label)).Grow(1).MinWidth(0).FontSize(10).TextColor(p.muted).MaxLines(1)
			b := native.ButtonBase(c).Height(26).PaddingX(0).Gap(6).Background(native.Transparent).Label(i18n.T("directory_info")).Expanded(r.showInfo)
			b.Children(func() {
				native.Text(c, i18n.T("directory_info")).FontSize(11).TextColor(p.muted)
				arrow := a.icon(c, "arrow", 10, p.muted)
				if r.showInfo {
					arrow.Rotate(90)
				}
			})
			if b.Clicked() {
				r.showInfo = !r.showInfo
				if r.showInfo {
					// Reveal the inserted first row instead of keeping the old
					// child anchor, which would hide the information above it.
					r.folderList.ScrollTo(0, native.Start)
				}
			}
		})
	}
}

// Details share the directory's virtual list; expanding them never creates
// another scrolling surface or reads files during rendering.
func (a *app) aiEntryInfo(c *native.Context, e scan.Entry) {
	native.Column(c).FillWidth().Padding(4, 16, 12).Children(func() {
		if !aiCanRecycle(e) && e.Note != "" {
			a.aiDetailField(c, "保留原因", e.Note)
		}
		label := "用途说明"
		if aiCanRecycle(e) {
			label = "清理后影响"
		}
		if e.AI.Impact != "" {
			a.aiDetailField(c, label, e.AI.Impact)
		}
		if e.AI.Kind == scan.AISession {
			a.aiDetailField(c, "会话保留", fmt.Sprintf("至少保留 %d 天，按会话与文件更新时间复核", max(90, a.config.CacheDays)))
		}
		if refs := e.AI.References; refs != nil {
			if refs.WholeRepository {
				a.aiDetailField(c, "清理范围", "全部缓存版本与权重")
			}
			status := "未完整确认；已确认大小仅为可核对的部分"
			if refs.Complete {
				status = "本地引用已确认（布局与文件大小）"
			}
			a.aiDetailField(c, "引用状态", status)
			names := strings.Join(refs.Names, "、")
			if names == "" {
				names = "未找到已确认的引用名称"
				if refs.Complete {
					names = "未发现本地 refs 引用"
				}
			}
			nameLabel, sizeLabel := "引用名称", "引用大小"
			if refs.WholeRepository {
				nameLabel, sizeLabel = "缓存版本", "权重大小"
			}
			a.aiDetailField(c, nameLabel, names)
			a.aiDetailField(c, sizeLabel, system.Bytes(refs.ConfirmedBytes))
			if refs.Shared {
				a.aiDetailField(c, "共享数据", "共享数据保留；引用大小已计入上级，不计入可回收容量")
			}
			a.aiDetailField(c, "使用情况", "只核对了本地工具引用，未检查外部项目")
		}
		if !e.Modified.IsZero() {
			a.aiDetailField(c, "最后修改", e.Modified.Local().Format("2006-01-02 15:04"))
		}
		if e.AI.Project != "" {
			label := "所属项目"
			if e.AI.Kind == scan.AIModel {
				label = "模型来源"
			}
			a.aiDetailField(c, label, displayPath(e.AI.Project, a.home))
		}
		a.aiDetailField(c, "路径", displayPath(e.Path, a.home))
		if e.AI.Evidence != "" {
			a.aiDetailField(c, "来源", e.AI.Evidence)
		}
		if e.AllocatedKnown {
			a.aiDetailField(c, "分配占用", system.Bytes(e.Allocated))
		}
		if e.AI.IncludedIn != "" {
			a.aiDetailField(c, "容量统计", "已计入 "+displayPath(e.AI.IncludedIn, a.home))
		}
	})
}

func (a *app) aiDetailField(c *native.Context, label, value string) {
	native.Row(c).FillWidth().Padding(10, 0).Gap(16).BorderWidth(0, 0, 1, 0).BorderColor(a.palette.border).Children(func() {
		native.Text(c, i18n.Text(label)).Width(64).Shrink(0).FontSize(11).TextColor(a.palette.muted)
		native.Text(c, i18n.Text(value)).Grow(1).MinWidth(0).FontSize(12).TextColor(a.palette.text).Tooltip(i18n.Text(value))
	})
}

func (a *app) aiFolderView(c *native.Context, d *pageData) {
	r := &d.ai
	parent := indexOfAIParent(d, r.folderPath, r.folderTool)
	if parent < 0 {
		return
	}
	entries := r.children[parent]
	info := r.showInfo || len(entries) == 0
	count := len(entries)
	if info {
		count++
	}
	r.folderList.Key = func(row int) any {
		if info {
			if row == 0 {
				return "info:" + aiEntryKey(d.result.Entries[parent])
			}
			row--
		}
		return aiEntryKey(d.result.Entries[entries[row]])
	}
	r.folderList.Label = func(row int) string {
		if info {
			if row == 0 {
				return "目录信息"
			}
			row--
		}
		return d.result.Entries[entries[row]].Name
	}
	r.folderList.Selected = &r.folderRow
	if len(entries) == 0 {
		r.folderList.Selected = nil
	}
	list := a.aiReviewList(c, "ai-directory-"+aiEntryKey(d.result.Entries[parent]), &r.folderList, count, func(row native.ListRow) {
		index := row.Index
		if info {
			if index == 0 {
				a.aiEntryInfo(c, d.result.Entries[parent])
				return
			}
			index--
		}
		a.aiFolderChildRow(c, d, entries[index], row.Index)
	})
	if list.Submitted() {
		row := r.folderRow
		if info {
			row--
		}
		if row >= 0 && row < len(entries) {
			path := d.result.Entries[entries[row]].Path
			if r.expandedPath == path {
				path = ""
			}
			r.expandedPath = path
		}
	}
	if r.restoreFocus && r.folderList.Focus(c) {
		r.restoreFocus = false
	}
}

func (a *app) aiFolderParent(d *pageData) (scan.Entry, bool) {
	i := indexOfAIParent(d, d.ai.folderPath, d.ai.folderTool)
	if i < 0 {
		return scan.Entry{}, false
	}
	return d.result.Entries[i], true
}

func aiEntryKey(e scan.Entry) string { return e.AI.Tool + "\x00" + e.Path }

func indexOfAIParent(d *pageData, path, tool string) int {
	for _, i := range d.ai.listEntries {
		e := d.result.Entries[i]
		if e.Path == path && e.AI.Tool == tool {
			return i
		}
	}
	return -1
}

func (a *app) aiFolderChildRow(c *native.Context, d *pageData, index, row int) {
	p, r := a.palette, &d.ai
	e := d.result.Entries[index]
	expanded := r.expandedPath == e.Path
	background := native.Transparent
	if expanded {
		background = p.wash(p.violet)
	}
	native.Column(c).Key("ai-folder-child-"+e.Path).FillWidth().BorderWidth(0, 0, 1, 0).BorderColor(p.border).Children(func() {
		native.Row(c).FillWidth().Height(60).PaddingX(12).Gap(12).AlignItems(native.Center).Background(background).Children(func() {
			if a.aiCheckbox(c, d, index) {
				r.folderList.Choose(row)
			}
			detail := fallback(e.AI.Impact, e.Note)
			if !aiCanRecycle(e) {
				detail = fallback(e.Note, detail)
			}
			b := native.ButtonBase(c.Key("ai-child-info-" + e.Path)).Grow(1).MinWidth(0).FillHeight().Padding(0).Background(native.Transparent).TextColor(p.text).Label(i18n.Text("查看 " + e.Name)).Tooltip(i18n.Text(detail)).Expanded(expanded).Disabled(a.busy)
			if b.Hovered() {
				b.Background(p.wash(p.violet))
			}
			b.Children(func() {
				native.Row(c).FillWidth().Gap(12).AlignItems(native.Center).Children(func() {
					a.icon(c, aiSymbol(e), 22, p.categoryColor(aiKindLabel(e.AI.Kind)))
					native.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
						name := e.Name
						if relative, err := filepath.Rel(r.folderPath, e.Path); err == nil {
							name = relative
						}
						native.Text(c, i18n.Text(name)).FillWidth().FontSize(13).Bold().TextColor(p.text).MaxLines(1).Tooltip(i18n.Text(e.Path))
						summary := aiKindLabel(e.AI.Kind)
						if !e.Modified.IsZero() {
							summary += " · 修改于 " + e.Modified.Local().Format("2006-01-02")
						}
						native.Text(c, i18n.Text(summary)).FillWidth().FontSize(11).TextColor(p.muted).MaxLines(1).Tooltip(i18n.Text(detail))
					})
					native.Column(c).Width(92).Shrink(0).AlignItems(native.End).Gap(6).Children(func() {
						native.Text(c, i18n.Text(spaceSize(e))).FontSize(13).Bold().TextColor(p.text)
						color := p.muted
						if aiCanRecycle(e) {
							color = p.accent
						}
						if aiAvailability(e) != "仅查看" {
							native.Text(c, i18n.Text(aiAvailability(e))).FontSize(10).TextColor(color)
						}
					})
					arrow := a.icon(c, "arrow", 12, p.muted)
					if expanded {
						arrow.Rotate(90)
					}
				})
			})
			if b.Clicked() {
				r.folderList.Choose(row)
				r.expandedPath = e.Path
				r.restoreFocus = true
				if expanded {
					r.expandedPath = ""
				}
			}
			if native.Button(c.Key("ai-child-reveal-row-"+e.Path), i18n.T("show")).FontSize(11).Border(0, native.Transparent).Background(native.Transparent).Tooltip(i18n.T("show_in_finder")).Disabled(a.busy).Clicked() {
				mygo.Shell.ShowItemInFolder(e.Path)
			}
		})
		if expanded {
			a.aiEntryInfo(c, e)
			native.Row(c).FillWidth().Padding(0, 16, 12).Justify(native.End).Children(func() {
				if native.Button(c.Key("ai-child-reveal-"+e.Path), i18n.T("show_in_finder")).FontSize(11).Height(28).Disabled(a.busy).Clicked() {
					mygo.Shell.ShowItemInFolder(e.Path)
				}
			})
		}
	})
}

func (a *app) aiFooter(c *native.Context, d *pageData) {
	d.prepareAI()
	native.Row(c).FillWidth().Gap(10).AlignItems(native.Center).Children(func() {
		if native.Button(c, i18n.T("select_rebuildable_artifacts")).FontSize(11).Tooltip(i18n.T("select_rebuildable_project_artifacts_in_the_current_list")).Disabled(a.busy || d.needsRescan() || a.configProblem != "" || len(d.ai.candidates) == 0).Clicked() {
			for _, i := range d.ai.candidates {
				d.selected[i] = true
			}
			d.recount()
		}
		if native.Button(c, i18n.T("clear_selection")).FontSize(11).Tooltip(i18n.T("clear_selection_in_the_current_list_keep_selections_in_other_fol")).Disabled(a.busy || d.count == d.ai.scopeHiddenSelected).Clicked() {
			for _, i := range d.aiScope() {
				d.selected[i] = false
				if i < len(d.result.Entries) {
					d.result.Entries[i].Override = false
				}
			}
			d.recount()
		}
		native.Spacer(c)
		d.prepareAI()
		label := fmt.Sprintf("当前可清理 %d 项", d.ai.visibleRecycleCount)
		if d.ai.recycleCount == 0 {
			label = "当前没有可清理项目"
		}
		if d.count > 0 {
			label = fmt.Sprintf("已选 %d 项 · %s", d.count, system.Bytes(d.bytes))
			if d.ai.scopeHiddenSelected > 0 {
				outside := "筛选外"
				if d.ai.folderPath != "" {
					outside = "当前列表外"
				}
				label += fmt.Sprintf(" · %s %d 项", outside, d.ai.scopeHiddenSelected)
			}
		}
		native.Text(c, i18n.Text(label)).MinWidth(0).FontSize(11).TextColor(a.palette.muted).MaxLines(1).Tooltip(i18n.Text(label))
		if a.primary(c, "移入废纸篓…").Disabled(a.busy || d.needsRescan() || d.count == 0 || a.configProblem != "").Clicked() {
			a.recycle()
		}
	})
}

func (d *pageData) aiMatches(e scan.Entry) bool {
	if e.AI == nil {
		return false
	}
	return (d.ai.availability == "" || d.ai.availability == "全部项目" ||
		d.ai.availability == "可清理" && aiCanRecycle(e) || d.ai.availability == "仅查看" && !aiCanRecycle(e)) &&
		(d.ai.tool == "" || d.ai.tool == aiAllTools || e.AI.Tool == d.ai.tool) &&
		(d.ai.purpose == "" || d.ai.purpose == aiAllKinds || aiKindLabel(e.AI.Kind) == d.ai.purpose)
}

func aiAvailability(e scan.Entry) string {
	if aiCanRecycle(e) {
		return "可清理"
	}
	return "仅查看"
}

func aiSearchText(e scan.Entry) string {
	if e.AI == nil {
		return ""
	}
	return strings.Join([]string{e.AI.Tool, e.AI.Project, aiKindLabel(e.AI.Kind), e.AI.Impact, e.AI.Evidence, e.AI.SessionID, e.AI.ModelID}, " ")
}
