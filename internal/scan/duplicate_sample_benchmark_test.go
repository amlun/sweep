package scan

import (
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Both implementations use the same already-created files and original scan
// metadata. Timings exclude fixture creation and directory traversal. These are
// warm-cache hash-stage comparisons, not cold-storage throughput estimates.
func BenchmarkDuplicateSampleComparison(b *testing.B) {
	const files = 32
	for _, tc := range []struct {
		name      string
		size      int
		pairs     int
		collision bool
	}{
		{"LargeLow0Percent", 4 << 20, 0, false},
		{"LargeMedium50Percent", 4 << 20, files / 4, false},
		{"LargeHigh100Percent", 4 << 20, files / 2, false},
		{"LargeSampleCollision", 4 << 20, 0, true},
		{"ThresholdHigh100Percent", duplicateSampleThreshold, files / 2, false},
		{"Small50Percent", 16 << 10, files / 4, false},
	} {
		b.Run(tc.name, func(b *testing.B) {
			group := benchmarkDuplicateSampleFiles(b, files, tc.size, tc.pairs, tc.collision)
			bySize := map[int64][]Entry{int64(tc.size): group}
			for _, impl := range []struct {
				name string
				find func(context.Context, map[int64][]Entry, *Result, func(Entry) error, func(string)) error
			}{
				{"FullHashBaseline", benchmarkFullHashDuplicates},
				{"SamplePrefilter", findDuplicates},
			} {
				b.Run(impl.name, func(b *testing.B) {
					b.ReportAllocs()
					b.ResetTimer()
					for i := 0; i < b.N; i++ {
						var result Result
						count := 0
						err := impl.find(context.Background(), bySize, &result, func(e Entry) error {
							if !e.hashed || e.Keep == nil || !e.Keep.hashed || e.digest != e.Keep.digest {
								b.Fatal("duplicate missing full hash evidence")
							}
							count++
							return nil
						}, func(string) {})
						if err != nil || result.Skipped != 0 || count != tc.pairs {
							b.Fatalf("invalid duplicate result: count=%d want=%d skipped=%d err=%v", count, tc.pairs, result.Skipped, err)
						}
					}
				})
			}
		})
	}
}

func benchmarkDuplicateSampleFiles(b *testing.B, files, size, pairs int, collision bool) []Entry {
	b.Helper()
	root, err := filepath.EvalSymlinks(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	group := make([]Entry, 0, files)
	data := make([]byte, size)
	for i := 0; i < files; i++ {
		id := i
		if i < pairs*2 {
			id = i / 2
		}
		offset := 0
		if collision {
			offset = size / 4
		}
		binary.LittleEndian.PutUint64(data[offset:], uint64(id))
		path := filepath.Join(root, fmt.Sprintf("file-%03d", i))
		if err := os.WriteFile(path, data, 0600); err != nil {
			b.Fatal(err)
		}
		fi, err := os.Lstat(path)
		if err != nil {
			b.Fatal(err)
		}
		group = append(group, Entry{Path: path, Root: root, Name: filepath.Base(path), Size: fi.Size(), Modified: fi.ModTime(), info: fi})
	}
	return group
}

// Pre-prefilter implementation retained only as a benchmark baseline. It uses
// the production full-file hasher and the original result/retention semantics.
func benchmarkFullHashDuplicates(ctx context.Context, bySize map[int64][]Entry, r *Result, add func(Entry) error, locate func(string)) error {
	sizes := make([]int64, 0, len(bySize))
	for size, group := range bySize {
		if len(group) >= 2 {
			sizes = append(sizes, size)
		}
	}
	slices.SortFunc(sizes, func(a, b int64) int {
		if a > b {
			return -1
		}
		if a < b {
			return 1
		}
		return 0
	})
	buf := make([]byte, 128<<10)
	for _, size := range sizes {
		group := bySize[size]
		slices.SortFunc(group, func(a, b Entry) int {
			if hasMultipleLinks(a.info) != hasMultipleLinks(b.info) {
				if hasMultipleLinks(a.info) {
					return -1
				}
				return 1
			}
			return strings.Compare(a.Path, b.Path)
		})
		originals := make(map[[32]byte]*Entry)
		seen := make(map[string]bool)
		for _, e := range group {
			if err := ctx.Err(); err != nil {
				return err
			}
			id := identity(e.info)
			if id != "" && seen[id] {
				continue
			}
			e.fingerprint = stamp(e.Path, e.info)
			locate(e.Path)
			sum, err := hashFile(ctx, e, buf)
			if err != nil {
				r.warn(err.Error())
				continue
			}
			if id != "" {
				seen[id] = true
			}
			e.digest, e.hashed, e.Category = sum, true, "重复文件"
			if keep, ok := originals[sum]; ok {
				if hasMultipleLinks(e.info) || os.SameFile(keep.info, e.info) {
					continue
				}
				e.Keep = keep
				e.Note = "保留：" + keep.Path
				if err := add(e); err != nil {
					return err
				}
			} else {
				copy := e
				originals[sum] = &copy
			}
		}
	}
	return nil
}
