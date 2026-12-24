package scan

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testDir(t *testing.T) string {
	t.Helper()
	path, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return path
}
func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestLargeSkipsSymlinksAndPreservesFiles(t *testing.T) {
	root := testDir(t)
	outside := testDir(t)
	writeFile(t, filepath.Join(root, "real.txt"), "12345")
	writeFile(t, filepath.Join(outside, "secret.txt"), "private")
	if err := os.Symlink(outside, filepath.Join(root, "linked")); err != nil {
		t.Fatal(err)
	}
	r := Run(context.Background(), Options{Mode: Large, Scope: root, MinSize: 1}, nil)
	if len(r.Entries) != 1 || r.Entries[0].Name != "real.txt" {
		t.Fatalf("unexpected result: %+v", r)
	}
	if _, err := os.Stat(filepath.Join(root, "real.txt")); err != nil {
		t.Fatal("scan modified filesystem", err)
	}
}

func TestRecycleRejectsChangedFileAndKeepsOtherCandidates(t *testing.T) {
	root := testDir(t)
	a := filepath.Join(root, "a")
	b := filepath.Join(root, "b")
	writeFile(t, a, "one")
	writeFile(t, b, "two")
	r := Run(context.Background(), Options{Mode: Large, Scope: root, MinSize: 1}, nil)
	writeFile(t, a, "changed")
	var moved []string
	report := Recycle(context.Background(), r.Entries, func(path string) error { moved = append(moved, path); return nil })
	if report.Moved != 1 || len(report.Failed) != 1 || len(moved) != 1 || moved[0] != b {
		t.Fatalf("report=%+v moved=%v", report, moved)
	}
}

func TestCacheProtectsRecentContentsAndRejectsNewChild(t *testing.T) {
	home := testDir(t)
	root := filepath.Join(home, "Library/Caches")
	stale := filepath.Join(root, "old")
	recent := filepath.Join(root, "recent")
	writeFile(t, filepath.Join(stale, "data"), "old cache")
	writeFile(t, filepath.Join(recent, "new"), "fresh cache")
	old := time.Now().AddDate(0, 0, -30)
	for _, p := range []string{filepath.Join(stale, "data"), stale} {
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	r := Run(context.Background(), Options{Mode: Smart, Home: home}, nil)
	var staleEntry *Entry
	for i := range r.Entries {
		if r.Entries[i].Path == stale {
			staleEntry = &r.Entries[i]
		}
		if r.Entries[i].Path == recent && (r.Entries[i].Removable || !r.Entries[i].PolicyKept()) {
			t.Fatalf("recent cache was not held: %+v", r.Entries[i])
		}
	}
	if staleEntry == nil || !staleEntry.Removable {
		t.Fatalf("unexpected cache candidates: %+v", r)
	}
	writeFile(t, filepath.Join(stale, "new-child"), "must keep")
	// Restore directory metadata: a child fingerprint must still detect changes.
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}
	called := false
	report := Recycle(context.Background(), []Entry{*staleEntry}, func(string) error { called = true; return nil })
	if called || len(report.Failed) != 1 {
		t.Fatalf("changed directory accepted: %+v", report)
	}
}

func TestDuplicatesKeepOneAndRevalidateOriginal(t *testing.T) {
	root := testDir(t)
	for _, name := range []string{"a", "b", "c"} {
		writeFile(t, filepath.Join(root, name), "identical contents")
	}
	writeFile(t, filepath.Join(root, "different"), "different contents")
	if err := os.Link(filepath.Join(root, "a"), filepath.Join(root, "hardlink")); err != nil {
		t.Fatal(err)
	}
	r := Run(context.Background(), Options{Mode: Duplicates, Scope: root}, nil)
	if len(r.Entries) != 2 {
		t.Fatalf("expected two removable copies, got %+v", r)
	}
	for _, e := range r.Entries {
		if e.Keep == nil || e.Keep.Path != filepath.Join(root, "a") {
			t.Fatalf("missing original: %+v", e)
		}
	}
	writeFile(t, filepath.Join(root, "a"), "original changed")
	report := Recycle(context.Background(), r.Entries, func(string) error { t.Fatal("trash called without retained original"); return nil })
	if report.Moved != 0 || len(report.Failed) != 2 {
		t.Fatalf("unexpected report: %+v", report)
	}
}

func TestDuplicatesRevalidateOriginalBetweenRemovals(t *testing.T) {
	for _, change := range []string{"unchanged", "modified", "removed"} {
		t.Run(change, func(t *testing.T) {
			root, trash := testDir(t), testDir(t)
			for _, name := range []string{"a", "b", "c"} {
				writeFile(t, filepath.Join(root, name), "identical contents")
			}
			r := Run(context.Background(), Options{Mode: Duplicates, Scope: root}, nil)
			if len(r.Entries) != 2 || r.Entries[0].Keep == nil {
				t.Fatalf("expected two removable copies: %+v", r)
			}
			keep := r.Entries[0].Keep.Path
			calls := 0
			report := Recycle(context.Background(), r.Entries, func(path string) error {
				calls++
				if err := os.Rename(path, filepath.Join(trash, filepath.Base(path))); err != nil {
					return err
				}
				if calls == 1 {
					switch change {
					case "modified":
						writeFile(t, keep, "changed original")
					case "removed":
						if err := os.Remove(keep); err != nil {
							t.Fatal(err)
						}
					}
				}
				return nil
			})
			if change == "unchanged" {
				if calls != 2 || report.Moved != 2 || len(report.Failed) != 0 {
					t.Fatalf("unchanged original blocked cleanup: calls=%d report=%+v", calls, report)
				}
				return
			}
			if calls != 1 || report.Moved != 1 || len(report.Failed) != 1 {
				t.Fatalf("changed original allowed further removal: calls=%d report=%+v", calls, report)
			}
			if _, err := os.Stat(r.Entries[1].Path); err != nil {
				t.Fatalf("remaining copy was not preserved: %v", err)
			}
		})
	}
}

