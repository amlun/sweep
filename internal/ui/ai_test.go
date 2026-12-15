package ui

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amlun/sweep/internal/scan"
	native "github.com/egoist/mygo/ui"
)

func aiFixture() (*app, *pageData) {
	a := newApp("/Users/demo")
	a.page = page(scan.AI)
	d := a.pages[a.page]
	d.scanned = true
	d.scannedAt = time.Date(2026, 11, 26, 15, 4, 0, 0, time.Local)
	workspace := a.home + "/.codex/worktrees/task/site"
	d.result.Entries = []scan.Entry{
		{Path: workspace, Name: "site", Size: 4_000_000_000, Directory: true, AI: &scan.AIInfo{Tool: "Codex", Project: a.home + "/Projects/site", Kind: scan.AIWorkspace, Evidence: "Git worktree 注册信息与工具存储位置", Impact: "包含项目源码与工作成果"}},
		{Path: workspace + "/node_modules", Name: "node_modules", Size: 2_000_000_000, Directory: true, Removable: true, AI: &scan.AIInfo{Tool: "Codex", Project: a.home + "/Projects/site", Kind: scan.AIArtifact, IncludedIn: workspace, Evidence: "package.json 与项目产物规则", Impact: "下次运行需要重新安装依赖"}},
		{Path: workspace + "/.next", Name: ".next", Size: 500_000_000, Directory: true, Removable: true, AI: &scan.AIInfo{Tool: "Codex", Project: a.home + "/Projects/site", Kind: scan.AIArtifact, IncludedIn: workspace, Evidence: "Next.js 项目配置", Impact: "下次构建将重新生成缓存"}},
		{Path: a.home + "/.claude/projects/site/session.jsonl", Name: "会话记录", Size: 80_000_000, AI: &scan.AIInfo{Tool: "Claude Code", Project: a.home + "/Projects/site", Kind: scan.AISession, Evidence: "会话存储布局", Impact: "包含可继续的会话历史"}},
		{Path: a.home + "/.cache/huggingface/hub/models--example--model", Name: "example/model", Size: 9_000_000_000, Directory: true, AI: &scan.AIInfo{Tool: "Hugging Face", Kind: scan.AIModel, Evidence: "模型 revision 与 blob 索引", Impact: "模型需重新下载，共享文件需要引用检查"}},
		{Path: a.home + "/Library/Caches/ms-playwright/chromium", Name: "Chromium", Size: 600_000_000, Directory: true, AI: &scan.AIInfo{Tool: "Playwright", Kind: scan.AIRuntime, Evidence: "浏览器安装记录", Impact: "自动化测试使用的浏览器环境"}},
		{Path: a.home + "/.cursor/worktrees/editor", Name: "editor", Size: 1_000_000_000, Directory: true, AI: &scan.AIInfo{Tool: "Cursor", Project: a.home + "/Projects/editor", Kind: scan.AIWorkspace, Evidence: "工具工作目录", Impact: "包含项目代码与任务成果"}},
		{Path: a.home + "/.claude/debug", Name: "调试日志", Size: 50_000_000, Directory: true, AI: &scan.AIInfo{Tool: "Claude Code", Kind: scan.AILog, Evidence: "工具日志存储位置", Impact: "历史运行诊断信息"}},
	}
	d.selected = make([]bool, len(d.result.Entries))
	d.filter()
	return a, d
}

