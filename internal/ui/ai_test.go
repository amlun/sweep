package ui

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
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
	v := native.NewTester(a.view, 960, 680)
	for _, text := range []string{"AI 与开发", "已识别占用", "14.7 GB", "可清理候选", "2.5 GB", "5 个", "扫描于 11-26 15:04 · 逻辑大小", "用途说明", "所属项目", "来源", "Git worktree 注册信息与工具存储位置"} {
		if !v.HasText(text) {
			t.Fatalf("missing AI review information %q in %v", text, v.Texts())
		}
	}
	for _, name := range []string{"site", "会话记录", "example/model", "Chromium"} {
		if _, exists := v.Access("选择产物 " + name); exists {
			t.Fatalf("inventory item %s offered a cleanup checkbox", name)
		}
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
	if err := v.Click("选择产物 node_modules"); err != nil {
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
	if err := v.Click("node_modules"); err != nil {
		t.Fatal(err)
	}
	entry, ok := d.focusedAIEntry()
	if !ok || entry.Name != "node_modules" || !v.HasText("下次运行需要重新安装依赖") {
		t.Fatal("list selection did not update the visible consequence")
	}
	v.Key(0, native.KeyDown)
	entry, ok = d.focusedAIEntry()
	if !ok || entry.Name != ".next" || !v.HasText("下次构建将重新生成缓存") || d.count != 0 {
		t.Fatal("keyboard focus changed cleanup selection or lost detail linkage")
	}
	v.Scroll(820, 430, 0, -400)
	if !v.HasText("容量口径") || !v.HasText("逻辑大小 500 MB\n已计入上级盘点，汇总时不重复计算") {
		t.Fatal("capacity and parent accounting cannot be read in details")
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

func TestAIInspectorPrioritizesPreservationReasonAndResetsScrollForNextItem(t *testing.T) {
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
		if bounds, ok := v.Find(held.Note); !ok || bounds.H <= 0 || bounds.Y < 0 || bounds.Y+bounds.H > 606 {
			t.Fatalf("preservation reason is absent from first inspector viewport at %d: %+v", width, bounds)
		}
		pathVisible := false
		for range 16 {
			if bounds, ok := v.Find(displayPath(held.Path, a.home)); ok && bounds.H > 0 && bounds.Y >= 230 && bounds.Y+bounds.H <= 606 {
				pathVisible = true
				break
			}
			v.Scroll(float32(width-80), 430, 0, -80)
		}
		if !pathVisible {
			t.Fatalf("long path cannot be scrolled into inspector viewport at %d", width)
		}
		v.Scroll(float32(width-80), 430, 0, -2000)
		if err := v.Click(next.Name); err != nil {
			t.Fatal(err)
		}
		if bounds, ok := v.Find(next.AI.Impact); !ok || bounds.H <= 0 || bounds.Y < 230 || bounds.Y+bounds.H > 606 {
			t.Fatalf("new item inherited the previous inspector scroll at %d: %+v", width, bounds)
		}
	}
}

func TestAIReviewSnapshotsAndVirtualList(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		for _, width := range []int{960, 1120} {
			a, d := aiFixture()
			a.config.Appearance = appearance
			d.selected[1] = true
			d.recount()
			v := native.NewTester(a.view, width, 680)
			for _, label := range []string{"选择可重建产物", "移入废纸篓…", "在 Finder 中显示", "筛选 AI 工具", "筛选数据用途"} {
				if bounds, ok := v.Find(label); !ok || bounds.X+bounds.W > float32(width) || bounds.Y+bounds.H > 680 {
					t.Fatalf("%s outside %dpx AI review", label, width)
				}
			}
			if dir := os.Getenv("SWEEP_SNAPSHOT_DIR"); dir != "" {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				file, err := os.Create(filepath.Join(dir, fmt.Sprintf("ai-%s-%d.png", appearance, width)))
				if err != nil {
					t.Fatal(err)
				}
				err = png.Encode(file, v.Image())
				file.Close()
				if err != nil {
					t.Fatal(err)
				}
			}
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
