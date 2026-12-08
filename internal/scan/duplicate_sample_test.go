package scan

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A finite operation budget makes this regression deterministic without timing
// assertions: distinct large samples must not read every full-file hash chunk.
func TestDuplicateSampleDistinctLargeFilesUsesBoundedWork(t *testing.T) {
	root := testDir(t)
	var group []Entry
	for i, name := range []string{"a", "b"} {
		data := make([]byte, 4<<20)
		data[0] = byte(i)
		path := filepath.Join(root, name)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		fi, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		group = append(group, Entry{Path: path, Size: fi.Size(), info: fi})
	}
	ctx := &duplicateSampleContext{Context: context.Background(), check: func(n int) error {
		if n >= 32 {
			return context.Canceled
		}
		return nil
	}}
	var result Result
	err := findDuplicates(ctx, map[int64][]Entry{4 << 20: group}, &result, func(Entry) error {
		t.Fatal("different files reported as duplicates")
		return nil
	}, func(string) {})
	if err != nil || result.Skipped != 0 {
		t.Fatalf("distinct large files exhausted bounded prefilter work: checks=%d err=%v skipped=%d", ctx.calls, err, result.Skipped)
	}
}

type duplicateSampleContext struct {
	context.Context
	calls int
	check func(int) error
}

func (c *duplicateSampleContext) Err() error {
	c.calls++
	return c.check(c.calls)
}

func duplicateSampleEntry(t *testing.T, root, name string, data []byte) Entry {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return Entry{Path: path, Root: root, Name: name, Size: fi.Size(), Modified: fi.ModTime(), info: fi, Removable: true}
}

func TestDuplicateSampleCollisionStillRequiresFullHash(t *testing.T) {
	root := testDir(t)
	data := make([]byte, 2<<20)
	a := duplicateSampleEntry(t, root, "a", data)
	b := duplicateSampleEntry(t, root, "b", data)
	// This byte is outside the head, middle and tail samples.
	data[len(data)/4] = 1
	c := duplicateSampleEntry(t, root, "c", data)
	var result Result
	err := findDuplicates(context.Background(), map[int64][]Entry{a.Size: {c, b, a}}, &result, func(e Entry) error {
		result.Entries = append(result.Entries, e)
		return nil
	}, func(string) {})
	if err != nil || result.Skipped != 0 || len(result.Entries) != 1 {
		t.Fatalf("collision treated as equality or real duplicate lost: err=%v result=%+v", err, result)
	}
	e := result.Entries[0]
	data[len(data)/4] = 0
	want := sha256.Sum256(data)
	if e.Path != b.Path || e.Keep == nil || e.Keep.Path != a.Path || !e.hashed || !e.Keep.hashed || e.digest != want || e.Keep.digest != want {
		t.Fatalf("missing complete digest or unstable original: %+v", e)
	}
}

func TestDuplicateSampleRetainsSharedInodeFirst(t *testing.T) {
	root := testDir(t)
	data := make([]byte, 2<<20)
	a := duplicateSampleEntry(t, root, "a", data)
	b := duplicateSampleEntry(t, root, "b", data)
	if err := os.Link(b.Path, filepath.Join(root, "c")); err != nil {
		t.Fatal(err)
	}
	r := Run(context.Background(), Options{Mode: Duplicates, Scope: root}, nil)
	if r.Skipped != 0 || len(r.Entries) != 1 || r.Entries[0].Path != a.Path || r.Entries[0].Keep == nil || r.Entries[0].Keep.Path != b.Path {
		t.Fatalf("shared inode counted as reclaimable or retention order changed: %+v", r)
	}
}

func TestDuplicateSampleHardlinkAliasSurvivesFirstPathHashError(t *testing.T) {
	root := testDir(t)
	data := make([]byte, 2<<20)
	a := duplicateSampleEntry(t, root, "a", data)
	bPath := filepath.Join(root, "b")
	if err := os.Link(a.Path, bPath); err != nil {
		t.Fatal(err)
	}
	bInfo, err := os.Lstat(bPath)
	if err != nil {
		t.Fatal(err)
	}
	a.info, err = os.Lstat(a.Path)
	if err != nil {
		t.Fatal(err)
	}
	b := Entry{Path: bPath, Size: bInfo.Size(), info: bInfo}
	c := duplicateSampleEntry(t, root, "c", data)
	visits := 0
	var result Result
	err = findDuplicates(context.Background(), map[int64][]Entry{a.Size: {a, b, c}}, &result, func(e Entry) error {
		result.Entries = append(result.Entries, e)
		return nil
	}, func(path string) {
		if path == a.Path {
			visits++
			if visits == 2 {
				if err := os.Remove(a.Path); err != nil {
					t.Fatal(err)
				}
			}
		}
	})
	if err != nil || result.Skipped != 1 || len(result.Entries) != 1 || result.Entries[0].Path != c.Path || result.Entries[0].Keep == nil || result.Entries[0].Keep.Path != b.Path {
		t.Fatalf("sample removed hardlink fallback: err=%v result=%+v", err, result)
	}
}

