package scan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestApplicationDiscoveryUsesSameBoundariesAsSnapshots(t *testing.T) {
	root, outside := testDir(t), testDir(t)
	for _, path := range []string{
		"Editor.app/Contents/payload",
		"Tools/Player.APP/Contents/payload",
		"Editor.app/Contents/Helper.app/Contents/payload",
		".hidden/Secret.app/Contents/payload",
	} {
		writeFile(t, filepath.Join(root, path), "data")
	}
	writeFile(t, filepath.Join(outside, "Other.app/Contents/payload"), "outside")
	if err := os.Symlink(outside, filepath.Join(root, "linked")); err != nil {
		t.Fatal(err)
	}
	var r Result
	err := scanApplications(context.Background(), []string{root}, Options{}, &r, func(n int64) { r.Visited++; r.Bytes += n }, func(e Entry) error {
		r.Entries = append(r.Entries, e)
		return nil
	})
	if err == nil || r.Skipped != 0 || len(r.Entries) != 2 || r.Visited != 3 || r.Bytes != 12 {
		t.Fatalf("unexpected discovery: %+v err=%v", r, err)
	}
	for _, e := range r.Entries {
		got, ok := ApplicationRoot(e.Path, []string{root})
		if !ok || got != root || e.Root != root || Revalidate(context.Background(), e) != nil {
			t.Fatalf("discovery and removal boundaries disagree: %+v", e)
		}
	}
	for _, path := range []string{"Editor.app/Contents/Helper.app", ".hidden/Secret.app", "../Escape.app"} {
		if _, ok := ApplicationRoot(filepath.Join(root, path), []string{root}); ok {
			t.Fatalf("invalid installation accepted: %s", path)
		}
	}
}

func TestApplicationDiscoveryReportsDepthLimitAndHonorsCancellation(t *testing.T) {
	root := testDir(t)
	path := root
	for i := 0; i <= maxApplicationDepth; i++ {
		path = filepath.Join(path, "folder")
	}
	writeFile(t, filepath.Join(path, "Deep.app/Contents/payload"), "data")
	if err := WalkApplications(context.Background(), []string{root}, func(_, _ string) error { t.Fatal("depth limit bypassed"); return nil }); err == nil {
		t.Fatal("incomplete discovery reported success")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := WalkApplications(ctx, []string{root}, func(_, _ string) error { t.Fatal("visited after cancellation"); return nil }); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation ignored: %v", err)
	}
}

func TestApplicationDiscoveryKeepsReadableAppsWhenOwnershipIsIncomplete(t *testing.T) {
	root, outside := testDir(t), testDir(t)
	writeFile(t, filepath.Join(root, "Tools/Visible.app/Contents/payload"), "data")
	writeFile(t, filepath.Join(outside, "Linked.app/Contents/payload"), "data")
	if err := os.Symlink(filepath.Join(outside, "Linked.app"), filepath.Join(root, "Linked.app")); err != nil {
		t.Fatal(err)
	}
	var paths []string
	err := WalkApplications(context.Background(), []string{root}, func(_, path string) error {
		paths = append(paths, path)
		return nil
	})
	if err == nil || len(paths) != 1 || paths[0] != filepath.Join(root, "Tools/Visible.app") {
		t.Fatalf("incomplete discovery lost readable apps or reported full ownership: paths=%v err=%v", paths, err)
	}
}

func TestHiddenDirectoriesAndDirectoryLinksBlockExclusiveOwnership(t *testing.T) {
	for _, name := range []string{"hidden", "linked"} {
		t.Run(name, func(t *testing.T) {
			root, outside := testDir(t), testDir(t)
			writeFile(t, filepath.Join(root, "Visible.app/Contents/payload"), "data")
			writeFile(t, filepath.Join(outside, "Other.app/Contents/payload"), "data")
			switch name {
			case "hidden":
				writeFile(t, filepath.Join(root, ".hidden/Other.app/Contents/payload"), "data")
			case "linked":
				if err := os.Symlink(outside, filepath.Join(root, "Mirrors")); err != nil {
					t.Fatal(err)
				}
			}
			var paths []string
			err := WalkApplications(context.Background(), []string{root}, func(_, path string) error {
				paths = append(paths, path)
				return nil
			})
			if err == nil || len(paths) != 1 || paths[0] != filepath.Join(root, "Visible.app") {
				t.Fatalf("skipped location established exclusive ownership: paths=%v err=%v", paths, err)
			}
		})
	}
}

func TestApplicationDiscoveryRetainsReadableAppsAfterPermissionFailure(t *testing.T) {
	root := testDir(t)
	writeFile(t, filepath.Join(root, "Readable.app/Contents/payload"), "data")
	blocked := filepath.Join(root, "Blocked")
	if err := os.Mkdir(blocked, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(blocked, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(blocked, 0700)
	if f, err := os.Open(blocked); err == nil {
		f.Close()
		t.Skip("test runner bypasses directory permissions")
	}
	var paths []string
	err := WalkApplications(context.Background(), []string{root}, func(_, path string) error {
		paths = append(paths, path)
		return nil
	})
	if !errors.Is(err, os.ErrPermission) || len(paths) != 1 || paths[0] != filepath.Join(root, "Readable.app") {
		t.Fatalf("permission failure lost readable apps or its error type: paths=%v err=%v", paths, err)
	}
}