func TestAIInventoryTotalsAvoidDoubleCountingAndKeepReviewData(t *testing.T) {
	a, d := aiFixture()
	d.prepareAI()
	if d.ai.bytes != 14_730_000_000 || d.ai.candidateBytes != 2_500_000_000 || d.ai.toolCount != 5 {
		t.Fatalf("workspace children counted twice or candidates lost: %+v", d.ai)
	}
	if d.count != 0 || len(d.ai.candidates) != 2 || d.ai.row != 0 {
		t.Fatal("inventory began selected or lost its initial detail focus")
	}
	if len(d.ai.children[0]) != 2 || slices.Contains(d.ai.listEntries, 1) || slices.Contains(d.ai.listEntries, 2) {
		t.Fatalf("included artifacts were not grouped beneath their workspace: rows=%v children=%v", d.ai.listEntries, d.ai.children)
	}
	v := native.NewTester(a.view, 960, 680)
	for _, text := range []string{"AI 与开发", "已识别占用", "14.7 GB", "可清理候选", "2.5 GB", "5 个", "扫描于 11-26 15:04"} {
		if !v.HasText(text) {
			t.Fatalf("missing AI review information %q in %v", text, v.Texts())
		}
	}
	for _, name := range []string{"site", "会话记录", "example/model", "Chromium"} {
		if _, exists := v.Access("选择产物 " + name); exists {
			t.Fatalf("inventory item %s offered a cleanup checkbox", name)
		}
	}
	if err := v.Click("打开 site"); err != nil {
		t.Fatal(err)
	}
	if v.HasText("来源") || v.HasText("已识别占用") {
		t.Fatal("directory view repeats the global summary or opens metadata by default")
	}
	if err := v.Click("目录信息"); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"node_modules", ".next", "用途说明", "所属项目", "来源", "Git worktree 注册信息与工具存储位置"} {
		if !v.HasText(text) {
			t.Fatalf("folder view is missing %q", text)
		}
	}
	if err := v.Click("返回 AI 与开发"); err != nil {
		t.Fatal(err)
	}
	if err := v.Click("选择可重建产物"); err != nil {
		t.Fatal(err)
	}
	if d.count != 2 || d.bytes != 2_500_000_000 || d.selected[0] || d.selected[3] || d.selected[4] || d.selected[5] {
		t.Fatalf("artifact selection included inventory state: count=%d selection=%v", d.count, d.selected)
	}
	if err := v.Click("取消选择"); err != nil {
		t.Fatal(err)
	}
	if d.count != 0 {
		t.Fatal("clear selection did not clear AI artifacts")
	}
}

func TestAIFiltersAndSearchIncludeProjectsAndPreserveSelectionScope(t *testing.T) {
	a, d := aiFixture()
	v := native.NewTester(a.view, 960, 680)
	if err := v.Click("打开 site"); err != nil {
		t.Fatal(err)
	}
	if err := v.Click("选择产物 node_modules"); err != nil {
		t.Fatal(err)
	}
	if err := v.Click("返回 AI 与开发"); err != nil {
		t.Fatal(err)
	}
	if err := v.Click("筛选 AI 工具"); err != nil {
		t.Fatal(err)
	}
	if err := v.Click("Claude Code"); err != nil {
		t.Fatal(err)
	}
	if len(d.visible) != 2 || !v.HasText("已选 1 项 · 2.0 GB · 筛选外 1 项") {
		t.Fatalf("tool filter lost scope or hidden selection: visible=%v text=%v", d.visible, v.Texts())
	}
	if state, exists := v.Access("选择可重建产物"); !exists || !state.Disabled {
		t.Fatal("inventory-only tool can select build artifacts")
	}
	d.ai.tool, d.ai.purpose = aiAllTools, "工作目录"
	d.filter()
	v.Frame()
	if len(d.visible) != 2 {
		t.Fatal("purpose filter did not distinguish workspaces from artifacts")
	}
	d.ai.purpose = aiAllKinds
	d.query = "Projects/editor"
	d.filter()
	v.Frame()
	if len(d.visible) != 1 || d.result.Entries[d.visible[0]].Name != "editor" {
		t.Fatal("project attribution is not searchable")
	}
	d.query = "not-present"
	d.filter()
	v.Frame()
	if !v.HasText("没有匹配项目") || d.count != 1 || !v.HasText("已选 1 项 · 2.0 GB · 筛选外 1 项") {
		t.Fatal("empty search hid or changed existing cleanup selections")
	}
	d.query, d.ai.tool, d.ai.purpose = "", "Missing tool", "Missing purpose"
	d.filter()
	v.Frame()
	if d.ai.tool != aiAllTools || d.ai.purpose != aiAllKinds || len(d.visible) != len(d.result.Entries) {
		t.Fatal("refresh left a removed filter selected")
	}
}