func TestDuplicateSampleChecksMetadataBeforeAndAfterReads(t *testing.T) {
	for _, duringRead := range []bool{false, true} {
		t.Run(map[bool]string{false: "before", true: "during"}[duringRead], func(t *testing.T) {
			e := duplicateSampleEntry(t, testDir(t), "file", make([]byte, 2<<20))
			change := func() {
				changed := e.Modified.Add(time.Hour)
				if err := os.Chtimes(e.Path, changed, changed); err != nil {
					t.Fatal(err)
				}
			}
			ctx := context.Context(context.Background())
			if duringRead {
				ctx = &duplicateSampleContext{Context: ctx, check: func(n int) error {
					if n == 3 {
						change()
					}
					return nil
				}}
			} else {
				change()
			}
			if _, err := sampleDuplicateFile(ctx, e, make([]byte, 4<<10)); err == nil {
				t.Fatal("sample accepted changed metadata")
			}
		})
	}
}

func TestDuplicateSampleChecksEachRegionAndCancellation(t *testing.T) {
	root := testDir(t)
	data := make([]byte, 2<<20)
	a := duplicateSampleEntry(t, root, "a", data)
	buf := make([]byte, 4<<10)
	want, err := sampleDuplicateFile(context.Background(), a, buf)
	if err != nil {
		t.Fatal(err)
	}
	for _, offset := range []int{0, len(data) / 2, len(data) - 1} {
		data[offset] = 1
		b := duplicateSampleEntry(t, root, "b", data)
		got, err := sampleDuplicateFile(context.Background(), b, buf)
		if err != nil || got == want {
			t.Fatalf("sample missed offset %d: err=%v", offset, err)
		}
		data[offset] = 0
	}
	ctx := &duplicateSampleContext{Context: context.Background(), check: func(n int) error {
		if n >= 3 {
			return context.Canceled
		}
		return nil
	}}
	if _, err := sampleDuplicateFile(ctx, a, buf); !errors.Is(err, context.Canceled) {
		t.Fatalf("sample ignored cancellation between reads: %v", err)
	}
}

func TestDuplicateSampleRejectsMissingSymlinkAndPermissionErrors(t *testing.T) {
	for _, kind := range []string{"missing", "symlink", "permission"} {
		t.Run(kind, func(t *testing.T) {
			root := testDir(t)
			e := duplicateSampleEntry(t, root, "a", make([]byte, 2<<20))
			switch kind {
			case "missing":
				if err := os.Remove(e.Path); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				other := duplicateSampleEntry(t, root, "other", make([]byte, 2<<20))
				if err := os.Remove(e.Path); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(other.Path, e.Path); err != nil {
					t.Fatal(err)
				}
			case "permission":
				if os.Geteuid() == 0 {
					t.Skip("root can read mode-000 files")
				}
				if err := os.Chmod(e.Path, 0); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := sampleDuplicateFile(context.Background(), e, make([]byte, 4<<10)); err == nil {
				t.Fatalf("sample accepted %s file", kind)
			}
		})
	}
}

func TestDuplicateSampleReportsPermissionDeniedAndPreservesUnreadableFiles(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read mode-000 files")
	}
	root := testDir(t)
	a := duplicateSampleEntry(t, root, "a", make([]byte, 2<<20))
	b := duplicateSampleEntry(t, root, "b", make([]byte, 2<<20))
	if err := os.Chmod(a.Path, 0); err != nil {
		t.Fatal(err)
	}
	var result Result
	err := findDuplicates(context.Background(), map[int64][]Entry{a.Size: {a, b}}, &result, func(Entry) error {
		t.Fatal("unreadable file used as a retained duplicate")
		return nil
	}, func(string) {})
	if err != nil || result.Skipped != 1 || !result.PermissionDenied {
		t.Fatalf("sample permission error lost: err=%v result=%+v", err, result)
	}
}

func TestDuplicateSampleSmallFilesKeepSingleHashPass(t *testing.T) {
	root := testDir(t)
	a := duplicateSampleEntry(t, root, "a", make([]byte, 16<<10))
	b := duplicateSampleEntry(t, root, "b", make([]byte, 16<<10))
	visits, added := 0, 0
	var result Result
	err := findDuplicates(context.Background(), map[int64][]Entry{a.Size: {a, b}}, &result, func(Entry) error {
		added++
		return nil
	}, func(string) { visits++ })
	if err != nil || result.Skipped != 0 || visits != 2 || added != 1 {
		t.Fatalf("small files incurred a sample pass: err=%v visits=%d added=%d result=%+v", err, visits, added, result)
	}
}

