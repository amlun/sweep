package scan

import (
	"context"
	"path/filepath"
	"testing"
)

func TestScanProgressReportsDirectoryStageAndFinalCounters(t *testing.T) {
	root := testDir(t)
	writeFile(t, filepath.Join(root, "nested/file"), "12345")
	var updates []Progress
	r := Run(context.Background(), Options{Mode: Space, Scope: root}, func(p Progress) { updates = append(updates, p) })
	if len(updates) < 2 {
		t.Fatal("missing initial and completed progress")
	}
	first, last := updates[0], updates[len(updates)-1]
	if first.Path != filepath.Join(root, "nested") || first.Phase != "计量目录" || last.Files != r.Visited || last.Bytes != r.Bytes || last.Candidates != len(r.Entries) || last.Elapsed <= 0 {
		t.Fatalf("invalid progress snapshot: first=%+v last=%+v result=%+v", first, last, r)
	}
	if len(updates) > 2 {
		t.Fatal("fast scan was not coalesced")
	}
}