func TestAIListMouseAndKeyboardUpdateVisibleDetails(t *testing.T) {
	a, d := aiFixture()
	v := native.NewTester(a.view, 960, 680)
	if err := v.Click("site"); err != nil {
		t.Fatal(err)
	}
	entry, ok := d.focusedAIEntry()
	if !ok || entry.Name != "site" || !v.HasText("node_modules") || !v.HasText("构建产物") || !v.HasText("返回 AI 与开发") {
		t.Fatal("opening a folder did not show its grouped contents")
	}
	if err := v.Click("选择产物 node_modules"); err != nil || d.count != 1 {
		t.Fatal("folder child selection did not update the cleanup count")
	}
	if err := v.Click("返回 AI 与开发"); err != nil {
		t.Fatal(err)
	}
	if err := v.Click("查看 会话记录"); err != nil || !v.HasText("会话保留") {
		t.Fatal("individual session details did not open in the same review flow")
	}
}

func TestAIInventoryRefreshAndFailureStates(t *testing.T) {
	a, d := aiFixture()
	d.selected[1] = true
	d.recount()
	a.recycled(d, scan.RecycleReport{Moved: 1, Removed: []string{d.result.Entries[1].Path}, Bytes: d.result.Entries[1].Size})
	if !d.stale || d.count != 0 {
		t.Fatal("recycling an included child left parent inventory current")
	}
	a.operation.open = false
	v := native.NewTester(a.view, 960, 680)
	if !v.HasText("工作目录容量已过期，请刷新后继续清理") {
		t.Fatal("AI parent total did not request a refresh")
	}
	if state, _ := v.Access("选择可重建产物"); !state.Disabled {
		t.Fatal("stale AI inventory offers another cleanup selection")
	}
	for _, status := range []string{"partial", "canceled", "empty", "unscanned"} {
		a, d = aiFixture()
		switch status {
		case "partial":
			d.result.Skipped = 1
			d.result.Warnings = []string{"fixture permission denied"}
		case "canceled":
			d.result.Canceled = true
		case "empty":
			d.result.Entries, d.selected = nil, nil
		case "unscanned":
			d.scanned = false
		}
		d.filter()
		v = native.NewTester(a.view, 960, 680)
		switch status {
		case "partial":
			if !v.HasText("14.7 GB +") || !v.HasText("1 处未完整读取") {
				t.Fatal("partial inventory is shown as complete")
			}
		case "canceled":
			if state, _ := v.Access("选择可重建产物"); !state.Disabled {
				t.Fatal("canceled inventory can select artifacts")
			}
		case "empty":
			if !v.HasText("暂无已识别的工具数据") {
				t.Fatal("missing empty inventory state")
			}
		case "unscanned":
			if !v.HasText("整理 AI 工具与项目空间") || !v.HasText("开始扫描") {
				t.Fatal("missing first-use AI entry point")
			}
		}
	}
}

func TestAIOptionsPreferAndCopyExplicitToolPaths(t *testing.T) {
	t.Setenv("CODEX_HOME", "/Users/demo/EnvironmentCodex")
	a := newApp("/Users/demo")
	a.config.AIPaths = map[string]string{"codex": "/Users/demo/ConfiguredCodex", "ollama": "/Users/demo/Models"}
	options := a.scanOptions(page(scan.AI), a.pages[page(scan.AI)])
	if options.AIPaths["codex"] != a.config.AIPaths["codex"] || options.AIPaths["ollama"] != a.config.AIPaths["ollama"] {
		t.Fatal("explicit storage choices do not override the environment")
	}
	options.AIPaths["codex"] = "/Users/demo/changed"
	if a.config.AIPaths["codex"] != "/Users/demo/ConfiguredCodex" {
		t.Fatal("scan options share mutable tool paths with settings")
	}
	if paths := a.scanOptions(page(scan.Deep), a.pages[page(scan.Deep)]).AIPaths; paths != nil {
		t.Fatal("ordinary cleanup acquired AI tool roots")
	}
}

