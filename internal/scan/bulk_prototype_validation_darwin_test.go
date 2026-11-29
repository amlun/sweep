//go:build darwin

package scan

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestBulkPrototypeMetadataMatchesLstat(t *testing.T) {
	root, outside := testDir(t), testDir(t)
	for _, name := range []string{"regular", "empty", "\u6587\u4ef6-\U0001f9f9", ".hidden", "no-access", "resource", strings.Repeat("long", 50)} {
		writeFile(t, filepath.Join(root, name), "data")
	}
	if err := os.Truncate(filepath.Join(root, "empty"), 0); err != nil {
		t.Fatal(err)
	}
	sparse := filepath.Join(root, "sparse")
	writeFile(t, sparse, "")
	if err := os.Truncate(sparse, 16<<20); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "directory/child"), "child")
	if err := os.Link(filepath.Join(root, "regular"), filepath.Join(root, "hardlink")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "symlink")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "missing"), filepath.Join(root, "dangling")); err != nil {
		t.Fatal(err)
	}
	modified := time.Unix(1700000000, 123456789)
	if err := os.Chtimes(filepath.Join(root, "regular"), modified, modified); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(root, "regular"), 0640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(root, "no-access"), 0); err != nil {
		t.Fatal(err)
	}
	// Allocation must agree with stat even with an additional resource fork.
	if err := os.WriteFile(filepath.Join(root, "resource")+"/..namedfork/rsrc", make([]byte, 8192), 0600); err != nil {
		t.Fatal(err)
	}
	if err := unix.Clonefile(filepath.Join(root, "regular"), filepath.Join(root, "clone"), 0); err != nil {
		if !errors.Is(err, unix.ENOTSUP) {
			t.Fatal(err)
		}
		t.Log("clone metadata not tested: filesystem does not support clonefile")
	}
	var reader bulkPrototypeReader
	seen := map[string]bool{}
	err := reader.each(context.Background(), root, 0, func(e bulkPrototypeEntry) error {
		if seen[e.name] {
			return fmt.Errorf("duplicate name %q", e.name)
		}
		seen[e.name] = true
		info, err := os.Lstat(filepath.Join(root, e.name))
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() && !e.matches(info) {
			return fmt.Errorf("metadata differs for %q: bulk=%+v stat=%+v", e.name, e, info.Sys())
		}
		if !info.Mode().IsRegular() && e.complete {
			return fmt.Errorf("non-file accepted as a complete regular file: %q", e.name)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(seen) != len(entries) {
		t.Fatalf("entries=%d seen=%d err=%v", len(entries), len(seen), err)
	}
}

func TestBulkPrototypeScanMatchesCurrentResults(t *testing.T) {
	root, outside := testDir(t), testDir(t)
	for _, name := range []string{"a", "nested/b", "nested/deeper/c", "other/d", "Demo.APP/Contents/keep", "Library/keep", ".hidden/keep", "protected/keep"} {
		writeFile(t, filepath.Join(root, name), "contents")
	}
	writeFile(t, filepath.Join(outside, "private"), "outside")
	if err := os.Symlink(outside, filepath.Join(root, "linked")); err != nil {
		t.Fatal(err)
	}
	for _, size := range []int64{1, 100} {
		opts := Options{Mode: Large, Scope: root, MinSize: size, ProtectedPaths: []string{filepath.Join(root, "protected")}}
		want := Run(context.Background(), opts, nil)
		got, _, err := scanBulkPrototype(context.Background(), opts)
		if err != nil {
			t.Fatal(err)
		}
		if got.Visited != want.Visited || got.Bytes != want.Bytes || len(got.Entries) != len(want.Entries) {
			t.Fatalf("counters differ: got=%+v want=%+v", got, want)
		}
		for i, e := range got.Entries {
			w := want.Entries[i]
			if e.Path != w.Path || e.Root != w.Root || e.Name != w.Name || e.Category != w.Category || e.Size != w.Size || e.Modified != w.Modified || e.Removable != w.Removable || e.Directory != w.Directory || e.fingerprint != w.fingerprint || !unchanged(e.info, w.info) {
				t.Fatalf("candidate differs: got=%+v want=%+v", e, w)
			}
			if err := Revalidate(context.Background(), e); err != nil {
				t.Fatalf("normal removal revalidation failed: %v", err)
			}
		}
	}
}

func TestBulkPrototypeCancellationAndOpenErrors(t *testing.T) {
	root := testDir(t)
	writeFile(t, filepath.Join(root, "a"), "a")
	writeFile(t, filepath.Join(root, "b"), "b")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var reader bulkPrototypeReader
	calls := 0
	err := reader.each(ctx, root, 0, func(bulkPrototypeEntry) error { calls++; cancel(); return nil })
	if !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("cancel ignored: count=%d err=%v", calls, err)
	}
	for _, path := range []string{filepath.Join(root, "a"), filepath.Join(root, "missing")} {
		if err := reader.each(context.Background(), path, 0, func(bulkPrototypeEntry) error { t.Fatal("unexpected callback"); return nil }); err == nil {
			t.Fatalf("open error ignored: %s", path)
		}
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	if err := reader.each(context.Background(), link, 0, func(bulkPrototypeEntry) error { t.Fatal("symlink followed"); return nil }); err == nil {
		t.Fatal("symlink directory accepted")
	}
}

func BenchmarkBulkPrototype(b *testing.B) {
	flat := benchmarkScanTree(b, 10000, 1, 32, false)
	nested := benchmarkScanTree(b, 10000, 100, 32, false)
	for _, tc := range []struct {
		name, root string
		minSize    int64
		entries    int
	}{
		{"FilterFlat10000", flat, 64, 0}, {"FilterNested10000", nested, 64, 0}, {"RetainNested10000", nested, 1, 10000},
	} {
		b.Run(tc.name, func(b *testing.B) {
			for _, backend := range []string{"Current", "Bulk", "OrderedBulk"} {
				b.Run(backend, func(b *testing.B) {
					opts := Options{Mode: Large, Scope: tc.root, MinSize: tc.minSize}
					b.ReportAllocs()
					b.ResetTimer()
					calls := 0
					for i := 0; i < b.N; i++ {
						var r Result
						var err error
						if backend == "Bulk" {
							r, calls, err = scanBulkPrototype(context.Background(), opts)
						} else if backend == "OrderedBulk" {
							var reader *orderedBulkPrototype
							r, reader, err = scanOrderedBulkPrototype(context.Background(), opts)
							calls = reader.calls
						} else {
							r = Run(context.Background(), opts, nil)
						}
						if err != nil || r.Canceled || r.Truncated || r.Skipped != 0 || r.Visited != 10000 || r.Bytes != 320000 || len(r.Entries) != tc.entries {
							b.Fatalf("invalid workload: visited=%d entries=%d err=%v", r.Visited, len(r.Entries), err)
						}
					}
					b.StopTimer()
					b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*10000), "ns/file")
					if backend != "Current" {
						b.ReportMetric(float64(calls), "bulk-calls/op")
					}
				})
			}
		})
	}
}

