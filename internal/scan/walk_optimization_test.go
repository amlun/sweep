package scan

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func legacyStamp(path string, fi os.FileInfo) [32]byte {
	return sha256.Sum256(fmt.Appendf(nil, "%s\x00%d\x00%d\x00%d\x00%s", path, fi.Size(), fi.ModTime().UnixNano(), fi.Mode(), identity(fi)))
}

func TestStampPreservesLegacyEncoding(t *testing.T) {
	root := testDir(t)
	file := filepath.Join(root, "file")
	writeFile(t, file, "metadata")
	link := filepath.Join(root, "link")
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{root, file, link} {
		info, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{path, "", "中文\x00metadata", strings.Repeat("long-path/", 200)} {
			if got, want := stamp(name, info), legacyStamp(name, info); got != want {
				t.Fatalf("fingerprint encoding changed for %q (%s)", name, info.Mode())
			}
		}
	}
}

func TestSnapshotMatchesIndependentMetadataWalk(t *testing.T) {
	root, outside := testDir(t), testDir(t)
	writeFile(t, filepath.Join(root, "a"), "one")
	writeFile(t, filepath.Join(root, "nested/b"), "second")
	writeFile(t, filepath.Join(outside, "private"), "must not be measured")
	if err := os.Link(filepath.Join(root, "a"), filepath.Join(root, "hardlink")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	var want treeSnapshot
	wantFiles := 0
	err := filepath.WalkDir(root, func(path string, de fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		digest := legacyStamp(path, info)
		for i := range digest {
			want.fingerprint[i] ^= digest[i]
		}
		if info.ModTime().After(want.newest) {
			want.newest = info.ModTime()
		}
		if info.Mode().IsRegular() {
			want.size += info.Size()
			wantFiles++
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	files, bytes := 0, int64(0)
	got, err := snapshot(context.Background(), root, func(n int64) { files++; bytes += n }, 0)
	if err != nil || got != want || files != wantFiles || bytes != want.size {
		t.Fatalf("snapshot mismatch: got=%+v want=%+v files=%d/%d bytes=%d err=%v", got, want, files, wantFiles, bytes, err)
	}
	// A later traversal must observe new contents even if the root's mtime is
	// unchanged; scan-time metadata must never become a revalidation cache.
	writeFile(t, filepath.Join(root, "nested/b"), "changed content")
	after, err := snapshot(context.Background(), root, nil, 0)
	if err != nil || after.fingerprint == got.fingerprint {
		t.Fatalf("fresh metadata not observed: %v", err)
	}
}

func TestSnapshotCancellationStopsTraversal(t *testing.T) {
	root := testDir(t)
	for _, name := range []string{"a", "b", "c"} {
		writeFile(t, filepath.Join(root, name), name)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	files := 0
	_, err := snapshot(ctx, root, func(int64) { files++; cancel() }, 0)
	if !errors.Is(err, context.Canceled) || files != 1 {
		t.Fatalf("files=%d err=%v", files, err)
	}
	_, err = snapshot(context.Background(), root, func(int64) { t.Fatal("depth limit ignored") }, 129)
	if err == nil {
		t.Fatal("depth limit ignored")
	}
}

func TestOldCutoffRemainsStrict(t *testing.T) {
	root := testDir(t)
	now := time.Date(2026, time.November, 27, 12, 0, 0, 0, time.UTC)
	cutoff := now.AddDate(0, 0, -30)
	for _, tc := range []struct {
		name     string
		modified time.Time
	}{
		{"older", cutoff.Add(-time.Second)}, {"boundary", cutoff}, {"newer", cutoff.Add(time.Second)},
	} {
		path := filepath.Join(root, tc.name)
		writeFile(t, path, "content")
		if err := os.Chtimes(path, tc.modified, tc.modified); err != nil {
			t.Fatal(err)
		}
	}
	r := Run(context.Background(), Options{Mode: Old, Scope: root, Now: now, OldDays: 30}, nil)
	if len(r.Entries) != 1 || r.Entries[0].Name != "older" {
		t.Fatalf("cutoff behavior changed: %+v", r)
	}
}