func TestAIFolderReviewKeepsDirectoryContextAndSelection(t *testing.T) {
	for _, width := range []int{960, 1120} {
		a, d := aiFixture()
		held := d.result.Entries[0]
		held.Name = "preserved-workspace"
		held.Path = a.home + "/.codex/worktrees/" + strings.Repeat("long-project-path/", 7) + "site"
		held.Note = "工作目录包含源码与未提交内容，保留并通过原工具管理"
		held.AI.Evidence = strings.Repeat("已核对工作目录归属与只读清单。", 16)
		next := d.result.Entries[1]
		next.Name = "next-artifact"
		next.AI.Impact = "再次构建时重新生成依赖"
		d.result.Entries = []scan.Entry{held, next}
		d.selected = make([]bool, 2)
		d.filter()
		v := native.NewTester(a.view, width, 680)
		if err := v.Click("打开 preserved-workspace"); err != nil {
			t.Fatal(err)
		}
		if !v.HasText("保留原因") || !v.HasText(held.Note) || !v.HasText(displayPath(held.Path, a.home)) {
			t.Fatalf("directory review lost its context at %d: %v", width, v.Texts())
		}
		if bounds, ok := v.Find(displayPath(held.Path, a.home)); !ok || bounds.Y < 180 || bounds.Y+bounds.H > 620 {
			t.Fatalf("directory path is outside the first review viewport at %d: %+v", width, bounds)
		}
		if err := v.Click("返回 AI 与开发"); err != nil {
			t.Fatal(err)
		}
		if err := v.Click("打开 next-artifact"); err != nil {
			t.Fatal(err)
		}
		if !v.HasText(next.AI.Impact) {
			t.Fatalf("next item did not replace the prior directory details at %d", width)
		}
	}
}

func TestAIReviewSnapshotsAndVirtualList(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		for _, width := range []int{960, 1120} {
			height := 680
			if width == 1120 {
				height = 760
			}
			a, d := aiFixture()
			a.config.Appearance = appearance
			d.selected[1] = true
			d.recount()
			v := native.NewTester(a.view, width, height)
			for _, label := range []string{"选择可重建产物", "移入废纸篓…", "打开 site", "筛选 AI 工具", "筛选数据用途"} {
				if bounds, ok := v.Find(label); !ok || bounds.X+bounds.W > float32(width) || bounds.Y+bounds.H > float32(height) {
					t.Fatalf("%s outside %dpx AI review", label, width)
				}
			}
			saveAIReviewSnapshot(t, v, fmt.Sprintf("ai-list-%s-%d", appearance, width))
			if err := v.Click("打开 site"); err != nil {
				t.Fatal(err)
			}
			if bounds, ok := v.Find("在 Finder 中显示"); !ok || bounds.X+bounds.W > float32(width) || bounds.Y+bounds.H > float32(height) {
				t.Fatalf("folder action outside %dpx AI review", width)
			}
			saveAIReviewSnapshot(t, v, fmt.Sprintf("ai-folder-%s-%d", appearance, width))
			if err := v.Click("查看 node_modules"); err != nil {
				t.Fatal(err)
			}
			saveAIReviewSnapshot(t, v, fmt.Sprintf("ai-child-info-%s-%d", appearance, width))
			if err := v.Click("查看 node_modules"); err != nil {
				t.Fatal(err)
			}
			if err := v.Click("目录信息"); err != nil {
				t.Fatal(err)
			}
			saveAIReviewSnapshot(t, v, fmt.Sprintf("ai-folder-info-%s-%d", appearance, width))
		}
	}
	a, d := aiFixture()
	d.result.Entries = make([]scan.Entry, 20000)
	for i := range d.result.Entries {
		d.result.Entries[i] = scan.Entry{Name: fmt.Sprintf("artifact-%05d", i), Path: fmt.Sprintf("/Users/demo/work/%05d/node_modules", i), Removable: true, Size: 100, AI: &scan.AIInfo{Tool: "Codex", Kind: scan.AIArtifact, Evidence: "fixture", Impact: "rebuild"}}
	}
	d.selected = make([]bool, len(d.result.Entries))
	d.filter()
	v := native.NewTester(a.view, 960, 680)
	checkboxes := 0
	for _, node := range v.AccessAll() {
		if strings.HasPrefix(node.Name, "选择产物 artifact-") {
			checkboxes++
		}
	}
	if checkboxes == 0 || checkboxes > 30 {
		t.Fatalf("AI result list is not virtual: %d checkboxes", checkboxes)
	}
	tools := &d.ai.tools[0]
	v.Advance(time.Second)
	if v.FramePending() || tools != &d.ai.tools[0] {
		t.Fatal("static AI review redraws or rebuilds its grouped snapshot")
	}
}

