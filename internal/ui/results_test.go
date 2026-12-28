package ui

import (
	"testing"
	"time"

	"github.com/amlun/sweep/internal/scan"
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
	for _, want := range []string{"可清理", "2.4 GB", "export.mov", "大型文件 · ~/Downloads/export.mov", "打开所在文件"} {
		if !v.HasText(want) && want != "打开所在文件" {
			t.Fatalf("large-file list missing %q in %v", want, v.Texts())
		}
	}
	if _, ok := v.Find("打开所在文件"); !ok || v.HasText("2 个项目") || v.HasText("视频") || !v.HasText("archive.zip") {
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
	if !v.HasText("最后修改 2025-03-02") || !v.HasText("陈旧文件 · ~/Documents/old-report.pdf") {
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
	if !v.HasText("保留 keep-a.jpg · 2 个副本") || !v.HasText("保留 keep-b.jpg · 1 个副本") || !v.HasText("重复文件 · ~/Pictures/copy-a.jpg") {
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
