package scan

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func trashFixture(t *testing.T) (string, string) {
	t.Helper()
	home := testDir(t)
	root := filepath.Join(home, ".Trash")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	return home, root
}

func TestTrashDeletesOnlyReviewedUserTrashItems(t *testing.T) {
	home, root := trashFixture(t)
	writeFile(t, filepath.Join(root, "folder/data"), "12345")
	writeFile(t, filepath.Join(root, "keep"), "keep")
	writeFile(t, filepath.Join(home, "Documents/personal"), "untouched")
	r := Run(context.Background(), Options{Mode: Trash, Home: home, Scope: filepath.Join(home, "Documents")}, nil)
	if len(r.Entries) != 2 || r.Skipped != 0 {
		t.Fatalf("unexpected scan: %+v", r)
	}
	var selected Entry
	for _, e := range r.Entries {
		if e.Name == "folder" {
			selected = e
		}
	}
	writeFile(t, filepath.Join(root, "new-after-scan"), "new")
	report := EmptyTrash(context.Background(), home, []Entry{selected, selected}, nil, nil)
	if len(report.Removed) != 1 || report.Bytes != 5 || report.Files != 2 || len(report.Failed) > 0 {
		t.Fatalf("unexpected deletion: %+v", report)
	}
	if _, err := os.Stat(selected.Path); !os.IsNotExist(err) {
		t.Fatalf("selected item remains: %v", err)
	}
	for _, path := range []string{root, filepath.Join(root, "keep"), filepath.Join(root, "new-after-scan"), filepath.Join(home, "Documents/personal")} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("unselected path affected: %s %v", path, err)
		}
	}
}

func TestTrashRejectsUnscannedAndChangedCandidates(t *testing.T) {
	for _, kind := range []string{"display-only", "other-mode", "outside", "root", "changed", "new-child", "protected", "canceled", "linked-replacement"} {
		t.Run(kind, func(t *testing.T) {
			home, root := trashFixture(t)
			path := filepath.Join(root, "folder")
			writeFile(t, filepath.Join(path, "data"), "original")
			r := Run(context.Background(), Options{Mode: Trash, Home: home}, nil)
			entry := r.Entries[0]
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var protected []string
			switch kind {
			case "display-only":
				entry = Entry{Path: path, Root: root, Name: "folder", Removable: true}
			case "other-mode":
				var err error
				entry, err = Capture(ctx, root, path, "other")
				if err != nil {
					t.Fatal(err)
				}
			case "outside":
				writeFile(t, filepath.Join(home, "Documents/personal"), "keep")
				entry.Path = filepath.Join(home, "Documents/personal")
			case "root":
				entry.Path = root
			case "changed":
				writeFile(t, filepath.Join(path, "data"), "changed after review")
			case "new-child":
				writeFile(t, filepath.Join(path, "new"), "keep")
			case "protected":
				protected = []string{filepath.Join(path, "data")}
			case "canceled":
				cancel()
			case "linked-replacement":
				if err := os.Rename(path, path+"-saved"); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(path+"-saved", path); err != nil {
					t.Fatal(err)
				}
			}
			report := EmptyTrash(ctx, home, []Entry{entry}, protected, nil)
			if report.Files != 0 || len(report.Removed) > 0 || (!report.Canceled && len(report.Failed) == 0) {
				t.Fatalf("unsafe item removed: %+v", report)
			}
		})
	}
}