func TestAIFolderSelectionActionsStayWithinCurrentList(t *testing.T) {
	a, d := aiManagementFixture()
	other := d.result.Entries[1]
	other.Path = d.result.Entries[6].Path + "/node_modules"
	other.AI = &scan.AIInfo{Tool: "Cursor", Kind: scan.AIArtifact, IncludedIn: d.result.Entries[6].Path, Impact: "重新安装依赖"}
	d.result.Entries = append(d.result.Entries, other)
	d.selected = make([]bool, len(d.result.Entries))
	d.selected[4] = true // An explicitly selected model outside this directory.
	d.filter()
	d.recount()
	v := native.NewTester(a.view, 960, 680)
	if err := v.Click("打开 site"); err != nil {
		t.Fatal(err)
	}
	if err := v.Click("选择可重建产物"); err != nil {
		t.Fatal(err)
	}
	if d.count != 3 || !d.selected[1] || !d.selected[2] || !d.selected[4] || d.selected[8] || d.selected[3] {
		t.Fatalf("directory selection crossed its scope: %v", d.selected)
	}
	if !v.HasText("已选 3 项 · 11.5 GB · 当前列表外 1 项") {
		t.Fatalf("outside selections are hidden: %v", v.Texts())
	}
	if err := v.Click("取消选择"); err != nil {
		t.Fatal(err)
	}
	if d.count != 1 || !d.selected[4] {
		t.Fatal("clearing a directory discarded an outside selection")
	}
	if state, _ := v.Access("取消选择"); !state.Disabled {
		t.Fatal("directory without selection offers clearing outside items")
	}
	if err := v.Click("返回 AI 与开发"); err != nil {
		t.Fatal(err)
	}
	if err := v.Click("打开 editor"); err != nil {
		t.Fatal(err)
	}
	if err := v.Click("选择可重建产物"); err != nil {
		t.Fatal(err)
	}
	if d.count != 2 || !d.selected[8] || !d.selected[4] || d.selected[1] || d.selected[2] {
		t.Fatal("next directory reused the previous selection scope")
	}
}

func TestAIFolderKeyboardReturnAndInlineDetails(t *testing.T) {
	a, d := aiFixture()
	v := native.NewTester(a.view, 960, 680)
	if err := v.Click("打开 site"); err != nil {
		t.Fatal(err)
	}
	scrolls := func() int {
		count := 0
		for _, node := range v.AccessAll() {
			if node.Role == native.RoleScroll || node.Role == native.RoleListBox {
				count++
			}
		}
		return count
	}
	before := scrolls()
	if err := v.Click("查看 node_modules"); err != nil {
		t.Fatal(err)
	}
	if state, ok := v.Access("查看 node_modules"); !ok || !state.Expanded || !v.HasText("package.json 与项目产物规则") {
		t.Fatal("inline details did not open")
	}
	if scrolls() != before {
		t.Fatal("inline details created another scroll area")
	}
	if err := v.Click("选择产物 node_modules"); err != nil {
		t.Fatal(err)
	}
	if d.count != 1 || d.ai.folderPath == "" {
		t.Fatal("selection changed directory navigation")
	}
	if err := v.Click("查看 node_modules"); err != nil {
		t.Fatal(err)
	}
	if d.ai.expandedPath != "" || !d.selected[1] {
		t.Fatal("collapsing details changed selection")
	}
	if err := v.Click("目录信息"); err != nil {
		t.Fatal(err)
	}
	if !v.HasText("Git worktree 注册信息与工具存储位置") || scrolls() != before {
		t.Fatal("directory information is missing or has a separate scrollbar")
	}
	v.Key(native.Cmd, native.KeyLeft)
	if d.ai.folderPath != "" || !d.selected[1] {
		t.Fatal("keyboard return lost directory or selection state")
	}
	v.Key(0, native.KeyDown)
	v.Key(0, native.KeyEnter)
	if d.ai.folderPath != d.result.Entries[3].Path || !v.HasText("会话保留") {
		t.Fatalf("keyboard navigation failed to open the next result: %s", d.ai.folderPath)
	}
	v.Advance(time.Second)
	if v.FramePending() || a.busy {
		t.Fatal("static directory review keeps requesting frames or scanning")
	}
}