func bulkPrototypeRecord() []byte {
	r := make([]byte, 104)
	binary.LittleEndian.PutUint32(r, uint32(len(r)))
	binary.LittleEndian.PutUint32(r[4:], bulkCommon|unix.ATTR_CMN_ERROR)
	binary.LittleEndian.PutUint32(r[16:], bulkFiles)
	binary.LittleEndian.PutUint32(r[28:], 96-28)
	binary.LittleEndian.PutUint32(r[32:], 2)
	binary.LittleEndian.PutUint32(r[40:], 1)
	r[96] = 'f'
	return r
}

func TestBulkPrototypeRejectsMalformedAndIncompleteData(t *testing.T) {
	valid := bulkPrototypeRecord()
	if e, err := parseBulkPrototypeEntry(valid); err != nil || !e.complete || e.name != "f" {
		t.Fatalf("valid seed rejected: %+v %v", e, err)
	}
	for _, tc := range []struct {
		name   string
		change func([]byte)
	}{
		{"record-length", func(r []byte) { binary.LittleEndian.PutUint32(r, 0) }},
		{"missing-bitmap", func(r []byte) { binary.LittleEndian.PutUint32(r[4:], 0) }},
		{"missing-common-field", func(r []byte) { binary.LittleEndian.PutUint32(r[4:], bulkCommon&^unix.ATTR_CMN_FILEID) }},
		{"negative-offset", func(r []byte) { binary.LittleEndian.PutUint32(r[28:], ^uint32(0)) }},
		{"name-overlaps-metadata", func(r []byte) { binary.LittleEndian.PutUint32(r[28:], 0) }},
		{"name-overflow", func(r []byte) { binary.LittleEndian.PutUint32(r[32:], ^uint32(0)) }},
		{"missing-terminator", func(r []byte) { r[97] = 'x' }},
		{"unsafe-name", func(r []byte) { r[96] = '/' }},
		{"invalid-nanoseconds", func(r []byte) { binary.LittleEndian.PutUint64(r[52:], 1e9) }},
		{"per-entry-error", func(r []byte) { binary.LittleEndian.PutUint32(r[24:], uint32(syscall.EACCES)) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := append([]byte(nil), valid...)
			tc.change(r)
			if _, err := parseBulkPrototypeEntry(r); err == nil {
				t.Fatal("invalid metadata accepted")
			}
		})
	}
	for n := 0; n < len(valid); n++ {
		r := append([]byte(nil), valid[:n]...)
		if len(r) >= 4 {
			binary.LittleEndian.PutUint32(r, uint32(len(r)))
		}
		// Padding may be omitted, but every partial name/attribute must fail.
		_, err := parseBulkPrototypeEntry(r)
		if n < 98 && err == nil {
			t.Fatalf("truncated record of %d bytes accepted", n)
		}
	}
	r := append([]byte(nil), valid...)
	binary.LittleEndian.PutUint32(r[16:], bulkFiles&^unix.ATTR_FILE_DATALENGTH)
	if e, err := parseBulkPrototypeEntry(r); err != nil || e.complete {
		t.Fatalf("missing size did not require fallback: %+v %v", e, err)
	}
	r = append([]byte(nil), valid...)
	binary.LittleEndian.PutUint32(r[64:], unix.SF_FIRMLINK)
	if e, err := parseBulkPrototypeEntry(r); err != nil || e.complete {
		t.Fatalf("firmlink did not require fallback: %+v %v", e, err)
	}
	// A directory's mount status occupies the first directory-group slot.
	r = make([]byte, 88)
	copy(r, valid[:76])
	binary.LittleEndian.PutUint32(r, uint32(len(r)))
	binary.LittleEndian.PutUint32(r[12:], bulkMountStatus)
	binary.LittleEndian.PutUint32(r[16:], 0)
	binary.LittleEndian.PutUint32(r[28:], 80-28)
	binary.LittleEndian.PutUint32(r[40:], 2)
	binary.LittleEndian.PutUint32(r[76:], 1)
	r[80] = 'd'
	if e, err := parseBulkPrototypeEntry(r); err != nil || e.complete || e.mount != 1 {
		t.Fatalf("mount point did not require fallback: %+v %v", e, err)
	}
}

