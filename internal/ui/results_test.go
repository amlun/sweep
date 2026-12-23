package ui

import (
	"testing"
	"time"

	"github.com/amlun/sweep/internal/scan"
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