func TestAIFolderKeyboardNavigationAfterOpeningAndRowActions(t *testing.T) {
	for _, action := range []string{"open", "details", "checkbox"} {
		t.Run(action, func(t *testing.T) {
			a, d := aiFixture()
			v := native.NewTester(a.view, 960, 680)
			if err := v.Click("打开 site"); err != nil {
				t.Fatal(err)
			}
			want := 1
			switch action {
			case "details":
				if err := v.Click("查看 node_modules"); err != nil {
					t.Fatal(err)
				}
				want = 2
			case "checkbox":
				if err := v.Click("选择产物 node_modules"); err != nil {
					t.Fatal(err)
				}
				want = 2
			}
			v.Key(0, native.KeyDown)
			v.Key(0, native.KeyEnter)
			if d.ai.expandedPath != d.result.Entries[want].Path {
				t.Fatalf("keyboard did not open the expected child: row=%d expanded=%q", d.ai.folderRow, d.ai.expandedPath)
			}
			if action == "checkbox" && (!d.selected[1] || d.count != 1) {
				t.Fatal("keyboard navigation changed the cleanup selection")
			}
			v.Key(native.Cmd, native.KeyLeft)
			if d.ai.folderPath != "" || d.ai.row != 0 {
				t.Fatal("return did not restore the original root row")
			}
			v.Key(0, native.KeyEnter)
			v.Key(0, native.KeyDown)
			v.Key(0, native.KeyEnter)
			if d.ai.expandedPath != d.result.Entries[1].Path {
				t.Fatal("reentering a directory did not transfer keyboard focus")
			}
			v.Advance(time.Second)
			if v.FramePending() {
				t.Fatal("directory focus keeps requesting frames")
			}
		})
	}
}

