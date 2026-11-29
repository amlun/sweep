package scan

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestSpaceHierarchySurvivesFilesystemRemovalAndRemainsReadOnly(t *testing.T) {
	root := testDir(t)
	writeFile(t, filepath.Join(root, "first/nested/a"), "12345")
	writeFile(t, filepath.Join(root, "second/b"), "123")
	if err := os.Mkdir(filepath.Join(root, "empty"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "first"), filepath.Join(root, "linked")); err != nil {
		t.Fatal(err)
	}
	r := Run(context.Background(), Options{Mode: Space, Scope: root}, nil)
	if r.Space == nil || r.Visited != 2 || r.Bytes != 8 || r.Space.Limited() {
		t.Fatalf("snapshot required another pass or lost its tree: %+v", r)
	}
	if err := os.Rename(root, root+"-moved"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Rename(root+"-moved", root) })
	for _, tc := range []struct {
		path string
		n    int
		size int64
	}{{root, 3, 8}, {filepath.Join(root, "first"), 1, 5}, {filepath.Join(root, "first/nested"), 1, 5}, {filepath.Join(root, "second"), 1, 3}, {filepath.Join(root, "empty"), 0, 0}} {
		view, ok := r.Space.Directory(tc.path)
		if !ok || len(view.Entries) != tc.n || view.Skipped != 0 || view.Truncated {
			t.Fatalf("missing retained view of %s: %+v", tc.path, view)
		}
		var size int64
		for _, e := range view.Entries {
			size += e.Size
			if e.State != Complete || e.Removable || e.Root != tc.path || filepath.Dir(e.Path) != tc.path || e.info != nil || e.Name == "linked" {
				t.Fatalf("invalid or destructive hierarchy entry: %+v", e)
			}
		}
		if size != tc.size {
			t.Fatalf("wrong retained size for %s: %d", tc.path, size)
		}
	}
	if _, ok := r.Space.Directory(filepath.Dir(root)); ok {
		t.Fatal("snapshot escaped its analysis root")
	}
}

func TestSpaceHierarchyTruncationDoesNotStopMeasurement(t *testing.T) {
	root := testDir(t)
	writeFile(t, filepath.Join(root, "folder/a"), "123")
	writeFile(t, filepath.Join(root, "folder/b"), "12345")
	r := Run(context.Background(), Options{Mode: Space, Scope: root, Limit: 1}, nil)
	if r.Space == nil || r.Bytes != 8 || r.Visited != 2 || r.Truncated || r.Entries[0].Size != 8 {
		t.Fatalf("detail retention truncated the actual measurement: %+v", r)
	}
	view, ok := r.Space.Directory(filepath.Join(root, "folder"))
	if !ok || !view.Truncated || len(view.Entries) != 1 || !r.Space.Limited() {
		t.Fatal("truncated directory details were presented as complete")
	}
}

func TestSpaceHierarchyBudgetsAreBounded(t *testing.T) {
	for _, budget := range []string{"items", "directories", "text"} {
		t.Run(budget, func(t *testing.T) {
			s := newSpaceIndex("/root", 20000)
			d := s.directory("/root/child")
			switch budget {
			case "items":
				s.items = maxSpaceItems
			case "directories":
				for i := 0; i < maxSpaceDirs; i++ {
					s.directories[fmt.Sprintf("/root/%d", i)] = d
				}
				if s.directory("/root/other") != nil || !s.Limited() {
					t.Fatal("directory count exceeded the budget")
				}
				return
			case "text":
				s.text = maxSpaceText
			}
			s.add(d, Entry{Name: "file", Size: 42})
			if len(d.items) != 0 || !d.truncated || !s.Limited() || s.items > maxSpaceItems || s.text > maxSpaceText {
				t.Fatal("retained details exceeded a memory budget")
			}
		})
	}
}

func TestSpaceAllocationDedupsHardLinksAndKeepsLogicalSize(t *testing.T) {
	root := testDir(t)
	dir := filepath.Join(root, "data")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	payload := bytes.Repeat([]byte("x"), 8192)
	original := filepath.Join(dir, "original")
	if err := os.WriteFile(original, payload, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(original, filepath.Join(dir, "alias")); err != nil {
		t.Fatal(err)
	}
	sparsePath := filepath.Join(dir, "sparse")
	sparse, err := os.OpenFile(sparsePath, os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if err := sparse.Truncate(1 << 20); err != nil {
		t.Fatal(err)
	}
	if err := sparse.Close(); err != nil {
		t.Fatal(err)
	}
	r := Run(context.Background(), Options{Mode: Space, Scope: root}, nil)
	if len(r.Entries) != 1 || !r.Entries[0].AllocatedKnown || r.Entries[0].Name != "data" {
		t.Fatalf("directory allocation was not measured: %+v", r.Entries)
	}
	folder := r.Entries[0]
	const logical = 8192*2 + 1<<20
	if folder.Size != logical {
		t.Fatalf("logical size changed while adding allocation: %d", folder.Size)
	}
	view, ok := r.Space.Directory(dir)
	if !ok || len(view.Entries) != 3 {
		t.Fatalf("allocation details were not retained: %+v", view)
	}
	var displayed int64
	for _, e := range view.Entries {
		if !e.AllocatedKnown {
			t.Fatalf("file allocation missing: %+v", e)
		}
		displayed += e.Allocated
		if e.Name == "sparse" && e.Size == 1<<20 && e.Allocated >= e.Size {
			t.Fatalf("sparse file reported a full allocation: %+v", e)
		}
		if (e.Name == "original" || e.Name == "alias") && e.Allocated == 0 {
			t.Fatalf("hard link row hid its own allocation: %+v", e)
		}
	}
	if folder.Allocated >= displayed {
		t.Fatalf("directory total counted a hard link twice: directory=%d rows=%d", folder.Allocated, displayed)
	}
	if !r.AllocatedKnown || r.Allocated != folder.Allocated || !view.AllocatedKnown || view.Allocated != folder.Allocated {
		t.Fatalf("directory total was not kept for the current view: root=%d/%v view=%d/%v folder=%d", r.Allocated, r.AllocatedKnown, view.Allocated, view.AllocatedKnown, folder.Allocated)
	}
}

func TestSpaceDedupTracksOnlyHardLinkedFiles(t *testing.T) {
	root := testDir(t)
	for i := range 50 {
		writeFile(t, filepath.Join(root, "plain", fmt.Sprint(i)), "single link")
	}
	writeFile(t, filepath.Join(root, "a/original"), "shared")
	if err := os.Link(filepath.Join(root, "a/original"), filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Lstat(root)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]struct{}{}
	measured := measureSpace(context.Background(), root, fi, 0, &Result{}, func(int64) {}, nil, seen)
	if len(seen) != 1 || !measured.known {
		t.Fatalf("dedup table grew with single-link files: %d entries", len(seen))
	}
}

func TestCanceledSpaceHierarchyIsNotPublished(t *testing.T) {
	root := testDir(t)
	writeFile(t, filepath.Join(root, "folder/file"), "123")
	ctx, cancel := context.WithCancel(context.Background())
	r := Run(ctx, Options{Mode: Space, Scope: root}, func(Progress) { cancel() })
	if !r.Canceled || r.Space != nil {
		t.Fatal("canceled measurement published an incomplete navigable snapshot")
	}
}
