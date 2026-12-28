package ui

import (
	"testing"
	"time"

	"github.com/amlun/sweep/internal/apps"
	"github.com/amlun/sweep/internal/scan"
	"github.com/amlun/sweep/internal/system"
	native "github.com/egoist/mygo/ui"
)

func TestResultNoteUsesModificationTimeForOldFiles(t *testing.T) {
	modified := time.Date(2026, 11, 27, 13, 45, 0, 0, time.Local)
	entry := scan.Entry{Note: "陈旧文件", Modified: modified}
	if got, want := resultNote(page(scan.Old), entry), "最后修改：2026-11-27 13:45"; got != want {
		t.Fatalf("old-file note = %q, want %q", got, want)
	}
	if got := resultNote(page(scan.Large), entry); got != entry.Note {
		t.Fatalf("other pages should keep their note: %q", got)
	}
	video := scan.Entry{Name: "export.mov", Category: "大型文件", Note: "视频"}
	if got := resultNote(page(scan.Large), video); got != "" {
		t.Fatalf("large-file type note should stay in the tooltip: %q", got)
	}
}

func TestFileCleanupListsUseTheSharedReviewRow(t *testing.T) {
	large := newApp("/Users/demo")
	large.page = page(scan.Large)
	ld := large.pages[large.page]
	ld.scanned = true
	ld.result.Entries = []scan.Entry{
		{Name: "export.mov", Path: "/Users/demo/Downloads/export.mov", Category: "大型文件", Size: 2_400_000_000, Removable: true, Note: "视频"},
		{Name: "archive.zip", Path: "/Users/demo/Downloads/archive.zip", Category: "大型文件", Size: 860_000_000, Removable: true, Note: "安装包"},
	}
	ld.selected = make([]bool, 2)
	ld.filter()
	v := native.NewTester(large.view, 1120, 760)
	for _, want := range []string{"可清理", "2.4 GB", "export.mov", "~/Downloads/export.mov", "打开所在文件"} {
		if !v.HasText(want) && want != "打开所在文件" {
			t.Fatalf("large-file list missing %q in %v", want, v.Texts())
		}
	}
	if _, ok := v.Find("打开所在文件"); !ok || v.HasText("2 个项目") || v.HasText("视频") || v.HasText("大型文件 · ") || !v.HasText("archive.zip") {
		t.Fatalf("large-file list kept the old summary or repeated the type note: %v", v.Texts())
	}
	saveReviewSnapshot(t, v, "list-large-files-light-1120.png")
	if err := v.Click("选择 export.mov"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	v.Advance(time.Second)
	if ld.count != 1 || ld.bytes != 2_400_000_000 || !v.HasText("2.4 GB") {
		t.Fatalf("large-file selection kept the list total: count=%d bytes=%d texts=%v", ld.count, ld.bytes, v.Texts())
	}
	saveReviewSnapshot(t, v, "list-large-files-selected-light-1120.png")

	old := newApp("/Users/demo")
	old.page = page(scan.Old)
	od := old.pages[old.page]
	od.scanned = true
	od.result.Entries = []scan.Entry{
		{Name: "old-report.pdf", Path: "/Users/demo/Documents/old-report.pdf", Category: "陈旧文件", Size: 12_000_000, Removable: true, Modified: time.Date(2025, 3, 2, 9, 15, 0, 0, time.Local)},
		{Name: "notes.txt", Path: "/Users/demo/Downloads/notes.txt", Category: "陈旧文件", Size: 240_000, Removable: true, Modified: time.Date(2024, 12, 18, 18, 4, 0, 0, time.Local)},
	}
	od.selected = make([]bool, 2)
	od.filter()
	v = native.NewTester(old.view, 1120, 760)
	if !v.HasText("最后修改 2025-03-02") || !v.HasText("~/Documents/old-report.pdf") || v.HasText("陈旧文件 · ") {
		t.Fatalf("old-file list lost its date or path: %v", v.Texts())
	}
	saveReviewSnapshot(t, v, "list-old-files-light-1120.png")
	v = native.NewTester(old.view, 960, 680)
	saveReviewSnapshot(t, v, "list-old-files-light-960.png")

	dup := newApp("/Users/demo")
	dup.page = page(scan.Duplicates)
	dd := dup.pages[dup.page]
	dd.scanned = true
	keepA := &scan.Entry{Path: "/Users/demo/Downloads/keep-a.jpg", Name: "keep-a.jpg"}
	keepB := &scan.Entry{Path: "/Users/demo/Downloads/keep-b.jpg", Name: "keep-b.jpg"}
	dd.result.Entries = []scan.Entry{
		{Name: "copy-a.jpg", Path: "/Users/demo/Pictures/copy-a.jpg", Category: "重复文件", Size: 4_200_000, Removable: true, Keep: keepA},
		{Name: "copy-b.jpg", Path: "/Users/demo/Pictures/copy-b.jpg", Category: "重复文件", Size: 4_200_000, Removable: true, Keep: keepB},
		{Name: "copy-a-2.jpg", Path: "/Users/demo/Desktop/copy-a-2.jpg", Category: "重复文件", Size: 4_200_000, Removable: true, Keep: keepA},
	}
	dd.selected = make([]bool, 3)
	dd.filter()
	v = native.NewTester(dup.view, 1120, 760)
	if !v.HasText("保留 keep-a.jpg · 2 个副本") || !v.HasText("保留 keep-b.jpg · 1 个副本") || !v.HasText("~/Pictures/copy-a.jpg") || v.HasText("重复文件 · ") {
		t.Fatalf("duplicate list lost the kept copy or row path: %v", v.Texts())
	}
	saveReviewSnapshot(t, v, "list-duplicates-grouped-light-1120.png")
	v = native.NewTester(dup.view, 960, 680)
	saveReviewSnapshot(t, v, "list-duplicates-grouped-light-960.png")
	v = native.NewTester(dup.view, 1120, 760)
	if err := v.Click("选择 copy-a.jpg"); err != nil || !v.HasText("已选") {
		t.Fatalf("duplicate selection did not switch the headline: %v", v.Texts())
	}
	v.Frame()
	v.Advance(time.Second)
	saveReviewSnapshot(t, v, "list-duplicates-selected-light-1120.png")
}

func TestApplicationAndStartupListsUseTheSharedReviewRow(t *testing.T) {
	appsPage := newApp("/Users/demo")
	appsPage.page = page(scan.Applications)
	ad := appsPage.pages[appsPage.page]
	ad.scanned, ad.cached = true, true
	ad.scannedAt = time.Date(2026, 11, 12, 10, 30, 0, 0, time.Local)
	ad.result.Entries = []scan.Entry{
		{Path: "/Applications/Editor.app", Name: "编辑器", BundleID: "com.example.editor", Version: "1.2.3", Size: 123_000_000, Removable: true, Directory: true, Category: "应用程序"},
		{Path: "/Applications/Notes.app", Name: "笔记", BundleID: "com.example.notes", Version: "4.0", Size: 48_000_000, Removable: true, Directory: true, Category: "应用程序"},
		{Path: "/Applications/Mail.app", Name: "邮件", BundleID: "com.example.mail", Size: 36_000_000, Removable: true, Directory: true, Category: "应用程序"},
	}
	appsPage.appRunning = map[string]bool{ad.result.Entries[0].Path: true}
	ad.selected = make([]bool, len(ad.result.Entries))
	ad.filter()
	v := native.NewTester(appsPage.view, 1120, 760)
	for _, want := range []string{"应用程序", "207 MB", "编辑器", "1.2.3 · /Applications/Editor.app", "笔记", "4.0 · /Applications/Notes.app", "邮件", "/Applications/Mail.app"} {
		if !v.HasText(want) {
			t.Fatalf("application list missing %q in %v", want, v.Texts())
		}
	}
	if v.HasText("应用程序 · ") {
		t.Fatalf("application list repeated its category: %v", v.Texts())
	}
	runningName, runningOK := v.Find("编辑器")
	idleName, idleOK := v.Find("笔记")
	if !runningOK || !idleOK || runningName.X != idleName.X {
		t.Fatalf("application names are not aligned: running=%+v idle=%+v", runningName, idleName)
	}
	if _, ok := v.Find("打开所在文件"); !ok || v.HasText("3 个项目") {
		t.Fatalf("application list kept the old summary: %v", v.Texts())
	}
	saveReviewSnapshot(t, v, "list-applications-light-1120.png")
	if err := v.Click("选择 编辑器"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	v.Advance(time.Second)
	if ad.count != 1 || ad.bytes != 123_000_000 || !v.HasText("已选") || !v.HasText("123 MB") {
		t.Fatalf("application selection kept the list total: count=%d bytes=%d texts=%v", ad.count, ad.bytes, v.Texts())
	}
	saveReviewSnapshot(t, v, "list-applications-selected-light-1120.png")
	v = native.NewTester(appsPage.view, 960, 680)
	saveReviewSnapshot(t, v, "list-applications-selected-light-960.png")

	app := ad.result.Entries[0]
	appsPage.uninstall = &uninstallState{plan: apps.Plan{Groups: []apps.Group{{Application: app, Targets: []apps.Target{
		{Entry: app, Selected: true},
		{Entry: scan.Entry{Path: "/Users/demo/Library/Caches/com.example.editor", Category: "应用缓存", Size: 24_000_000, Directory: true}, Selected: true},
		{Entry: scan.Entry{Path: "/Users/demo/Library/Application Support/com.example.editor", Category: "支持文件 · 可能含个人数据", Size: 8_000_000, Directory: true}, Personal: true},
	}}}}, rows: []uninstallRow{{group: 0, heading: true}, {group: 0, target: 0}, {group: 0, target: 1}, {group: 0, target: 2}}}
	v = native.NewTester(appsPage.view, 1120, 760)
	if !v.HasText("Editor.app") || !v.HasText("com.example.editor") || !v.HasText("支持文件 · 可能含个人数据") || !v.HasText("~/Library/Application Support/com.example.editor") || !v.HasText("应用缓存") {
		t.Fatalf("uninstall review lost related files: %v", v.Texts())
	}
	if appsPage.uninstall.plan.Groups[0].Targets[2].Selected {
		t.Fatal("personal data was selected by default")
	}
	if _, ok := v.Find("打开所在文件"); !ok {
		t.Fatal("uninstall review lost the folder icon")
	}
	saveReviewSnapshot(t, v, "list-uninstall-light-1120.png")

	startup, sd := startupFixture()
	v = native.NewTester(startup.view, 1120, 760)
	if !v.HasText("定时备份") || !v.HasText("只读") {
		t.Fatalf("startup list lost its note or read-only mark: %v", v.Texts())
	}
	if !v.HasText("com.example.alpha") || !v.HasText("~/Library/LaunchAgents/com.example.alpha.plist") {
		t.Fatalf("startup list lost name or path: %v", v.Texts())
	}
	if _, ok := v.Find("启用 com.example.alpha"); !ok {
		t.Fatal("startup list lost the enable switch")
	}
	if _, ok := v.Find("打开所在文件"); !ok {
		t.Fatal("startup list lost the folder icon")
	}
	for _, e := range sd.result.Entries {
		if v.HasText(system.Bytes(e.Size)) {
			t.Fatalf("startup shows file size: %v", v.Texts())
		}
	}
	saveReviewSnapshot(t, v, "list-startup-light-1120.png")
	v = native.NewTester(startup.view, 960, 680)
	saveReviewSnapshot(t, v, "list-startup-light-960.png")
}
