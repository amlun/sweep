package scan

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestDuplicatesPreserveHardlinksAndCountIndependentCopies(t *testing.T) {
	root := testDir(t)
	a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
	writeFile(t, a, "identical contents")
	writeFile(t, b, "identical contents")
	if err := os.Link(b, filepath.Join(root, "c")); err != nil {
		t.Fatal(err)
	}
	r := Run(context.Background(), Options{Mode: Duplicates, Scope: root}, nil)
	if len(r.Entries) != 1 || r.Entries[0].Path != a || r.Entries[0].Keep == nil || r.Entries[0].Keep.Path != b {
		t.Fatalf("hardlinks counted as reclaimable copies: %+v", r)
	}
	trash := testDir(t)
	report := Recycle(context.Background(), r.Entries, func(path string) error { return os.Rename(path, filepath.Join(trash, filepath.Base(path))) })
	if report.Moved != 1 || report.Unprocessed != 0 || len(report.Failed) != 0 {
		t.Fatalf("independent copy could not be recycled: %+v", report)
	}
	for _, path := range []string{b, filepath.Join(root, "c")} {
		if data, err := os.ReadFile(path); err != nil || string(data) != "identical contents" {
			t.Fatalf("hardlink was not preserved: data=%q err=%v", data, err)
		}
	}
	r = Run(context.Background(), Options{Mode: Duplicates, Scope: root}, nil)
	if len(r.Entries) != 0 {
		t.Fatal("hardlinks alone were listed as removable copies")
	}
}

func TestRecycleReportsTheMovedPaths(t *testing.T) {
	root := testDir(t)
	for _, name := range []string{"a", "b", "c"} {
		writeFile(t, filepath.Join(root, name), "candidate "+name)
	}
	r := Run(context.Background(), Options{Mode: Large, Scope: root, MinSize: 1}, nil)
	if len(r.Entries) != 3 {
		t.Fatalf("fixture: %+v", r.Entries)
	}
	failing := r.Entries[1].Path
	report := Recycle(context.Background(), r.Entries, func(path string) error {
		if path == failing {
			return os.ErrPermission
		}
		return nil
	})
	if report.Moved != 2 || len(report.Removed) != 2 || slices.Contains(report.Removed, failing) {
		t.Fatalf("moved paths not reported exactly: %+v", report)
	}
}

func TestRecycleAccountsForAllItemsAfterCancellation(t *testing.T) {
	root := testDir(t)
	for _, name := range []string{"a", "b", "c", "d"} {
		writeFile(t, filepath.Join(root, name), "candidate")
	}
	r := Run(context.Background(), Options{Mode: Large, Scope: root, MinSize: 1}, nil)
	for _, atStart := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		if atStart {
			cancel()
		}
		calls := 0
		report := Recycle(ctx, r.Entries, func(string) error { calls++; cancel(); return nil })
		cancel()
		wantMoved := 1
		if atStart {
			wantMoved = 0
		}
		if !report.Canceled || calls != wantMoved || report.Moved != wantMoved || report.Unprocessed != len(r.Entries)-wantMoved {
			t.Fatalf("cancellation dropped items: %+v calls=%d", report, calls)
		}
	}
}