func TestDuplicateSampleMixedSizesHonorLargestFirstAndResultLimit(t *testing.T) {
	root := testDir(t)
	for _, name := range []string{"a", "b"} {
		duplicateSampleEntry(t, root, name, make([]byte, 2<<20))
		duplicateSampleEntry(t, root, name+"-small", make([]byte, 16<<10))
	}
	for _, limit := range []int{1, 2} {
		r := Run(context.Background(), Options{Mode: Duplicates, Scope: root, Limit: limit}, nil)
		if r.Skipped != 0 || r.Canceled || len(r.Entries) != limit || r.Entries[0].Size != 2<<20 || r.Truncated != (limit == 1) {
			t.Fatalf("sample changed largest-first limit behavior: limit=%d result=%+v", limit, r)
		}
		if limit == 2 && r.Entries[1].Size != 16<<10 {
			t.Fatalf("small duplicate lost: %+v", r)
		}
	}
}

func TestDuplicateSampleCancellationStopsWithoutWarningsOrCandidates(t *testing.T) {
	root := testDir(t)
	a := duplicateSampleEntry(t, root, "a", make([]byte, 2<<20))
	b := duplicateSampleEntry(t, root, "b", make([]byte, 2<<20))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var result Result
	err := findDuplicates(ctx, map[int64][]Entry{a.Size: {a, b}}, &result, func(Entry) error {
		t.Fatal("canceled sample produced a candidate")
		return nil
	}, func(string) { cancel() })
	if !errors.Is(err, context.Canceled) || result.Skipped != 0 {
		t.Fatalf("sample cancellation not propagated: err=%v result=%+v", err, result)
	}
}

func TestDuplicateSampleFullHashRechecksMetadata(t *testing.T) {
	root := testDir(t)
	a := duplicateSampleEntry(t, root, "a", make([]byte, 2<<20))
	b := duplicateSampleEntry(t, root, "b", make([]byte, 2<<20))
	visits := 0
	var result Result
	err := findDuplicates(context.Background(), map[int64][]Entry{a.Size: {a, b}}, &result, func(Entry) error {
		t.Fatal("file changed after sampling used in duplicate result")
		return nil
	}, func(path string) {
		if path == a.Path {
			visits++
			if visits == 2 {
				changed := a.Modified.Add(time.Hour)
				if err := os.Chtimes(a.Path, changed, changed); err != nil {
					t.Fatal(err)
				}
			}
		}
	})
	if err != nil || result.Skipped != 1 {
		t.Fatalf("full hash accepted post-sample mutation: err=%v result=%+v", err, result)
	}
}

func TestDuplicateSampleRecycleStillFullyHashesRetainedCopy(t *testing.T) {
	root := testDir(t)
	data := make([]byte, 2<<20)
	a := duplicateSampleEntry(t, root, "a", data)
	duplicateSampleEntry(t, root, "b", data)
	r := Run(context.Background(), Options{Mode: Duplicates, Scope: root}, nil)
	if len(r.Entries) != 1 {
		t.Fatalf("fixture: %+v", r)
	}
	// Preserve size and mtime; only the complete digest detects this change.
	data[len(data)/4] = 1
	if err := os.WriteFile(a.Path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(a.Path, a.Modified, a.Modified); err != nil {
		t.Fatal(err)
	}
	report := Recycle(context.Background(), r.Entries, func(string) error {
		t.Fatal("changed retained body accepted by sample")
		return nil
	})
	if report.Moved != 0 || len(report.Failed) != 1 {
		t.Fatalf("retained full hash bypassed: %+v", report)
	}
}

func TestDuplicateSampleFullHashReportsPermissionAndCancellation(t *testing.T) {
	for _, kind := range []string{"permission", "cancellation"} {
		t.Run(kind, func(t *testing.T) {
			if kind == "permission" && os.Geteuid() == 0 {
				t.Skip("root can read mode-000 files")
			}
			root := testDir(t)
			a := duplicateSampleEntry(t, root, "a", make([]byte, 2<<20))
			b := duplicateSampleEntry(t, root, "b", make([]byte, 2<<20))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			visits := 0
			var result Result
			err := findDuplicates(ctx, map[int64][]Entry{a.Size: {a, b}}, &result, func(Entry) error {
				t.Fatal("failed full hash supplied duplicate evidence")
				return nil
			}, func(path string) {
				if path == b.Path {
					visits++
					if visits == 2 {
						if kind == "cancellation" {
							cancel()
						} else if err := os.Chmod(b.Path, 0); err != nil {
							t.Fatal(err)
						}
					}
				}
			})
			if kind == "cancellation" {
				if !errors.Is(err, context.Canceled) || result.Skipped != 0 {
					t.Fatalf("full hash cancellation treated as file error: err=%v result=%+v", err, result)
				}
			} else if err != nil || result.Skipped != 1 || !result.PermissionDenied {
				t.Fatalf("full hash permission error lost: err=%v result=%+v", err, result)
			}
		})
	}
}
