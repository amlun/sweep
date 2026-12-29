package ui

import (
	"context"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amlun/sweep/internal/apps"
	"github.com/amlun/sweep/internal/scan"
	native "github.com/egoist/mygo/ui"
)

func saveReviewSnapshot(t *testing.T, v *native.Tester, name string) {
	t.Helper()
	dir := os.Getenv("SWEEP_SNAPSHOT_DIR")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, v.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestConfirmationPreviewKeepsEveryItemReachable(t *testing.T) {
	a, _ := cleanupFixture()
	entries := manyConfirmationEntries()
	a.openConfirmation(recycleConfirmation(entries[:3]), "等待清理确认", func(context.Context) {})
	v := native.NewTester(a.view, 1120, 760)
	if v.HasText("Cache-00") || v.HasText("Cache-02") || v.HasText("展开完整清单") {
		t.Fatalf("short confirmation still lists items: %v", v.Texts())
	}
	if !v.HasText("移入废纸篓 3 项（90.0 MB）？") || !v.HasText("等待清理确认 · 3 项 · 90.0 MB") {
		t.Fatalf("waiting header lost confirmation counts: %v", v.Texts())
	}
	saveReviewSnapshot(t, v, "dialog-recycle-few-light-1120.png")
	a.cancel()

	a.openConfirmation(recycleConfirmation(entries), "等待清理确认", func(context.Context) {})
	v = native.NewTester(a.view, 1120, 760)
	if v.HasText("Cache-00") || v.HasText("Cache-39") || v.HasText("展开完整清单") {
		t.Fatalf("many-item confirmation still lists items: %v", v.Texts())
	}
	if !v.HasText("移入废纸篓 40 项") {
		t.Fatalf("many-item confirmation lost the selected count: %v", v.Texts())
	}
	if !v.Focused("取消") {
		t.Fatal("cancel must keep initial focus")
	}
	saveReviewSnapshot(t, v, "dialog-recycle-many-light-1120.png")
}

func TestUninstallConfirmationGroupsRelatedFiles(t *testing.T) {
	a, _ := cleanupFixture()
	a.page = page(scan.Applications)
	targets := []apps.Target{{Entry: scan.Entry{Name: "编辑器", Path: "/Applications/Editor.app", Size: 80_000_000}, Selected: true}}
	for i := 0; i < 8; i++ {
		targets = append(targets, apps.Target{Entry: scan.Entry{Name: fmt.Sprintf("part-%02d", i), Path: fmt.Sprintf("/Users/demo/Library/Caches/com.example.editor/part-%02d", i), Size: 1_000_000}, Selected: true})
	}
	a.uninstall = &uninstallState{plan: apps.Plan{Groups: []apps.Group{{Application: scan.Entry{Name: "编辑器", Path: "/Applications/Editor.app"}, Targets: targets}}}}
	a.confirmUninstall()
	v := native.NewTester(a.view, 1120, 760)
	if !v.HasText("编辑器") || v.HasText("part-07") || !v.HasText("展开 8 个关联文件") {
		t.Fatalf("uninstall confirmation should nest related files: %v", v.Texts())
	}
	saveReviewSnapshot(t, v, "dialog-uninstall-many-light-1120.png")
	if err := v.Click("展开 8 个关联文件"); err != nil {
		t.Fatal(err)
	}
	if !v.HasText("part-00") {
		t.Fatal("expanded uninstall list hid related files")
	}
}

func TestRetentionPromptOmitsItemDetails(t *testing.T) {
	a, d := cleanupFixture()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	reasons := []string{
		"仍在保留期限内，已保留",
		"Google Chrome 运行中，已保留",
		"无法确认 Google Chrome Helper 是否在运行",
		"WeChat 运行中，已保留",
	}
	const count = 40
	entries := make([]scan.Entry, 0, count)
	indexes := make([]int, 0, count)
	for i := 0; i < count; i++ {
		name := fmt.Sprintf("01150a40-ef7b-4bd1-95c8-%012d", i)
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
		captured, err := scan.Capture(context.Background(), dir, path, "应用缓存")
		if err != nil {
			t.Fatal(err)
		}
		captured.Name = name
		entries = append(entries, scan.HoldForPolicy(captured, reasons[i%len(reasons)]))
		indexes = append(indexes, i)
	}
	a.page = page(scan.Smart)
	d = a.pages[a.page]
	d.scanned = true
	d.result.Entries = entries
	d.selected = make([]bool, len(entries))
	d.filter()
	d.cleanup.dirty = true
	a.askRetention(d, indexes)
	for _, size := range [][2]int{{1120, 760}, {960, 680}} {
		v := native.NewTester(a.view, size[0], size[1])
		if !v.HasText("仍要选择这些项？") || !v.HasText("未到清理时间") || !v.HasText("仍要选择") || !v.HasText("取消") {
			t.Fatalf("retention prompt lost confirmation: %dx%d %v", size[0], size[1], v.Texts())
		}
		if v.HasText("展开完整清单") || v.HasText("收起清单") {
			t.Fatalf("retention prompt still offers an item list: %v", v.Texts())
		}
		for _, label := range []string{"取消", "仍要选择"} {
			r, ok := v.Find(label)
			if !ok || r.Y+r.H > float32(size[1]) || r.X+r.W > float32(size[0]) || r.Y < 0 {
				t.Fatalf("retention prompt overflowed %s at %dx%d: %+v", label, size[0], size[1], r)
			}
		}
		if size[0] == 1120 {
			saveReviewSnapshot(t, v, "dialog-retention-many-light-1120.png")
		} else {
			saveReviewSnapshot(t, v, "dialog-retention-many-light-960.png")
		}
	}
	d.query = "no-matching-cleanup-item"
	d.filter()
	d.cleanup.dirty = true
	hidden := native.NewTester(a.view, 1120, 760)
	for i := 0; i < count; i++ {
		if hidden.HasText(entries[i].Name) || hidden.HasText(entries[i].Path) {
			t.Fatalf("retention prompt still shows item details: %v", hidden.Texts())
		}
	}
	v := native.NewTester(a.view, 1120, 760)
	if err := v.Click("仍要选择"); err != nil {
		t.Fatal(err)
	}
	if a.retention != nil {
		t.Fatal("confirmation left the prompt open")
	}
	for i := range d.selected {
		if !d.selected[i] || !d.result.Entries[i].ConfirmedHold() {
			t.Fatalf("confirmation did not select held items: selected=%v", d.selected)
		}
	}
}

func TestRetentionPromptKeepsReasonsAboveButtons(t *testing.T) {
	a, d := cleanupFixture()
	entry := policyHoldFixture(t)
	entry.PolicyHold = "会话仍在保留期限内\n可能被索引用\ncodex、Codex、ChatGPT 运行中\ncom.openai.codex 运行中"
	d.result.Entries = []scan.Entry{entry}
	d.selected = make([]bool, 1)
	d.filter()
	d.cleanup.dirty = true
	a.askRetention(d, []int{0})
	d.query = "no-matching-cleanup-item"
	d.filter()
	d.cleanup.dirty = true

	v := native.NewTester(a.view, 1120, 760)
	v.SetVibrancy(true)
	v.Frame()
	title, ok := v.Find("仍要选择这些项？")
	if !ok || title.X < 340 {
		t.Fatalf("retention prompt is still wide: %+v", title)
	}
	reason, ok := v.Find("com.openai.codex 运行中")
	if !ok {
		t.Fatalf("retention prompt lost the last reason: %v", v.Texts())
	}
	for _, label := range []string{"取消", "仍要选择"} {
		r, found := v.Find(label)
		if !found || r.Y < reason.Y+reason.H {
			t.Fatalf("retention button %s overlaps reasons: button=%+v reason=%+v", label, r, reason)
		}
	}
	img := v.Image()
	x, y := int(title.X-8), int(title.Y+4)
	r, g, b, _ := img.At(x, y).RGBA()
	if r < 0xf000 || g < 0xf000 || b < 0xf000 {
		t.Fatalf("retention prompt is still translucent at %d,%d: %04x %04x %04x", x, y, r, g, b)
	}
	saveReviewSnapshot(t, v, "dialog-retention-glass-1120.png")
}

func TestDuplicateResultsStayGroupedWithoutChangingSelection(t *testing.T) {
	a := newApp("/Users/demo")
	a.page = page(scan.Duplicates)
	d := a.pages[a.page]
	d.scanned = true
	keepA := &scan.Entry{Path: "/Users/demo/Downloads/keep-a.jpg", Name: "keep-a.jpg"}
	keepB := &scan.Entry{Path: "/Users/demo/Downloads/keep-b.jpg", Name: "keep-b.jpg"}
	d.result.Entries = []scan.Entry{
		{Name: "copy-a.jpg", Path: "/Users/demo/Pictures/copy-a.jpg", Size: 4_200_000, Removable: true, Keep: keepA, Note: "保留：" + keepA.Path},
		{Name: "copy-b.jpg", Path: "/Users/demo/Pictures/copy-b.jpg", Size: 4_200_000, Removable: true, Keep: keepB, Note: "保留：" + keepB.Path},
		{Name: "copy-a-2.jpg", Path: "/Users/demo/Desktop/copy-a-2.jpg", Size: 4_200_000, Removable: true, Keep: keepA, Note: "保留：" + keepA.Path},
	}
	d.selected = make([]bool, len(d.result.Entries))
	d.filter()
	v := native.NewTester(a.view, 1120, 760)
	if !v.HasText("保留 keep-a.jpg · 2 个副本") || !v.HasText("保留 keep-b.jpg · 1 个副本") {
		t.Fatalf("duplicate copies were not grouped: %v", v.Texts())
	}
	saveReviewSnapshot(t, v, "list-duplicates-grouped-light-1120.png")
	if err := v.Click("选择 copy-a.jpg"); err != nil || !d.selected[0] || d.selected[1] || d.selected[2] {
		t.Fatalf("grouping changed duplicate selection: %v", d.selected)
	}
}

func TestCleanupKeptRowsKeepPathAndReason(t *testing.T) {
	a, d := cleanupFixture()
	d.result.Entries = append(d.result.Entries, scan.Entry{
		Path: a.home + "/Library/Caches/com.example.browser-held", Name: "BrowserHeld", Category: "应用缓存",
		Size: 615_000_000, Directory: true, Note: "浏览器运行中，已保留",
	})
	d.selected = make([]bool, len(d.result.Entries))
	d.filter()
	d.cleanup.dirty = true
	v := native.NewTester(a.view, 1120, 760)
	for _, text := range v.Texts() {
		if text == "收起" || text == "展开" {
			t.Fatalf("group header still repeats expand text: %v", v.Texts())
		}
	}
	if !v.HasText("~/Library/Caches/com.example.browser-held") || !v.HasText("浏览器运行中") {
		t.Fatalf("kept row lost path or reason: %v", v.Texts())
	}
	info, ok := v.Access("BrowserHeld")
	if !ok || !strings.Contains(info.Description, "浏览器运行中，已保留") {
		t.Fatalf("full kept reason missing from the tooltip: %+v", info)
	}
	saveReviewSnapshot(t, v, "list-cleanup-kept-light-1120.png")
}

func TestReviewDialogSnapshots(t *testing.T) {
	if os.Getenv("SWEEP_SNAPSHOT_DIR") == "" {
		t.Skip("snapshot dir not set")
	}
	a, d := cleanupFixture()
	d.selected[0] = true
	d.recount()
	a.recycle()
	v := native.NewTester(a.view, 1120, 760)
	saveReviewSnapshot(t, v, "dialog-recycle-one-light-1120.png")
	a.cancel()

	a.page = page(scan.Trash)
	td := a.pages[a.page]
	td.scanned = true
	td.result.Entries = manyConfirmationEntries()
	td.selected = make([]bool, 40)
	for i := range td.selected {
		td.selected[i] = true
	}
	td.recount()
	a.emptyTrash(false)
	v = native.NewTester(a.view, 1120, 760)
	saveReviewSnapshot(t, v, "dialog-trash-delete-many-light-1120.png")
	a.cancel()

	ai, ad := aiFixture()
	ad.selected[1], ad.selected[3], ad.selected[4] = true, true, true
	ad.result.Entries[3].Removable = true
	ad.result.Entries[3].AI.Action = scan.AIActionSession
	ad.result.Entries[4].Removable = true
	ad.result.Entries[4].AI.Action = scan.AIActionModel
	ad.recount()
	ai.recycle()
	v = native.NewTester(ai.view, 1120, 760)
	saveReviewSnapshot(t, v, "dialog-ai-recycle-light-1120.png")
	ai.cancel()

	large := newApp("/Users/demo")
	large.page = page(scan.Large)
	ld := large.pages[large.page]
	ld.scanned, ld.scope, ld.scopeRoot = true, large.home+"/Downloads", large.home+"/Downloads"
	ld.result.Entries = []scan.Entry{
		{Name: "export.mov", Path: large.home + "/Downloads/export.mov", Category: "大型文件", Size: 2_400_000_000, Removable: true, Note: "视频"},
		{Name: "archive.zip", Path: large.home + "/Downloads/archive.zip", Category: "大型文件", Size: 860_000_000, Removable: true, Note: "安装包"},
	}
	ld.selected = make([]bool, 2)
	ld.filter()
	v = native.NewTester(large.view, 1120, 760)
	saveReviewSnapshot(t, v, "list-large-files-light-1120.png")

	old := newApp("/Users/demo")
	old.page = page(scan.Old)
	od := old.pages[old.page]
	od.scanned, od.scope, od.scopeRoot = true, old.home+"/Downloads", old.home+"/Downloads"
	od.result.Entries = []scan.Entry{
		{Name: "old-report.pdf", Path: old.home + "/Documents/old-report.pdf", Category: "陈旧文件", Size: 12_000_000, Removable: true, Modified: time.Date(2025, 3, 2, 9, 15, 0, 0, time.Local)},
		{Name: "notes.txt", Path: old.home + "/Downloads/notes.txt", Category: "陈旧文件", Size: 240_000, Removable: true, Modified: time.Date(2024, 12, 18, 18, 4, 0, 0, time.Local)},
	}
	od.selected = make([]bool, 2)
	od.filter()
	v = native.NewTester(old.view, 1120, 760)
	saveReviewSnapshot(t, v, "list-old-files-light-1120.png")

	space, _ := spaceFixture()
	v = native.NewTester(space.view, 1120, 760)
	saveReviewSnapshot(t, v, "list-space-analysis-light-1120.png")
	v = native.NewTester(space.view, 960, 680)
	saveReviewSnapshot(t, v, "list-space-analysis-light-960.png")

	aiList, _ := aiFixture()
	v = native.NewTester(aiList.view, 960, 680)
	saveReviewSnapshot(t, v, "list-ai-root-light-960.png")
	if err := v.Click("打开 site"); err != nil {
		t.Fatal(err)
	}
	if err := v.Click("查看 node_modules"); err != nil {
		t.Fatal(err)
	}
	saveReviewSnapshot(t, v, "list-ai-child-expanded-light-960.png")
}
