package scan

import (
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"runtime/pprof"
	"testing"
	"time"
)

// Fixtures are created once per suite, outside timed/profiled operations. These
// are warm-cache filesystem benchmarks, not cold-storage throughput estimates.
func BenchmarkScan(b *testing.B) {
	const files = 10000
	flat := benchmarkScanTree(b, files, 1, 32, false)
	nested := benchmarkScanTree(b, files, 100, 32, false)
	duplicates := benchmarkScanTree(b, 256, 8, 16<<10, true)
	now := time.Now()
	for _, tc := range []struct {
		name           string
		root           string
		mode           Mode
		minSize        int64
		files, entries int
		bytes          int64
		progress       bool
	}{
		{"FilterFlat10000", flat, Large, 64, files, 0, files * 32, false},
		{"FilterNested10000", nested, Large, 64, files, 0, files * 32, false},
		{"FilterNestedProgress10000", nested, Large, 64, files, 0, files * 32, true},
		{"RetainNested10000", nested, Large, 1, files, files, files * 32, false},
		{"OldNested10000", nested, Old, 1, files, files, files * 32, false},
		{"SpaceNested10000", nested, Space, 1, files, 100, files * 32, false},
		{"Duplicates256x16KiB", duplicates, Duplicates, 1, 256, 128, 256 * (16 << 10), false},
	} {
		b.Run(tc.name, func(b *testing.B) {
			opts := Options{Mode: tc.mode, Scope: tc.root, MinSize: tc.minSize, OldDays: 30, Now: now}
			var progress func(Progress)
			if tc.progress {
				progress = func(Progress) {}
			}
			stopProfile := benchmarkScanProfile(b)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				r := Run(context.Background(), opts, progress)
				if r.Canceled || r.Truncated || r.Skipped != 0 || len(r.Entries) != tc.entries || r.Visited != int64(tc.files) || r.Bytes != tc.bytes {
					b.Fatalf("invalid scan: entries=%d visited=%d bytes=%d skipped=%d canceled=%t truncated=%t", len(r.Entries), r.Visited, r.Bytes, r.Skipped, r.Canceled, r.Truncated)
				}
			}
			b.StopTimer()
			stopProfile()
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*tc.files), "ns/file")
		})
	}
	b.Run("SnapshotNested10000", func(b *testing.B) {
		stopProfile := benchmarkScanProfile(b)
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			snap, err := snapshot(context.Background(), nested, nil, 0)
			if err != nil || snap.size != files*32 {
				b.Fatalf("invalid snapshot: size=%d err=%v", snap.size, err)
			}
		}
		b.StopTimer()
		stopProfile()
		b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*files), "ns/file")
	})
}

func benchmarkScanTree(b *testing.B, files, directories, size int, pairs bool) string {
	b.Helper()
	root, err := filepath.EvalSymlinks(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	dirs := []string{root}
	if directories > 1 {
		dirs = make([]string, directories)
		for i := range dirs {
			dirs[i] = filepath.Join(root, fmt.Sprintf("directory-%03d", i))
			if err := os.Mkdir(dirs[i], 0700); err != nil {
				b.Fatal(err)
			}
		}
	}
	old := time.Date(2000, time.January, 1, 0, 0, 0, 0, time.UTC)
	content := make([]byte, size)
	for i := 0; i < files; i++ {
		id := i
		if pairs {
			id /= 2
		}
		binary.LittleEndian.PutUint64(content, uint64(id))
		path := filepath.Join(dirs[i%len(dirs)], fmt.Sprintf("file-%05d", i))
		if err := os.WriteFile(path, content, 0600); err != nil {
			b.Fatal(err)
		}
		if err := os.Chtimes(path, old, old); err != nil {
			b.Fatal(err)
		}
	}
	return root
}

// Select a single sub-benchmark when setting this variable. Unlike go test's
// global -cpuprofile, this excludes fixture creation and TempDir cleanup. The
// final calibration overwrites the preliminary run's profile intentionally.
func benchmarkScanProfile(b *testing.B) func() {
	b.Helper()
	path := os.Getenv("SWEEP_SCAN_BENCH_CPUPROFILE")
	if path == "" {
		return func() {}
	}
	f, err := os.Create(path)
	if err != nil {
		b.Fatal(err)
	}
	if err := pprof.StartCPUProfile(f); err != nil {
		f.Close()
		b.Fatal(err)
	}
	return func() {
		pprof.StopCPUProfile()
		if err := f.Close(); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkStamp(b *testing.B) {
	root := benchmarkScanTree(b, 1, 1, 32, false)
	path := filepath.Join(root, "file-00000")
	info, err := os.Lstat(path)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = stamp(path, info)
	}
}
