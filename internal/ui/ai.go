package ui

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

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
	focusedPath                 string
	bytes, candidateBytes       int64
	recycleBytes                int64
	recycleCount                int
	visibleRecycleCount         int
	toolCount                   int
	candidates                  []int
	hiddenSelected              int
	partial                     bool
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
	if !e.Removable || e.AI == nil {
		return false
	}
	return e.AI.Kind == scan.AIArtifact ||
		e.AI.Kind == scan.AISession && e.AI.Action == scan.AIActionSession ||
		e.AI.Kind == scan.AIModel && e.AI.Action == scan.AIActionModel
}

func aiRebuildable(e scan.Entry) bool {
	return e.Removable && e.AI != nil && e.AI.Kind == scan.AIArtifact
}

func aiSelectionLabel(e scan.Entry) string {
	label := "选择产物 "
	if e.AI != nil && e.AI.Kind == scan.AISession {
		label = "选择会话 "
	} else if e.AI != nil && e.AI.Kind == scan.AIModel {
		label = "选择模型 "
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
	r.row = -1
	r.visibleRecycleCount = 0
	r.candidates = r.candidates[:0]
	for row, i := range d.visible {
		entry := d.result.Entries[i]
		if entry.Path == r.focusedPath {
			r.row = row
		}
		if aiCanRecycle(entry) {
			r.visibleRecycleCount++
		}
		if aiRebuildable(entry) {
			r.candidates = append(r.candidates, i)
		}
	}
	if r.row < 0 {
		r.focusedPath = ""
		if len(d.visible) > 0 {
			r.row = 0
			r.focusedPath = d.result.Entries[d.visible[0]].Path
		}
	}
	d.aiSelection()
}

func (d *pageData) aiSelection() {
	d.ai.selectionDirty = false
	d.ai.hiddenSelected = d.count
	for _, i := range d.visible {
		if i < len(d.selected) && d.selected[i] {
			d.ai.hiddenSelected--
		}
	}
}

func (d *pageData) focusedAIEntry() (scan.Entry, bool) {
	if row := d.ai.row; row >= 0 && row < len(d.visible) {
		entry := d.result.Entries[d.visible[row]]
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
		a.emptyState(c, "整理 AI 工具与项目空间", "盘点工作目录与运行环境，分别审阅可重建产物、旧会话与本地模型")
		a.workflowNotice(c, d)
		return
	}
	d.prepareAI()
	a.aiSummary(c, d)
	native.Column(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
		a.aiToolbar(c, d)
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
		native.Row(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
			a.aiList(c, d)
			a.aiDetail(c, d)
		})
	})
	a.workflowNotice(c, d)
	a.aiFooter(c, d)
}

func (a *app) aiSummary(c *native.Context, d *pageData) {
	p, r := a.palette, &d.ai
	native.Row(c).FillWidth().Height(68).Padding(0, 0, 12).Gap(28).AlignItems(native.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.border).Children(func() {
		label := system.Bytes(r.bytes)
		if r.partial {
			label += " +"
		}
		for _, metric := range []struct {
			label, value string
			color        native.Color
		}{
			{"已识别占用", label, p.violet}, {"可清理候选", system.Bytes(r.recycleBytes), p.accent}, {"已识别工具", fmt.Sprintf("%d 个", r.toolCount), p.blue},
		} {
			native.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(5).Children(func() {
				native.Text(c, metric.label).FontSize(11).TextColor(p.muted)
				numericTransition(c, native.Text(c, metric.value).FontSize(22).Bold().TextColor(metric.color))
			})
		}
	})
}

func (a *app) aiToolbar(c *native.Context, d *pageData) {
	native.Row(c).FillWidth().Height(46).Gap(8).AlignItems(native.Center).BorderWidth(0, 0, 1, 0).BorderColor(a.palette.border).Children(func() {
		if native.Select(c, &d.ai.tool, d.ai.tools).Label("筛选 AI 工具").Width(156).Height(30).FontSize(11).Disabled(a.busy).Changed() {
			d.filter()
			d.prepareAI()
		}
		if native.Select(c, &d.ai.purpose, d.ai.purposes).Label("筛选数据用途").Width(128).Height(30).FontSize(11).Disabled(a.busy).Changed() {
			d.filter()
			d.prepareAI()
		}
		if d.ai.availability == "" {
			d.ai.availability = "全部项目"
		}
		if native.Select(c, &d.ai.availability, []string{"全部项目", "可清理", "仅查看"}).Label("筛选清理状态").Width(104).Height(30).FontSize(11).Disabled(a.busy).Changed() {
			d.filter()
			d.prepareAI()
		}
		if native.TextInput(c, &d.query).Label("搜索 AI 数据").Placeholder("搜索项目、名称或路径").Grow(1).MinWidth(80).Height(30).Disabled(a.busy).Changed() {
			d.filter()
			d.prepareAI()
		}
	})
}