func TestTrashLinksAndHardlinksPreserveOutsideContent(t *testing.T) {
	home, root := trashFixture(t)
	outside := filepath.Join(home, "Documents/personal")
	writeFile(t, outside, "keep")
	writeFile(t, filepath.Join(root, "folder/data"), "old")
	if err := os.Symlink(outside, filepath.Join(root, "folder/link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "top-link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(outside, filepath.Join(root, "hardlink")); err != nil {
		t.Fatal(err)
	}
	r := Run(context.Background(), Options{Mode: Trash, Home: home}, nil)
	if len(r.Entries) != 2 {
		t.Fatalf("top symlink should be excluded: %+v", r)
	}
	report := EmptyTrash(context.Background(), home, r.Entries, nil, nil)
	if len(report.Failed) > 0 || len(report.Removed) != 2 {
		t.Fatal(report)
	}
	data, err := os.ReadFile(outside)
	if err != nil || string(data) != "keep" {
		t.Fatal("linked content affected", err)
	}
	if _, err := os.Lstat(filepath.Join(root, "top-link")); err != nil {
		t.Fatal("unreviewed top link removed", err)
	}
}

func TestTrashNewChildrenDuringRemovalArePreserved(t *testing.T) {
	home, root := trashFixture(t)
	writeFile(t, filepath.Join(root, "folder/old"), "old")
	r := Run(context.Background(), Options{Mode: Trash, Home: home}, nil)
	added := false
	report := EmptyTrash(context.Background(), home, r.Entries, nil, func(Progress) {
		if !added {
			added = true
			writeFile(t, filepath.Join(root, "folder/new"), "keep")
		}
	})
	if !added || len(report.Removed) != 0 || len(report.Failed) != 1 || report.Files != 1 || report.Bytes != 3 {
		t.Fatalf("partial removal misreported: %+v", report)
	}
	if data, err := os.ReadFile(filepath.Join(root, "folder/new")); err != nil || string(data) != "keep" {
		t.Fatal("new child was removed", err)
	}
}

func TestTrashCancellationDuringRemovalReportsPartialProgress(t *testing.T) {
	home, root := trashFixture(t)
	writeFile(t, filepath.Join(root, "folder/one"), "one")
	writeFile(t, filepath.Join(root, "folder/two"), "two")
	r := Run(context.Background(), Options{Mode: Trash, Home: home}, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	report := EmptyTrash(ctx, home, r.Entries, nil, func(Progress) { cancel() })
	if !report.Canceled || report.Files != 1 || len(report.Removed) != 0 {
		t.Fatalf("cancellation ignored: %+v", report)
	}
	remaining, err := os.ReadDir(filepath.Join(root, "folder"))
	if err != nil || len(remaining) != 1 {
		t.Fatalf("unexpected remaining contents: %v %v", remaining, err)
	}
}

func TestTrashRejectsLinkedRootAndNeverUsesRecycle(t *testing.T) {
	home, root := trashFixture(t)
	writeFile(t, filepath.Join(root, "file"), "old")
	r := Run(context.Background(), Options{Mode: Trash, Home: home}, nil)
	recycled := Recycle(context.Background(), r.Entries, func(string) error { t.Fatal("trash item was recycled instead of permanently confirmed"); return nil })
	if recycled.Moved != 0 || len(recycled.Failed) != 1 {
		t.Fatal(recycled)
	}
	if err := os.Rename(root, root+"-saved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root+"-saved", root); err != nil {
		t.Fatal(err)
	}
	r = Run(context.Background(), Options{Mode: Trash, Home: home}, nil)
	if len(r.Entries) != 0 || r.Skipped == 0 {
		t.Fatalf("linked trash was scanned: %+v", r)
	}
	for _, home := range []string{"", "/", "relative"} {
		if _, err := trashRoot(home); err == nil {
			t.Fatal("invalid home accepted")
		}
	}
}

func TestTrashScanHonorsProtectionCancellationAndLimits(t *testing.T) {
	home, root := trashFixture(t)
	for _, name := range []string{"one", "two", "keep"} {
		writeFile(t, filepath.Join(root, name), name)
	}
	r := Run(context.Background(), Options{Mode: Trash, Home: home, ProtectedPaths: []string{filepath.Join(root, "keep")}}, nil)
	if len(r.Entries) != 2 {
		t.Fatalf("protected item included: %+v", r)
	}
	r = Run(context.Background(), Options{Mode: Trash, Home: home, Limit: 1}, nil)
	if !r.Truncated || len(r.Entries) != 1 {
		t.Fatal("unbounded trash scan")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if r := Run(ctx, Options{Mode: Trash, Home: home}, nil); !r.Canceled {
		t.Fatal("scan cancellation ignored")
	}
	missing := testDir(t)
	if r := Run(context.Background(), Options{Mode: Trash, Home: missing}, nil); len(r.Entries) != 0 || r.Skipped > 0 {
		t.Fatal("missing trash is not empty", r)
	}
}

func TestTrashInventoryEnforcesMemoryBound(t *testing.T) {
	home, root := trashFixture(t)
	writeFile(t, filepath.Join(root, "one"), "keep")
	dir, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	fi, err := os.Stat(root)
	if err != nil {
		t.Fatal(err)
	}
	count := maxTrashNodes
	_, err = inventoryTrash(context.Background(), dir, "one", fi, 0, &count)
	if err == nil || !strings.Contains(err.Error(), "上限") {
		t.Fatal("inventory limit ignored", home, err)
	}
}

func TestTrashProtectsLinkReplacementDuringRemoval(t *testing.T) {
	home, root := trashFixture(t)
	for _, name := range []string{"one", "two"} {
		writeFile(t, filepath.Join(root, "folder", name), "old")
	}
	outside := filepath.Join(home, "Documents/personal")
	writeFile(t, outside, "keep")
	r := Run(context.Background(), Options{Mode: Trash, Home: home}, nil)
	replaced := false
	report := EmptyTrash(context.Background(), home, r.Entries, nil, func(Progress) {
		if replaced {
			return
		}
		replaced = true
		remaining, err := os.ReadDir(filepath.Join(root, "folder"))
		if err != nil || len(remaining) != 1 {
			t.Fatal("missing remaining child", err)
		}
		path := filepath.Join(root, "folder", remaining[0].Name())
		if err := os.Rename(path, path+"-saved"); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, path); err != nil {
			t.Fatal(err)
		}
	})
	if report.Files != 1 || len(report.Removed) != 0 || len(report.Failed) != 1 {
		t.Fatalf("replacement was removed: %+v", report)
	}
	if data, err := os.ReadFile(outside); err != nil || string(data) != "keep" {
		t.Fatal("outside link target modified", err)
	}
}

func TestTrashPartialFailureDoesNotBlockOtherTopLevelItems(t *testing.T) {
	home, root := trashFixture(t)
	writeFile(t, filepath.Join(root, "changed"), "old")
	writeFile(t, filepath.Join(root, "stable"), "keep")
	r := Run(context.Background(), Options{Mode: Trash, Home: home}, nil)
	writeFile(t, filepath.Join(root, "changed"), "changed after scan")
	report := EmptyTrash(context.Background(), home, r.Entries, nil, nil)
	if len(report.Removed) != 1 || len(report.Failed) != 1 || report.Bytes != 4 {
		t.Fatal(report)
	}
	if data, err := os.ReadFile(filepath.Join(root, "changed")); err != nil || string(data) != "changed after scan" {
		t.Fatal("changed file modified", err)
	}
}
