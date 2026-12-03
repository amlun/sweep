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
	"github.com/amlun/sweep/internal/system"
	native "github.com/egoist/mygo/ui"
)

func aiManagementFixture() (*app, *pageData) {
	a, d := aiFixture()
	d.result.Entries[3].Removable = true
	d.result.Entries[3].AI.Action = scan.AIActionSession
	d.result.Entries[3].AI.SessionID = "session-fixture"
	d.result.Entries[3].AI.Impact = "移出后将无法继续此本地会话，可在 Finder 恢复文件"
	d.result.Entries[3].Note = "已超过会话保留期限，语义与文件状态均已确认"
	d.result.Entries[4].Path = a.home + "/.lmstudio/models/example/model/model.gguf"
	d.result.Entries[4].Name = "model.gguf"
	d.result.Entries[4].Directory = false
	d.result.Entries[4].AI.Tool = "LM Studio"
	d.result.Entries[4].AI.Evidence = "GGUF 格式、独立模型文件与完整存储目录"
	d.result.Entries[4].Removable = true
	d.result.Entries[4].AI.Action = scan.AIActionModel
	d.result.Entries[4].AI.ModelID = "model-fixture"
	d.result.Entries[4].AI.Impact = "回收此独立模型文件后，使用时需要重新下载"
	d.result.Entries[4].Note = "独立模型文件，无共享 blob 引用"
	d.filter()
	return a, d
}

func TestAIManagementRequiresExplicitSessionAndModelSelection(t *testing.T) {
	a, d := aiManagementFixture()
	v := native.NewTester(a.view, 960, 680)
	if err := v.Click("选择可重建产物"); err != nil {
		t.Fatal(err)
	}
	if d.count != 2 || d.selected[3] || d.selected[4] || d.ai.candidateBytes != 2_500_000_000 {
		t.Fatal("bulk rebuildable selection included a history or model")
	}
	d.ai.purpose = "会话历史"
	d.filter()
	v.Frame()
	if err := v.Click("查看 会话记录"); err != nil {
		t.Fatal(err)
	}
	if !v.HasText("至少保留 90 天，按会话与文件更新时间复核") || !v.HasText(d.result.Entries[3].AI.Impact) {
		t.Fatal("session management hides retention or its consequence")
	}
	if err := v.Click("选择会话 会话记录"); err != nil {
		t.Fatal(err)
	}
	if !d.selected[3] || d.selected[4] || d.count != 3 {
		t.Fatal("explicit session selection crossed its target")
	}
	d.ai.purpose = "本地模型"
	d.filter()
	v.Frame()
	if err := v.Click("查看 model.gguf"); err != nil {
		t.Fatal(err)
	}
	if !v.HasText(d.result.Entries[4].AI.Impact) {
		t.Fatal("model management hides its download consequence")
	}
	if err := v.Click("选择模型 model.gguf"); err != nil {
		t.Fatal(err)
	}
	if !d.selected[4] || d.count != 4 {
		t.Fatal("explicit model selection was not retained with artifacts")
	}
	d.query, d.ai.purpose = "session-fixture", aiAllKinds
	d.filter()
	v.Frame()
	if len(d.visible) != 1 || d.result.Entries[d.visible[0]].AI.SessionID != "session-fixture" {
		t.Fatal("session identifiers cannot be searched")
	}
	d.query = "model-fixture"
	d.filter()
	v.Frame()
	if len(d.visible) != 1 || d.result.Entries[d.visible[0]].AI.ModelID != "model-fixture" {
		t.Fatal("model identifiers cannot be searched")
	}
}

func TestAIManagementActionMustMatchItsDataKind(t *testing.T) {
	for _, entry := range []scan.Entry{
		{Removable: true, AI: &scan.AIInfo{Kind: scan.AISession}},
		{Removable: true, AI: &scan.AIInfo{Kind: scan.AIModel, Action: scan.AIActionSession}},
		{Removable: true, AI: &scan.AIInfo{Kind: scan.AIWorkspace, Action: scan.AIActionSession}},
		{Removable: true, AI: &scan.AIInfo{Kind: scan.AIRuntime, Action: scan.AIActionModel}},
		{Removable: false, AI: &scan.AIInfo{Kind: scan.AISession, Action: scan.AIActionSession}},
	} {
		if aiCanRecycle(entry) {
			t.Fatalf("ambiguous AI management action is selectable: %+v", entry)
		}
	}
}

func TestRecycleConfirmationExplainsOnlySelectedManagementConsequences(t *testing.T) {
	_, d := aiManagementFixture()
	for _, test := range []struct {
		name           string
		indices        []int
		session, model bool
	}{{"artifacts", []int{1, 2}, false, false}, {"session", []int{3}, true, false}, {"model", []int{4}, false, true}, {"mixed", []int{1, 3, 4}, true, true}} {
		t.Run(test.name, func(t *testing.T) {
			var entries []scan.Entry
			for _, i := range test.indices {
				entries = append(entries, d.result.Entries[i])
			}
			options := recycleConfirmation(entries)
			if options.DefaultButton != 0 || options.CancelButton != 0 || options.Buttons[0] != "取消" || len(options.DestructiveButtons) != 1 || options.DestructiveButtons[0] != 1 {
				t.Fatal("management confirmation changed safe defaults")
			}
			if strings.Contains(options.Detail, "本地历史将无法继续使用") != test.session || strings.Contains(options.Detail, "重新下载或重建工具索引") != test.model {
				t.Fatalf("consequences do not match selected data: %s", options.Detail)
			}
			for _, entry := range entries {
				if !strings.Contains(options.Detail, entry.Path) {
					t.Fatal("confirmed target is absent from path review")
				}
				if entry.AI.Action != "" && !strings.Contains(options.Detail, entry.AI.Impact) {
					t.Fatal("confirmed target lost its specific tool impact")
				}
			}
		})
	}
}