func (a *app) aiList(c *native.Context, d *pageData) {
	r, p := &d.ai, a.palette
	if len(d.visible) == 0 {
		native.Column(c).Grow(1).MinWidth(0).FillHeight().Center().Gap(8).Children(func() {
			native.Text(c, "没有匹配项目").FontSize(13).TextColor(p.muted)
			native.Text(c, "调整工具、用途或搜索条件").FontSize(11).TextColor(p.muted)
		})
		return
	}
	d.list.Key = func(row int) any { return d.result.Entries[d.visible[row]].Path }
	d.list.Label = func(row int) string { return d.result.Entries[d.visible[row]].Name }
	d.list.Selected = &r.row
	list := native.List(c, &d.list, len(d.visible)).Grow(1).MinWidth(0).FillHeight().MinHeight(0).Disabled(a.busy).Rows(func(row native.ListRow) {
		i := d.visible[row.Index]
		e := d.result.Entries[i]
		background := native.Transparent
		if row.Selected() {
			background = p.wash(p.violet)
		}
		native.Row(c).Key("ai-row-"+e.Path).FillWidth().Height(66).Padding(9, 10).Gap(10).AlignItems(native.Center).Background(background).BorderWidth(0, 0, 1, 0).BorderColor(p.border).Transition(colorTransition).Children(func() {
			if aiCanRecycle(e) {
				if native.Checkbox(c.Key("ai-select-"+e.Path), &d.selected[i], "").Label(aiSelectionLabel(e)).Disabled(a.busy || d.needsRescan() || a.configProblem != "").Changed() {
					d.recount()
				}
			} else {
				native.Box(c).Width(16).Shrink(0)
			}
			symbol := "folder"
			if e.AI != nil && e.AI.Kind == scan.AIArtifact {
				symbol = "code"
			} else if !e.Directory {
				symbol = "file"
			}
			iconColor := p.categoryColor(aiKindLabel(e.AI.Kind))
			a.icon(c, symbol, 17, iconColor)
			native.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
				native.Text(c, e.Name).FontSize(13).Bold().TextColor(p.text).MaxLines(1).Tooltip(e.Name)
				label := e.Category
				if e.AI != nil {
					label = e.AI.Tool + " · " + aiKindLabel(e.AI.Kind)
					if project := e.AI.Project; project != "" && e.AI.Kind == scan.AIArtifact {
						label += " · " + filepath.Base(project)
					}
				}
				native.Text(c, aiAvailability(e)+" · "+label).FontSize(11).TextColor(p.muted).MaxLines(1).Tooltip(aiAvailability(e) + " · " + label)
			})
			native.Text(c, spaceSize(e)).FontSize(11).TextColor(p.muted).Shrink(0)
		})
	})
	if list.Changed() && r.row >= 0 && r.row < len(d.visible) {
		r.focusedPath = d.result.Entries[d.visible[r.row]].Path
	}
}