func TestAISharedStorageKeepsToolAndSelectionScope(t *testing.T) {
	a, d := aiFixture()
	parent := d.result.Entries[0]
	parent.Name = "shared-site"
	parent.AI = &scan.AIInfo{Tool: "Cursor", Kind: scan.AIWorkspace}
	child := d.result.Entries[1]
	child.Name = "shared-artifact"
	child.AI = &scan.AIInfo{Tool: "Cursor", Kind: scan.AIArtifact, IncludedIn: parent.Path}
	parentIndex, childIndex := len(d.result.Entries), len(d.result.Entries)+1
	d.result.Entries = append(d.result.Entries, parent, child)
	d.selected = make([]bool, len(d.result.Entries))
	d.selected[1] = true
	d.filter()
	d.recount()
	d.prepareAI()
	row := slices.Index(d.ai.listEntries, parentIndex)
	d.openAIFolder(row)
	opened, ok := a.aiFolderParent(d)
	if !ok || opened.AI.Tool != "Cursor" {
		t.Fatalf("opening Cursor resolved to another tool: %+v", opened)
	}
	v := native.NewTester(a.view, 960, 680)
	if !v.HasText("shared-artifact") || v.HasText(".next") || !slices.Equal(d.aiScope(), []int{childIndex}) {
		t.Fatal("shared path mixed the tools' child lists")
	}
	if err := v.Click("选择可重建产物"); err != nil {
		t.Fatal(err)
	}
	if d.count != 2 || !d.selected[1] || !d.selected[childIndex] || d.selected[2] {
		t.Fatalf("selection crossed tool scope: %v", d.selected)
	}
	if err := v.Click("取消选择"); err != nil {
		t.Fatal(err)
	}
	if d.count != 1 || !d.selected[1] || d.selected[childIndex] {
		t.Fatal("clearing Cursor changed another tool's selection")
	}
	d.filter()
	v.Frame()
	opened, ok = a.aiFolderParent(d)
	if !ok || opened.AI.Tool != "Cursor" {
		t.Fatal("refreshing derived lists lost the open tool")
	}
	if err := v.Click("返回 AI 与开发"); err != nil {
		t.Fatal(err)
	}
	if d.ai.row != row {
		t.Fatal("return focused a different tool with the same path")
	}
	if d.list.Key(row) == d.list.Key(slices.Index(d.ai.listEntries, 0)) {
		t.Fatal("tools sharing a path have colliding list keys")
	}
	v.Key(0, native.KeyEnter)
	opened, ok = a.aiFolderParent(d)
	if !ok || opened.AI.Tool != "Cursor" {
		t.Fatal("keyboard return reopened the wrong tool")
	}
	d.ai.tool = "Codex"
	d.filter()
	v.Frame()
	if d.ai.folderPath != "" {
		t.Fatal("filtering out the open tool retained another tool's directory")
	}
	if err := v.Click("打开 site"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(d.aiScope(), []int{1, 2}) || !d.selected[1] || d.count != 1 {
		t.Fatal("switching tools changed the directory scope or existing selection")
	}
}

func saveAIReviewSnapshot(t *testing.T, v *native.Tester, name string) {
	t.Helper()
	dir := os.Getenv("SWEEP_SNAPSHOT_DIR")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	err = png.Encode(file, v.Image())
	closeErr := file.Close()
	if err != nil {
		t.Fatal(err)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
}

func TestAIFolderReturnPreservesListPosition(t *testing.T) {
	a, d := aiFixture()
	d.result.Entries = make([]scan.Entry, 100)
	for i := range d.result.Entries {
		d.result.Entries[i] = scan.Entry{
			Name: fmt.Sprintf("workspace-%03d", i), Path: fmt.Sprintf("/Users/demo/work/%03d", i), Directory: true,
			AI: &scan.AIInfo{Tool: "Codex", Kind: scan.AIWorkspace, Impact: "项目工作目录"},
		}
	}
	d.selected = make([]bool, len(d.result.Entries))
	d.filter()
	v := native.NewTester(a.view, 960, 680)
	d.list.ScrollTo(50, native.Start)
	v.Frame()
	before, ok := v.Find("打开 workspace-050")
	if !ok {
		t.Fatal("could not reach the middle of the directory list")
	}
	if err := v.Click("打开 workspace-050"); err != nil {
		t.Fatal(err)
	}
	if err := v.Click("返回 AI 与开发"); err != nil {
		t.Fatal(err)
	}
	after, ok := v.Find("打开 workspace-050")
	if !ok || after.Y != before.Y {
		t.Fatalf("return changed the list position: before=%+v after=%+v", before, after)
	}
	if d.ai.focusedPath != d.result.Entries[50].Path || a.busy {
		t.Fatal("return lost the directory focus or started work")
	}
}

func TestAIStandaloneSnapshotSelection(t *testing.T) {
	a, d := aiFixture()
	d.result.Entries = []scan.Entry{
		{Path: a.home + "/.codex/shell_snapshots/old.sh", Name: "old.sh", Size: 42, Removable: true, AI: &scan.AIInfo{Tool: "Codex", Kind: scan.AIArtifact}},
		{Path: a.home + "/.codex/shell_snapshots/recent.sh", Name: "recent.sh", Size: 15, Note: "仍在保留期限内", AI: &scan.AIInfo{Tool: "Codex", Kind: scan.AIArtifact}},
	}
	d.selected = make([]bool, 2)
	d.filter()
	v := native.NewTester(a.view, 960, 680)
	if d.count != 0 || !v.HasText("recent.sh") || !v.HasText("old.sh") {
		t.Fatalf("standalone rows missing or preselected: %v", v.Texts())
	}
	if _, ok := v.Access("选择产物 recent.sh"); ok {
		t.Fatal("read-only snapshot has a checkbox")
	}
	for _, action := range []string{"选择产物 old.sh", "选择可重建产物"} {
		if err := v.Click(action); err != nil {
			t.Fatal(err)
		}
		if d.count != 1 || !d.selected[0] || d.bytes != 42 {
			t.Fatalf("unexpected snapshot selection: %v", d.selected)
		}
		if err := v.Click("取消选择"); err != nil {
			t.Fatal(err)
		}
	}
}