func TestOverviewUsesCurrentInventoryAndRecentResultWithoutScanning(t *testing.T) {
	a, d := aiFixture()
	a.page = homePage
	a.disk = system.Disk{Total: 500_000_000_000, Available: 125_000_000_000}
	a.operation = newOperationReview(page(scan.Deep), "清理结果", "已回收", []operationTarget{{path: "/cache/a", name: "a"}, {path: "/cache/b", name: "b"}}, []string{"/cache/a"}, []string{"/cache/b：permission denied"}, false)
	a.operation.open = false
	v := native.NewTester(a.view, 960, 680)
	for _, label := range []string{"AI 与开发快捷入口", "已识别 14.7 GB", "可重建 2.5 GB", "最近执行", "已回收 1 项 · 失败 1 项", "查看执行结果"} {
		if !v.HasText(label) {
			t.Fatalf("overview omits real session data %q in %v", label, v.Texts())
		}
	}
	if a.busy || a.cancel != nil {
		t.Fatal("overview initiated background work")
	}
	if err := v.Click("AI 与开发快捷入口"); err != nil {
		t.Fatal(err)
	}
	if a.page != page(scan.AI) || a.busy || !d.scanned {
		t.Fatal("AI entry did not open the existing inventory")
	}
	a.navigate(homePage)
	v.Frame()
	if err := v.Click("查看执行结果"); err != nil {
		t.Fatal(err)
	}
	if a.page != page(scan.Deep) || !a.operation.open || !v.HasText("清理结果") {
		t.Fatal("recent execution cannot reopen its complete report")
	}
	a = newApp("/Users/demo")
	v = native.NewTester(a.view, 960, 680)
	if !v.HasText("进入后盘点工具空间，逐项审阅清理影响") || v.HasText("已识别 0 B") || v.HasText("已回收 0 项") || a.busy {
		t.Fatal("first-use overview invents a completed scan or execution")
	}
}

func TestGroupedNavigationRemainsReachableAtMinimumSize(t *testing.T) {
	a := newApp("/Users/demo")
	v := native.NewTester(a.view, 960, 680)
	for _, group := range []string{"清理与开发", "文件与应用", "系统"} {
		if !v.HasText(group) {
			t.Fatalf("navigation group %q missing", group)
		}
	}
	for _, destination := range destinations {
		if bounds, exists := v.Find(destination.title); !exists || bounds.Y+bounds.H > 680 {
			t.Fatalf("%s outside minimum-size navigation", destination.title)
		}
		if err := v.Click(destination.title); err != nil {
			t.Fatalf("navigate to %s: %v", destination.title, err)
		}
		if a.page != destination.id {
			t.Fatalf("navigation selected %s instead of %s", a.page, destination.id)
		}
	}
}

func TestOverviewAndManagementSnapshots(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		for _, width := range []int{960, 1120} {
			a, d := aiManagementFixture()
			a.config.Appearance = appearance
			a.disk = system.Disk{Total: 500_000_000_000, Available: 125_000_000_000}
			a.operation = newOperationReview(page(scan.Deep), "清理结果", "已回收", []operationTarget{{path: "/cache/a", name: "a"}}, []string{"/cache/a"}, nil, false)
			a.operation.at = time.Date(2026, 11, 26, 14, 32, 0, 0, time.Local)
			a.operation.open = false
			for _, state := range []string{"overview-current", "ai-sessions", "ai-models"} {
				a.page = homePage
				if state != "overview-current" {
					a.page = page(scan.AI)
					d.ai.purpose = "会话历史"
					if state == "ai-models" {
						d.ai.purpose = "本地模型"
					}
					d.filter()
				}
				v := native.NewTester(a.view, width, 680)
				if state != "overview-current" {
					e := d.result.Entries[d.ai.listEntries[0]]
					if err := v.Click("查看 " + e.Name); err != nil {
						t.Fatal(err)
					}
				}
				controls := []string{"开始扫描", "AI 与开发快捷入口", "查看执行结果", "应用管理快捷入口", "空间分析快捷入口"}
				if state != "overview-current" {
					controls = []string{"选择可重建产物", "移入废纸篓…", "在 Finder 中显示"}
				}
				for _, label := range controls {
					if bounds, ok := v.Find(label); !ok || bounds.X+bounds.W > float32(width) || bounds.Y+bounds.H > 680 {
						t.Fatalf("%s outside %dpx %s", label, width, state)
					}
				}
				v.Advance(time.Second)
				if v.FramePending() || a.busy {
					t.Fatalf("static %s starts background activity", state)
				}
				if dir := os.Getenv("SWEEP_SNAPSHOT_DIR"); dir != "" {
					if err := os.MkdirAll(dir, 0700); err != nil {
						t.Fatal(err)
					}
					file, err := os.Create(filepath.Join(dir, fmt.Sprintf("%s-%s-%d.png", state, appearance, width)))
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
	}
}