func (a *app) aiDetail(c *native.Context, d *pageData) {
	p := a.palette
	native.Column(c).Width(268).Shrink(0).FillHeight().MinHeight(0).BorderWidth(0, 0, 0, 1).BorderColor(p.border).Children(func() {
		e, ok := d.focusedAIEntry()
		if !ok {
			native.Column(c).Fill().Padding(18).Center().Children(func() {
				native.Text(c, "选择项目查看详情").FontSize(12).TextColor(p.muted)
			})
			return
		}
		native.Scroll(c.Key("ai-detail-" + e.Path)).Grow(1).MinHeight(0).FillWidth().Children(func() {
			native.Column(c).FillWidth().Padding(18).Gap(16).Children(func() {
				native.Column(c).FillWidth().Gap(6).Children(func() {
					native.Text(c, e.Name).FillWidth().FontSize(17).Bold().Tooltip(e.Name)
					native.Text(c, spaceSize(e)).FontSize(23).Bold().TextColor(p.text)
					native.Text(c, aiAvailability(e)+" · "+e.AI.Tool+" · "+aiKindLabel(e.AI.Kind)).FillWidth().FontSize(11).TextColor(p.muted)
				})
				impactLabel := "用途说明"
				if aiCanRecycle(e) {
					impactLabel = "清理后影响"
				}
				if !aiCanRecycle(e) {
					a.aiDetailField(c, "保留原因", fallback(e.Note, "仅作空间盘点，不直接清理此项"))
				}
				a.aiDetailField(c, impactLabel, fallback(e.AI.Impact, "审阅内容与来源后决定处理方式"))
				if e.AI.Kind == scan.AISession {
					a.aiDetailField(c, "会话保留", fmt.Sprintf("至少保留 %d 天，按会话与文件更新时间复核", max(90, a.config.CacheDays)))
				}
				if e.AI.Project != "" {
					a.aiDetailField(c, "所属项目", displayPath(e.AI.Project, a.home))
				}
				a.aiDetailField(c, "路径", displayPath(e.Path, a.home))
				if e.AI.Evidence != "" {
					a.aiDetailField(c, "来源", e.AI.Evidence)
				}
				capacity := "逻辑大小 " + spaceSize(e)
				if e.AllocatedKnown {
					capacity += "\n分配占用 " + system.Bytes(e.Allocated)
				}
				if e.AI.IncludedIn != "" {
					capacity += "\n已计入上级盘点，汇总时不重复计算"
				}
				a.aiDetailField(c, "容量口径", capacity)
			})
		})
		native.Row(c).FillWidth().Padding(12, 18).Gap(8).Children(func() {
			if aiCanRecycle(e) {
				i := d.visible[d.ai.row]
				label := "选择此项"
				if d.selected[i] {
					label = "取消选择此项"
				}
				if native.Button(c.Key("ai-detail-select"), label).Grow(1).Height(32).FontSize(11).Disabled(a.busy || d.needsRescan() || a.configProblem != "").Clicked() {
					d.selected[i] = !d.selected[i]
					d.recount()
				}
			}
			if native.Button(c.Key("ai-reveal"), "显示位置").Label("在 Finder 中显示").Tooltip("在 Finder 中显示").Grow(1).Height(32).FontSize(11).Disabled(a.busy).Clicked() {
				mygo.Shell.ShowItemInFolder(e.Path)
			}
		})
	})
}

func (a *app) aiDetailField(c *native.Context, label, value string) {
	native.Column(c).FillWidth().Gap(5).Children(func() {
		native.Text(c, label).FontSize(11).TextColor(a.palette.muted)
		native.Text(c, value).FillWidth().FontSize(12).Tooltip(value)
	})
}

func (a *app) aiFooter(c *native.Context, d *pageData) {
	native.Row(c).FillWidth().Gap(10).AlignItems(native.Center).Children(func() {
		if native.Button(c, "选择可重建产物").FontSize(11).Tooltip("选择当前筛选中的可重建项目产物").Disabled(a.busy || d.needsRescan() || a.configProblem != "" || len(d.ai.candidates) == 0).Clicked() {
			for _, i := range d.ai.candidates {
				d.selected[i] = true
			}
			d.recount()
		}
		if native.Button(c, "取消选择").FontSize(11).Disabled(a.busy || d.count == 0).Clicked() {
			clear(d.selected)
			d.recount()
		}
		native.Spacer(c)
		d.prepareAI()
		label := fmt.Sprintf("%d 项 · 当前可清理 %d 项", len(d.visible), d.ai.visibleRecycleCount)
		if d.ai.recycleCount == 0 {
			label = "仅查看 · 当前没有可清理项目"
		}
		if d.count > 0 {
			label = fmt.Sprintf("已选 %d 项 · %s", d.count, system.Bytes(d.bytes))
			if d.ai.hiddenSelected > 0 {
				label += fmt.Sprintf(" · 筛选外 %d 项", d.ai.hiddenSelected)
			}
		}
		native.Text(c, label).MinWidth(0).FontSize(11).TextColor(a.palette.muted).MaxLines(1).Tooltip(label)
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