func TestBulkPrototypeDetectsChangedMetadata(t *testing.T) {
	root := testDir(t)
	path := filepath.Join(root, "file")
	writeFile(t, path, "original")
	var before bulkPrototypeEntry
	var reader bulkPrototypeReader
	if err := reader.each(context.Background(), root, 0, func(e bulkPrototypeEntry) error { before = e; return nil }); err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, "changed size")
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if before.matches(info) {
		t.Fatal("changed content metadata accepted")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root, path); err != nil {
		t.Fatal(err)
	}
	info, err = os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if before.matches(info) {
		t.Fatal("symlink replacement accepted")
	}
}

func FuzzParseBulkPrototypeEntry(f *testing.F) {
	f.Add(bulkPrototypeRecord())
	f.Add([]byte{})
	f.Add(make([]byte, 28))
	f.Fuzz(func(t *testing.T, record []byte) {
		if len(record) > 64<<10 {
			t.Skip()
		}
		e, err := parseBulkPrototypeEntry(record)
		if err == nil && (e.name == "" || e.name == "." || e.name == ".." || strings.ContainsAny(e.name, "/\x00")) {
			t.Fatal("unsafe parsed name")
		}
	})
}

func TestBulkPrototypePermissionAndScopeLimits(t *testing.T) {
	root := testDir(t)
	for _, o := range []Options{
		{Mode: Old, Scope: root, MinSize: 1},
		{Mode: Large, Scope: root, MinSize: 1, Limit: 1},
		{Mode: Large, Scope: root},
	} {
		if _, _, err := scanBulkPrototype(context.Background(), o); err == nil {
			t.Fatal("unsupported prototype workload accepted")
		}
	}
	if os.Geteuid() == 0 {
		t.Skip("directory permission denial cannot be established as root")
	}
	denied := filepath.Join(root, "denied")
	if err := os.Mkdir(denied, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(denied, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(denied, 0700); err != nil {
			t.Error(err)
		}
	})
	var reader bulkPrototypeReader
	err := reader.each(context.Background(), denied, 0, func(bulkPrototypeEntry) error { t.Fatal("unreadable directory enumerated"); return nil })
	if !errors.Is(err, syscall.EACCES) && !errors.Is(err, syscall.EPERM) {
		t.Fatalf("permission denial was not reported: %v", err)
	}
}