func TestDuplicatesFindsLargestPairsDespiteUniqueFilesAndHonorsLimit(t *testing.T) {
	root := testDir(t)
	writeFile(t, filepath.Join(root, "01-unique"), "1")
	writeFile(t, filepath.Join(root, "02-unique"), "12")
	writeFile(t, filepath.Join(root, "03-unique"), "123")
	writeFile(t, filepath.Join(root, "04-small-a"), "0123456789")
	writeFile(t, filepath.Join(root, "05-small-b"), "0123456789")
	large := "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMN"
	writeFile(t, filepath.Join(root, "06-large-a"), large)
	writeFile(t, filepath.Join(root, "07-large-b"), large)

	r := Run(context.Background(), Options{Mode: Duplicates, Scope: root, Limit: 2}, nil)
	if r.Truncated || len(r.Entries) != 2 || r.Entries[0].Size != int64(len(large)) || r.Entries[1].Size != 10 {
		t.Fatalf("unique files prematurely truncated duplicate scan: %+v", r)
	}

	r = Run(context.Background(), Options{Mode: Duplicates, Scope: root, Limit: 1}, nil)
	if !r.Truncated || len(r.Entries) != 1 || r.Entries[0].Size != int64(len(large)) {
		t.Fatalf("expected largest duplicate before result limit, got %+v", r)
	}
	var moved []string
	report := Recycle(context.Background(), r.Entries, func(path string) error { moved = append(moved, path); return nil })
	if report.Moved != 1 || len(report.Failed) != 0 || len(moved) != 1 {
		t.Fatalf("duplicate snapshot failed revalidation: report=%+v moved=%v", report, moved)
	}
}

func TestRecycleRejectsSymlinkReplacement(t *testing.T) {
	root := testDir(t)
	outside := testDir(t)
	path := filepath.Join(root, "data")
	writeFile(t, path, "candidate")
	r := Run(context.Background(), Options{Mode: Large, Scope: root, MinSize: 1}, nil)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, path); err != nil {
		t.Fatal(err)
	}
	report := Recycle(context.Background(), r.Entries, func(string) error { t.Fatal("symlink accepted"); return nil })
	if len(report.Failed) != 1 {
		t.Fatalf("unexpected report: %+v", report)
	}
}

func TestScanCancellationAndResultLimit(t *testing.T) {
	root := testDir(t)
	writeFile(t, filepath.Join(root, "a"), "a")
	writeFile(t, filepath.Join(root, "b"), "b")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := Run(ctx, Options{Mode: Large, Scope: root, MinSize: 1}, nil)
	if !r.Canceled || len(r.Entries) != 0 {
		t.Fatalf("cancellation ignored: %+v", r)
	}
	r = Run(context.Background(), Options{Mode: Large, Scope: root, MinSize: 1, Limit: 1}, nil)
	if !r.Truncated || len(r.Entries) != 1 {
		t.Fatalf("limit ignored: %+v", r)
	}
}

func TestReadOnlySpaceRejectsRecycleAndProtectedRoot(t *testing.T) {
	root := testDir(t)
	writeFile(t, filepath.Join(root, "a"), "space")
	r := Run(context.Background(), Options{Mode: Space, Scope: root}, nil)
	if len(r.Entries) != 1 || r.Entries[0].Removable {
		t.Fatalf("space result unsafe: %+v", r)
	}
	report := Recycle(context.Background(), r.Entries, func(string) error { t.Fatal("read-only result removed"); return nil })
	if len(report.Failed) != 1 {
		t.Fatal(report)
	}
	r = Run(context.Background(), Options{Mode: Large, Scope: "/"}, nil)
	if len(r.Entries) > 0 || r.Skipped != 1 {
		t.Fatalf("protected scope accepted: %+v", r)
	}
}

func TestValidScopeBlocksTrashAppBundlesAndDotfiles(t *testing.T) {
	home := testDir(t)
	trash := filepath.Join(home, ".Trash")
	appsDir := filepath.Join(home, "Applications")
	bundleContents := filepath.Join(home, "Downloads/Demo.app/Contents")
	hiddenSubdir := filepath.Join(home, ".ssh/keys")
	for _, dir := range []string{trash, appsDir, bundleContents, hiddenSubdir} {
		writeFile(t, filepath.Join(dir, "payload"), "123456")
		r := Run(context.Background(), Options{Mode: Large, Home: home, Scope: dir, MinSize: 1}, nil)
		if len(r.Entries) != 0 || r.Skipped == 0 {
			t.Fatalf("unsafe scope %s accepted: %+v", dir, r)
		}
	}

	writeFile(t, filepath.Join(home, ".zshrc"), "export PATH=/usr/bin")
	writeFile(t, filepath.Join(home, "Documents/notes.txt"), "regular document")
	old := time.Now().AddDate(-2, 0, 0)
	for _, p := range []string{filepath.Join(home, ".zshrc"), filepath.Join(home, "Documents/notes.txt")} {
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	r := Run(context.Background(), Options{Mode: Old, Home: home, Scope: home, OldDays: 30}, nil)
	if len(r.Entries) != 1 || r.Entries[0].Name != "notes.txt" {
		t.Fatalf("dotfile leaked into old file candidates: %+v", r.Entries)
	}
}
